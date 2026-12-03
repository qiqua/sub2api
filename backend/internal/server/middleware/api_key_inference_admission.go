package middleware

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/Wei-Shaw/sub2api/internal/pkg/googleapi"
	"github.com/Wei-Shaw/sub2api/internal/pkg/httputil"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

// Scope is the matched Gin route, never a client-supplied model or URL suffix.
// Responses WS holds a slot per turn inside the upgraded protocol. Grok audio
// is one continuous inference session. Live sideband only observes its lease.
func inferenceAdmissionRoute(c *gin.Context) bool {
	path := strings.TrimPrefix(c.FullPath(), "/antigravity")
	for _, prefix := range []string{"/backend-api/codex/", "/openai/v1/", "/v1/", "/v1beta/", "/api/v3/", "/v3/"} {
		if rest, ok := strings.CutPrefix(path, prefix); ok {
			path = "/" + rest
			break
		}
	}
	if c.Request.Method != http.MethodPost {
		return c.Request.Method == http.MethodGet && path == "/realtime"
	}
	switch path {
	case "/responses/*subpath":
		return service.IsForwardableOpenAIResponsesRequestPath(c) && !service.IsOpenAIResponsesInputTokensRequestPath(c)
	case "/messages", "/systemone", "/chat/completions", "/responses", "/embeddings", "/alpha/search",
		"/live", "/realtime/calls", "/models/*modelAction", "/cachedContents", "/web_search", "/x_search", "/tts", "/stt",
		"/images/generations", "/images/edits", "/images/generations/async", "/images/edits/async", "/images/batches",
		"/videos", "/videos/generations", "/videos/edits", "/videos/extensions", "/contents/generations/tasks":
		return true
	default:
		return false
	}
}

func gatewayAdmissionNext(keys *service.APIKeyService, subs *service.SubscriptionService, cfg *config.Config) gin.HandlerFunc {
	return func(c *gin.Context) {
		key, _ := GetAPIKeyFromContext(c)
		if key == nil || key.ConcurrencyLimit == 0 || !inferenceAdmissionRoute(c) {
			c.Next()
			return
		}
		WithAPIKeyInferenceAdmission(c, keys, subs, cfg, (*gin.Context).Next)
	}
}

// WithAPIKeyInferenceAdmission runs the continuation under its own grant. It is
// also used by the detached image worker, which has no route middleware chain.
func WithAPIKeyInferenceAdmission(c *gin.Context, keys *service.APIKeyService, subs *service.SubscriptionService, cfg *config.Config, next gin.HandlerFunc) {
	entered, _ := GetAPIKeyFromContext(c)
	if entered == nil {
		AbortWithError(c, http.StatusUnauthorized, "INVALID_API_KEY", "Invalid API key")
		return
	}
	if entered.ConcurrencyLimit == 0 {
		next(c)
		return
	}
	owner, err := keys.AcquireInferenceAdmission(c.Request.Context(), entered)
	if err != nil {
		abortInferenceAdmission(c, err)
		return
	}
	defer owner.Release()
	oldSub, _ := GetSubscriptionFromContext(c)
	ctx := httputil.WithRequiredUpstreamCancellation(owner.Context())
	fresh, err := keys.GetByKeyForReentry(ctx, entered.Key)
	if err != nil && !errors.Is(err, service.ErrAPIKeyNotFound) {
		abortInferenceAdmission(c, err)
		return
	}
	// A group change must not silently move an already submitted request to a
	// different subscription or balance, even if access to both groups exists.
	if fresh != nil && !service.SameAPIKeyBillingRoute(entered, fresh) {
		abortInferenceAdmission(c, errAdmissionGroupChanged)
		return
	}
	c.Request = c.Request.WithContext(context.WithValue(ctx, ctxkey.Group, (*service.Group)(nil)))
	c.Set(string(ContextKeySubscription), nil)
	// Reuse both ingress protocols' credential, ACL, user, grant, balance and
	// quota gates. The original request body is still untouched at this point.
	lookup := func(_ context.Context, credential string) (*service.APIKey, error) {
		if fresh == nil || credential != entered.Key {
			return nil, service.ErrAPIKeyNotFound
		}
		return fresh, nil
	}
	admitted := func(c *gin.Context) {
		newSub, _ := GetSubscriptionFromContext(c)
		if (newSub == nil) != (oldSub == nil) || (newSub != nil && newSub.ID != oldSub.ID) {
			abortInferenceAdmission(c, errAdmissionGroupChanged)
			return
		}
		if e := owner.RecheckLimit(ctx, fresh.ConcurrencyLimit); e != nil {
			abortInferenceAdmission(c, e)
			return
		}
		next(c)
	}
	if allowGoogleQueryKey(c.Request.URL.Path) {
		apiKeyAuthGoogleWithLookup(keys, subs, cfg, lookup, subs.GetActiveSubscriptionForReentry, admitted)(c)
	} else {
		apiKeyAuthWithLookup(keys, subs, cfg, lookup, subs.GetActiveSubscriptionForReentry, admitted)(c)
	}
}

var errAdmissionGroupChanged = errors.New("API key group or billing context changed; retry the request")

func abortInferenceAdmission(c *gin.Context, err error) {
	status, kind, code, message := http.StatusServiceUnavailable, "api_error", "api_key_admission_unavailable", "API key admission temporarily unavailable"
	switch {
	case c.Request.Context().Err() != nil && !errors.Is(context.Cause(c.Request.Context()), service.ErrAPIKeyAdmissionLeaseLost):
		c.AbortWithStatus(statusClientClosedRequest)
		return
	case errors.Is(err, service.ErrAPIKeyConcurrencyLimit):
		status, kind, code, message = 429, "rate_limit_error", "gateway_concurrency_limit", "API key concurrency limit reached"
	case errors.Is(err, service.ErrAPIKeyQueueFull):
		status, kind, code, message = 429, "rate_limit_error", "api_key_queue_full", "API key waiting queue is full"
	case errors.Is(err, service.ErrAPIKeyQueueTimeout):
		status, kind, code, message = 429, "rate_limit_error", "api_key_queue_timeout", "Timed out waiting for API key capacity"
	case errors.Is(err, errAdmissionGroupChanged):
		code, message = "API_KEY_GROUP_CHANGED", errAdmissionGroupChanged.Error()
	}
	c.Header("Retry-After", "1")
	service.SetOpsLocalErrorType(c, kind, code)
	if allowGoogleQueryKey(c.Request.URL.Path) {
		c.AbortWithStatusJSON(status, gin.H{"error": gin.H{"code": status, "status": googleapi.HTTPStatusToGoogleStatus(status), "message": message,
			"details": []gin.H{{"@type": "type.googleapis.com/google.rpc.ErrorInfo", "reason": code}},
		}})
		return
	}
	if code == "API_KEY_GROUP_CHANGED" {
		AbortWithError(c, status, code, message)
		return
	}
	body := gin.H{"error": gin.H{"type": kind, "code": code, "message": message}}
	if strings.HasSuffix(c.FullPath(), "/messages") {
		body["type"] = "error"
	}
	c.AbortWithStatusJSON(status, body)
}
