package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	pkghttputil "github.com/Wei-Shaw/sub2api/internal/pkg/httputil"
	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	"github.com/Wei-Shaw/sub2api/internal/pkg/requestmodel"
	middleware2 "github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

type AsyncImageHandler struct {
	tasks          *service.ImageTaskService
	openAI         *OpenAIGatewayHandler
	reauthenticate gin.HandlerFunc
	execute        func(platform string, c *gin.Context)
}

func NewAsyncImageHandler(tasks *service.ImageTaskService, openAI *OpenAIGatewayHandler, subscriptions ...*service.SubscriptionService) *AsyncImageHandler {
	var subscriptionService *service.SubscriptionService
	if len(subscriptions) > 0 {
		subscriptionService = subscriptions[0]
	}
	h := &AsyncImageHandler{tasks: tasks, openAI: openAI}
	if openAI != nil && openAI.apiKeyService != nil && openAI.cfg != nil {
		h.reauthenticate = middleware2.NewAPIKeyReentryAuth(openAI.apiKeyService, subscriptionService, openAI.cfg)
	}
	h.execute = h.executeWithGateway
	return h
}

// enabled reports whether the async image task feature is available. Object
// storage is the enablement gate: without it the endpoints are fully disabled
// so that large base64 results never land in Redis.
func (h *AsyncImageHandler) enabled() bool {
	return h != nil && h.tasks != nil && h.tasks.Enabled()
}

// pollable reports whether task lookups can be served. It is deliberately weaker
// than enabled(): results already written to Redis stay readable after the
// feature is switched off, so an in-flight task is never stranded.
func (h *AsyncImageHandler) pollable() bool {
	return h != nil && h.tasks != nil && h.tasks.Pollable()
}

// Submit accepts the same payload as the synchronous Images endpoint and
// returns before the upstream image generation begins.
func (h *AsyncImageHandler) Submit(c *gin.Context) {
	if !h.enabled() {
		imageTaskJSONError(c, http.StatusNotFound, "not_found_error", "async image tasks are not enabled")
		return
	}
	primary, ok := imageTaskAuthenticatedKey(c)
	if !ok || primary.GroupID == nil || primary.Group == nil || primary.Group.ID != *primary.GroupID {
		imageTaskError(c, service.ErrImageTaskForbidden)
		return
	}
	platform := imageTaskPlatform(c, primary)
	if platform != service.PlatformOpenAI && platform != service.PlatformGrok {
		imageTaskJSONError(c, http.StatusNotFound, "not_found_error", "Images API is not supported for this platform")
		return
	}
	if h == nil || h.tasks == nil || h.execute == nil {
		imageTaskError(c, service.ErrImageTaskUnavailable)
		return
	}

	body, err := pkghttputil.ReadRequestBodyWithPrealloc(c.Request)
	if err != nil {
		bodyLog := requestLogger(c, "handler.image_task.create")
		if handleRequestBodyReadError(c, bodyLog, err) {
			return
		}
		status, message := requestBodyReadFailure(bodyLog, c.Request, err)
		imageTaskJSONError(c, status, "invalid_request_error", message)
		return
	}
	if len(body) == 0 {
		imageTaskJSONError(c, http.StatusBadRequest, "invalid_request_error", "Request body is empty")
		return
	}
	if asyncImageRequestStreams(c.GetHeader("Content-Type"), body) {
		imageTaskJSONError(c, http.StatusBadRequest, "invalid_request_error", "streaming image requests cannot be submitted as asynchronous tasks")
		return
	}
	model, moderationBody, err := h.parseAsyncImageRequest(c, platform, body)
	if err != nil {
		imageTaskJSONError(c, http.StatusBadRequest, "invalid_request_error", err.Error())
		return
	}
	var router *service.APIKeyAutoRouter
	if h.openAI != nil {
		router = h.openAI.apiKeyAutoRouter
	}
	publicModel := clientRequestedModel(c, model)
	routingModel := model
	if platform == service.PlatformGrok {
		if resolved, ok := service.ResolvedUpstreamModelFromContext(c.Request.Context()); ok {
			routingModel = resolved
		}
		routingModel = service.NormalizeGrokMediaModelForEndpoint(service.GrokMediaEndpointImagesGenerations, routingModel, false)
	}
	apiKey := applyImageTaskRoute(c, router, nil, primary, routingModel, publicModel, service.WithAPIKeyAutoRouteImageGenerationRequired())
	if apiKey == nil {
		return
	}
	if !service.GroupAllowsImageGeneration(apiKey.Group) {
		imageTaskJSONError(c, http.StatusForbidden, "permission_error", service.ImageGenerationPermissionMessage())
		return
	}
	if !h.checkSecurityAuditBeforeSubmit(c, apiKey, publicModel, moderationBody) {
		return
	}

	taskCtx, recorder, cancel, err := newAsyncImageContext(c, body, h.tasks.ExecutionTimeout())
	if err != nil {
		if !middleware2.RejectRequestBodyMemoryOverload(c, err) {
			imageTaskError(c, service.ErrImageTaskUnavailable)
		}
		return
	}
	grant := imageTaskGrant{
		userID: primary.UserID, keyID: primary.ID, primaryID: *primary.GroupID, groupID: *apiKey.GroupID,
		mode: service.NormalizeAPIKeyRoutingMode(primary.RoutingMode), platform: apiKey.Group.Platform,
		billingType: apiKey.Group.SubscriptionType, publicModel: publicModel,
	}
	if sub, _ := middleware2.GetSubscriptionFromContext(c); sub != nil {
		grant.subscriptionID = sub.ID
	}
	taskCtx.Set(imageTaskGrantKey, grant)
	task, err := h.tasks.Create(c.Request.Context(), service.ImageTaskOwner{UserID: apiKey.UserID, APIKeyID: apiKey.ID})
	if err != nil {
		cancel()
		imageTaskError(c, err)
		return
	}

	pollURL := imageTaskPollURL(c.Request.URL.Path, task.ID)
	c.Header("Cache-Control", "no-store")
	c.Header("Location", pollURL)
	c.Header("Retry-After", "3")
	c.JSON(http.StatusAccepted, gin.H{
		"id":         task.ID,
		"task_id":    task.TaskID,
		"object":     task.Object,
		"status":     task.Status,
		"created_at": task.CreatedAt,
		"expires_at": task.ExpiresAt,
		"poll_url":   pollURL,
	})

	service.ReleaseAPIKeyAdmission(c.Request.Context())
	go h.run(task.ID, platform, taskCtx, recorder, cancel)
}

func imageTaskAuthenticatedKey(c *gin.Context) (*service.APIKey, bool) {
	key, ok := middleware2.GetAPIKeyFromContext(c)
	subject, hasSubject := middleware2.GetAuthSubjectFromContext(c)
	return key, ok && key != nil && key.ID > 0 && key.UserID > 0 && hasSubject && subject.UserID == key.UserID
}

func imageTaskPlatform(c *gin.Context, key *service.APIKey) string {
	if forced, _ := c.Request.Context().Value(ctxkey.ForcePlatform).(string); forced != "" {
		return forced
	}
	if key.Group.Platform == service.PlatformComposite {
		return effectiveAPIKeyPlatform(c, key)
	}
	return key.Group.Platform
}

func (h *AsyncImageHandler) checkSecurityAuditBeforeSubmit(c *gin.Context, apiKey *service.APIKey, model string, moderationBody []byte) bool {
	if h == nil || h.openAI == nil {
		return true
	}
	subject, ok := middleware2.GetAuthSubjectFromContext(c)
	if !ok {
		imageTaskJSONError(c, http.StatusInternalServerError, "api_error", "User context not found")
		return false
	}
	if len(moderationBody) == 0 {
		c.Set(securityAuditCompletedContextKey, true)
		return true
	}
	reqLog := requestLogger(c, "handler.async_image.security_audit",
		zap.Int64("user_id", subject.UserID), zap.Int64("api_key_id", apiKey.ID), zap.String("model", model))
	decision := h.openAI.checkSecurityAudit(c, reqLog, apiKey, subject, service.ContentModerationProtocolOpenAIImages, model, moderationBody)
	if decision != nil && !decision.AllowNextStage {
		h.openAI.openAISecurityAuditError(c, decision)
		return false
	}
	return true
}

func (h *AsyncImageHandler) Get(c *gin.Context) {
	// Polling deliberately does not require the feature to be enabled, only that
	// the task store is reachable. Turning the switch off in the admin UI must not
	// strand tasks that were already accepted — their results are still in Redis
	// and their submitters are still polling.
	if !h.pollable() {
		imageTaskJSONError(c, http.StatusNotFound, "not_found_error", "async image tasks are not enabled")
		return
	}
	apiKey, ok := middleware2.GetAPIKeyFromContext(c)
	if !ok || apiKey == nil || apiKey.UserID <= 0 || apiKey.ID <= 0 {
		imageTaskError(c, service.ErrImageTaskForbidden)
		return
	}
	task, err := h.tasks.Get(c.Request.Context(), service.ImageTaskOwner{UserID: apiKey.UserID, APIKeyID: apiKey.ID}, c.Param("task_id"))
	if err != nil {
		imageTaskError(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	if task.Status == service.ImageTaskStatusProcessing {
		c.Header("Retry-After", "3")
	}
	c.JSON(http.StatusOK, task)
}

func (h *AsyncImageHandler) parseAsyncImageRequest(c *gin.Context, platform string, body []byte) (string, []byte, error) {
	if platform == service.PlatformGrok {
		parsed := service.ParseGrokMediaRequest(c.GetHeader("Content-Type"), body)
		if strings.TrimSpace(parsed.Model) == "" {
			return "", nil, errors.New("model is required")
		}
		return parsed.Model, parsed.ModerationBody(), nil
	}
	if h.openAI == nil || h.openAI.gatewayService == nil {
		return requestmodel.FromBody(c.GetHeader("Content-Type"), body), body, nil
	}
	parsed, err := h.openAI.gatewayService.ParseOpenAIImagesRequest(c, body)
	if err != nil {
		return "", nil, err
	}
	if parsed.Stream {
		return "", nil, errors.New("streaming image requests cannot be submitted as asynchronous tasks")
	}
	return parsed.Model, parsed.ModerationBody(), nil
}

func (h *AsyncImageHandler) executeWithGateway(platform string, c *gin.Context) {
	if h.openAI == nil || h.reauthenticate == nil {
		imageTaskJSONError(c, http.StatusServiceUnavailable, "api_error", "image gateway is unavailable")
		return
	}
	grant, _ := c.Get(imageTaskGrantKey)
	bound, ok := grant.(imageTaskGrant)
	if !ok {
		imageTaskError(c, service.ErrImageTaskForbidden)
		return
	}
	// The detached request keeps its body reservation and original client address.
	// Replace the copied authorization state before entering either gateway.
	c.Set(string(middleware2.ContextKeyAPIKey), nil)
	c.Set(string(middleware2.ContextKeySubscription), nil)
	c.Set(string(middleware2.ContextKeyUser), nil)
	c.Request = c.Request.WithContext(context.WithValue(c.Request.Context(), ctxkey.Group, (*service.Group)(nil)))
	h.reauthenticate(c)
	if c.Writer.Written() {
		return
	}
	middleware2.WithAPIKeyInferenceAdmission(c, h.openAI.apiKeyService, h.openAI.subscriptionService, h.openAI.cfg, func(c *gin.Context) {
		h.forwardAdmittedImageTask(platform, c, bound)
	})
}

func (h *AsyncImageHandler) forwardAdmittedImageTask(platform string, c *gin.Context, bound imageTaskGrant) {
	fresh, ok := imageTaskAuthenticatedKey(c)
	if !ok || fresh.ID != bound.keyID || fresh.UserID != bound.userID ||
		fresh.GroupID == nil || *fresh.GroupID != bound.primaryID || fresh.Group == nil ||
		fresh.Group.Platform != bound.platform || service.NormalizeAPIKeyRoutingMode(fresh.RoutingMode) != bound.mode ||
		imageTaskPlatform(c, fresh) != platform {
		imageTaskError(c, service.ErrImageTaskForbidden)
		return
	}
	if fresh.Group.Platform == service.PlatformComposite && bound.mode != service.APIKeyRoutingModeAuto {
		if h.openAI.compositeResolver == nil {
			imageTaskError(c, service.ErrImageTaskForbidden)
			return
		}
		route, err := h.openAI.compositeResolver.Resolve(c.Request.Context(), bound.groupID, bound.publicModel, service.CompositeRouteEndpointImages)
		upstream, _ := service.ResolvedUpstreamModelFromContext(c.Request.Context())
		if err != nil || !route.Matched || route.TargetPlatform != platform || route.UpstreamModel != upstream {
			imageTaskError(c, service.ErrImageTaskForbidden)
			return
		}
	}
	if platform == service.PlatformGrok {
		h.openAI.GrokImages(c)
		return
	}
	h.openAI.Images(c)
}

const imageTaskGrantKey = "async_image_task_grant"

type imageTaskGrant struct {
	userID, keyID, primaryID, groupID, subscriptionID int64
	mode, platform, billingType, publicModel          string
}

// On worker reentry, resolve against the freshly authenticated primary key but
// keep scheduling, auditing and settlement on the group admitted at submission.
func applyImageTaskRoute(c *gin.Context, router *service.APIKeyAutoRouter, log *zap.Logger, key *service.APIKey, routingModel, publicModel string, opts ...service.APIKeyAutoRouteOption) *service.APIKey {
	value, reentry := c.Get(imageTaskGrantKey)
	bound, _ := value.(imageTaskGrant)
	if reentry {
		opts = append(opts, service.WithAPIKeyAutoRoutePinnedGroup(bound.groupID))
	}
	if len(middleware2.AutoRoutePublicModels(c)) == 0 {
		opts = append(opts, service.WithAPIKeyAutoRoutePublicModels(publicModel))
	}
	routed := applyAPIKeyAutoRoute(c, router, log, key, routingModel, opts...)
	if routed == nil {
		return nil
	}
	if routed.Group != nil && !routed.Group.ModelAllowlist.Allows(publicModel) {
		imageTaskJSONError(c, http.StatusNotFound, "model_not_found", "Model is not available for this group")
		return nil
	}
	if !reentry {
		return routed
	}
	sub, _ := middleware2.GetSubscriptionFromContext(c)
	var subID int64
	if sub != nil {
		subID = sub.ID
	}
	if routed.Group == nil || routed.Group.ID != bound.groupID || routed.Group.Platform != bound.platform ||
		routed.Group.SubscriptionType != bound.billingType || subID != bound.subscriptionID ||
		blockedModelAllowlistCandidate(routed.Group, middleware2.AutoRoutePublicModels(c)) != "" {
		imageTaskError(c, service.ErrImageTaskForbidden)
		return nil
	}
	return routed
}

func (h *AsyncImageHandler) run(taskID, platform string, taskCtx *gin.Context, recorder *httptest.ResponseRecorder, cancel context.CancelFunc) {
	defer cancel()
	defer func() {
		if recovered := recover(); recovered != nil {
			logger.L().Error("image_task.execution_panicked", zap.String("task_id", taskID), zap.Any("panic", recovered))
			h.failTask(taskID, http.StatusInternalServerError, imageTaskErrorPayload("api_error", "image generation task panicked"))
		}
	}()

	h.execute(platform, taskCtx)
	body := bytes.TrimSpace(recorder.Body.Bytes())
	if err := taskCtx.Request.Context().Err(); err != nil && len(body) == 0 {
		h.failTask(taskID, http.StatusGatewayTimeout, imageTaskErrorPayload("timeout_error", "image generation task timed out"))
		return
	}
	statusCode := recorder.Code
	if statusCode == 0 {
		statusCode = http.StatusOK
	}
	if statusCode >= http.StatusOK && statusCode < http.StatusMultipleChoices {
		if len(body) == 0 || !json.Valid(body) {
			h.failTask(taskID, http.StatusBadGateway, imageTaskErrorPayload("api_error", "upstream returned an invalid image response"))
			return
		}
		if err := h.tasks.Complete(context.Background(), taskID, statusCode, json.RawMessage(body)); err != nil {
			logger.L().Error("image_task.complete_store_failed", zap.String("task_id", taskID), zap.Error(err))
		}
		return
	}
	h.failTask(taskID, statusCode, extractImageTaskError(body))
}

func (h *AsyncImageHandler) failTask(taskID string, statusCode int, taskErr json.RawMessage) {
	if err := h.tasks.Fail(context.Background(), taskID, statusCode, taskErr); err != nil {
		logger.L().Error("image_task.failure_store_failed", zap.String("task_id", taskID), zap.Error(err))
	}
}

func newAsyncImageContext(c *gin.Context, body []byte, timeoutDuration time.Duration) (*gin.Context, *httptest.ResponseRecorder, context.CancelFunc, error) {
	// The task keeps body after Submit returns and the ingress reservation is
	// released, so it holds the body, and whatever it buffers, on its own one.
	retained, releaseBody, err := pkghttputil.DetachRequestBodyMemory(c.Request.Context(), int64(len(body)))
	if err != nil {
		return nil, nil, nil, err
	}
	base := service.WithoutAPIKeyAdmission(context.WithoutCancel(retained))
	executionCtx, cancelExecution := context.WithTimeout(base, timeoutDuration)
	cancel := func() {
		cancelExecution()
		releaseBody()
	}
	request := c.Request.Clone(executionCtx)
	request.Body = pkghttputil.NewPrereadBody(body)
	request.GetBody = func() (io.ReadCloser, error) {
		return pkghttputil.NewPrereadBody(body), nil
	}
	request.ContentLength = int64(len(body))
	request.URL.Path = strings.TrimSuffix(request.URL.Path, "/async")

	taskCtx := c.Copy()
	recorder := httptest.NewRecorder()
	recorderCtx, _ := gin.CreateTestContext(recorder)
	taskCtx.Writer = recorderCtx.Writer
	taskCtx.Request = request
	return taskCtx, recorder, cancel, nil
}

func asyncImageRequestStreams(contentType string, body []byte) bool {
	if isMultipartImagesContentType(contentType) {
		return false
	}
	var envelope struct {
		Stream bool `json:"stream"`
	}
	return json.Unmarshal(body, &envelope) == nil && envelope.Stream
}

func imageTaskPollURL(submitPath, taskID string) string {
	if strings.HasPrefix(submitPath, "/v1/") {
		return "/v1/images/tasks/" + taskID
	}
	return "/images/tasks/" + taskID
}

func extractImageTaskError(body []byte) json.RawMessage {
	if json.Valid(body) {
		var envelope struct {
			Error json.RawMessage `json:"error"`
		}
		if json.Unmarshal(body, &envelope) == nil && len(envelope.Error) > 0 && json.Valid(envelope.Error) {
			return envelope.Error
		}
		return json.RawMessage(body)
	}
	return imageTaskErrorPayload("api_error", "image generation failed")
}

func imageTaskErrorPayload(errorType, message string) json.RawMessage {
	data, _ := json.Marshal(gin.H{"type": errorType, "message": message})
	return data
}

func imageTaskError(c *gin.Context, err error) {
	status := infraerrors.Code(err)
	code := infraerrors.Reason(err)
	message := infraerrors.Message(err)
	if status <= 0 {
		status = http.StatusInternalServerError
	}
	if strings.TrimSpace(code) == "" {
		code = "IMAGE_TASK_ERROR"
	}
	imageTaskJSONError(c, status, code, message)
}

func imageTaskJSONError(c *gin.Context, status int, code, message string) {
	c.Header("Cache-Control", "no-store")
	c.JSON(status, gin.H{"error": gin.H{"type": code, "code": code, "message": message}})
}
