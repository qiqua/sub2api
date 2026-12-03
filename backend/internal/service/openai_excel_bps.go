package service

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service/basispoints"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

const excelBPSResponsesPath = "/basispoints/api/responses"

type excelBPSAuthorization interface {
	RouteReady(context.Context, *Account, string, string) (bool, error)
	Resolve(context.Context, *Account, string, string) (*ExcelRouteGrant, error)
	Reject(context.Context, int64, int64) error
	Forbidden(context.Context, int64, int64, string, string) error
}

type excelBPSExits interface {
	Acquire(context.Context, *Account) (*BPSExit, error)
}

func (s *OpenAIGatewayService) SetExcelBPS(auth *ExcelAuthorizationService, exits *BPSExitPool) {
	if auth != nil && exits != nil {
		s.excelAuthorization, s.excelExits = auth, exits
	}
}

type excelBPSStatusError struct {
	Status int
	Code   string
}

func (e *excelBPSStatusError) Error() string { return e.Code }

func writeExcelBPSError(c *gin.Context, err error) error {
	if IsResponseCommitted(c) {
		return err
	}
	if errors.Is(err, context.Canceled) {
		StopOpenAICompactSSEKeepaliveCommitted(c)
		MarkResponseCommitted(c)
		return err
	}
	failure := &excelBPSStatusError{502, "basispoints_upstream_unavailable"}
	var specific *excelBPSStatusError
	if errors.As(err, &specific) {
		failure = specific
	}
	if failure.Code == contextRejectionCode {
		writeContextRejection(c, failure.Status, "responses")
		return ErrUpstreamContextRejection
	}
	message := strings.ReplaceAll(strings.TrimPrefix(failure.Code, "basispoints_"), "_", " ")
	typ := "invalid_request_error"
	switch {
	case failure.Status >= 500:
		typ = "server_error"
	case failure.Status == 401:
		typ = "authentication_error"
	case failure.Status == 403:
		typ = "permission_error"
	case failure.Status == 429:
		typ = "rate_limit_error"
	}
	committed := StopOpenAICompactSSEKeepaliveCommitted(c)
	MarkResponseCommitted(c)
	if committed || c.Writer.Written() {
		if gatewaySSEStarted(c) {
			writeOpenAICompactSSEFailureEvent(c, failure.Status, typ, failure.Code, message)
		}
	} else {
		c.JSON(failure.Status, gin.H{"error": gin.H{"type": typ, "code": failure.Code, "message": message}})
	}
	return failure
}

// Only the selected HTTP Responses account can elect this route. A nil grant
// means preparation has not activated it. Every error after activation is final.
func (s *OpenAIGatewayService) tryExcelBPS(ctx context.Context, c *gin.Context, account *Account, body []byte, requested string, compact bool, start time.Time) (*OpenAIForwardResult, bool, error) {
	if qualityProbeRun(ctx) != nil {
		return nil, false, nil
	}
	if !ExcelEligible(account) || !excelEnabled(account, excelIntent) || GetOpenAIClientTransport(c) == OpenAIClientTransportWS {
		return nil, false, nil
	}
	billing, model := resolveOpenAIForwardMappedModels(account, requested, compact)
	if compact {
		if mapped := s.resolveOpenAICompactFallbackModel(account, requested); mapped != "" {
			model = mapped
		}
	}
	if !ExcelModelCandidate(account, model, "text") {
		return nil, false, nil
	}
	fail := func(status int, code string) (*OpenAIForwardResult, bool, error) {
		return nil, true, writeExcelBPSError(c, &excelBPSStatusError{status, code})
	}
	if s.excelAuthorization == nil || s.excelExits == nil {
		return fail(503, "basispoints_authorization_unavailable")
	}
	ready, err := s.excelAuthorization.RouteReady(ctx, account, model, "text")
	if err != nil {
		return fail(503, "basispoints_authorization_unavailable")
	}
	if !ready {
		return nil, false, nil
	}
	if len(body) > basispoints.MaxProtocolBodyBytes {
		return fail(413, "basispoints_request_too_large")
	}
	if !supportsOpenAIRequestModel(account, requested, compact) {
		return fail(403, "basispoints_model_not_allowed")
	}
	if openAIFirstOutputAttemptIndex(c) > 0 {
		return fail(403, "basispoints_cross_route_retry_forbidden")
	}
	ctx = withQualityConsumerGroup(ctx, c)
	groupID := qualityRouteGroup(ctx)
	reader, _ := s.accountRepo.(AccountQualityHoldReader)
	if err := checkAccountQuality(ctx, reader, account.ID, groupID, model); err != nil {
		return fail(403, "basispoints_account_route_denied")
	}
	ctx = WithBPSExitSession(ctx, getAPIKeyIDFromContext(c), excelBPSInputScope(c, account, body))
	exit, err := s.excelExits.Acquire(ctx, account)
	if err != nil || exit == nil {
		return fail(503, "basispoints_exit_unavailable")
	}
	defer exit.Release()
	ctx = exit.Context(ctx)
	grant, err := s.excelAuthorization.Resolve(ctx, account, model, "text")
	if err != nil {
		return fail(403, "basispoints_authorization_denied")
	}
	if grant == nil {
		return fail(403, "basispoints_authorization_changed")
	}
	if !excelBPSGrantBound(account, *grant) {
		return fail(403, "basispoints_identity_mismatch")
	}
	if !IsForwardableOpenAIResponsesRequestPath(c) || (openAIResponsesRequestPathSuffix(c) != "" && openAIResponsesRequestPathSuffix(c) != "/compact") {
		return fail(400, "basispoints_endpoint_unsupported")
	}
	if isOpenAICompatMessagesBridgeBody(body) {
		return fail(400, "basispoints_messages_bridge_unsupported")
	}
	if account.isRateLimitActiveForKey("bps:" + model) {
		return fail(429, "basispoints_model_cooldown")
	}
	if IsImageGenerationIntent(openAIResponsesEndpoint, model, body) || isOpenAIImageGenerationModel(model) {
		if !GroupAllowsImageGeneration(apiKeyGroup(getAPIKeyFromContext(c))) {
			return fail(403, "basispoints_image_generation_denied")
		}
		return fail(400, "basispoints_image_generation_unsupported")
	}
	body, err = s.applyOpenAIFastPolicyToBody(ctx, account, model, body)
	if err != nil {
		var blocked *OpenAIFastBlockedError
		if errors.As(err, &blocked) {
			writeOpenAIFastPolicyBlockedResponse(c, blocked)
			return nil, true, blocked
		}
		return fail(400, "basispoints_service_tier_invalid")
	}
	images, search := excelBPSModes(body, account, compact)
	for _, permission := range []struct {
		needed bool
		mode   string
	}{{images, "image"}, {search, "search"}} {
		if !permission.needed {
			continue
		}
		capability, err := s.excelAuthorization.Resolve(ctx, account, model, permission.mode)
		if err != nil || capability == nil || !excelBPSGrantBound(account, *capability) || capability.Version != grant.Version || capability.Fence != grant.Fence || capability.AccountID != grant.AccountID || capability.UserID != grant.UserID {
			return fail(403, "basispoints_"+permission.mode+"_denied")
		}
		if permission.mode == "search" {
			if !validExcelBPSHeader(capability.SearchAccessToken) {
				return fail(403, "basispoints_search_scope_denied")
			}
			grant.SearchAccessToken = capability.SearchAccessToken
		}
	}
	SetOpsUpstreamModel(c, model)
	SetActualOpenAIUpstreamEndpoint(c, excelBPSResponsesPath)
	send := func(sendCtx context.Context, target, contentType, accept string, data io.Reader, dispatchModel string) (*http.Response, error) {
		if err := sendCtx.Err(); err != nil {
			return nil, err
		}
		if target == basispoints.ResponsesURL && dispatchModel != model {
			return nil, &excelBPSStatusError{403, "basispoints_model_not_allowed"}
		}
		if target == basispoints.SearchURL && !search || target == basispoints.AttachmentsURL && !images {
			return nil, &excelBPSStatusError{403, "basispoints_capability_denied"}
		}
		if qualityRouteGroup(sendCtx) != groupID || checkAccountQuality(sendCtx, reader, account.ID, groupID, model) != nil {
			return nil, &excelBPSStatusError{403, "basispoints_account_route_denied"}
		}
		// Recheck the request's grant and capability before each billable phase.
		// Rotation or revocation ends this request on its original exit.
		for _, permission := range []struct {
			mode   string
			needed bool
		}{
			{"text", true}, {"image", images && target != basispoints.SearchURL}, {"search", search && target != basispoints.AttachmentsURL},
		} {
			if !permission.needed {
				continue
			}
			current, err := s.excelAuthorization.Resolve(sendCtx, account, model, permission.mode)
			if err != nil || current == nil || !excelBPSGrantBound(account, *current) || current.Version != grant.Version || current.Fence != grant.Fence || current.AccessToken != grant.AccessToken || (permission.mode == "search" && current.SearchAccessToken != grant.SearchAccessToken) {
				return nil, &excelBPSStatusError{403, "basispoints_authorization_changed"}
			}
		}
		if err := sendCtx.Err(); err != nil {
			return nil, err
		}
		return s.sendExcelBPS(sendCtx, account, *grant, exit, model, target, contentType, accept, data)
	}
	wire, bridge, err := prepareExcelBPS(ctx, c, account, body, model, compact, send)
	if err != nil {
		return nil, true, writeExcelBPSError(c, err)
	}
	resp, err := excelBPSPostResponses(ctx, send, wire)
	if err != nil {
		return nil, true, writeExcelBPSError(c, err)
	}
	result := &OpenAIForwardResult{Model: requested, BillingModel: billing, UpstreamModel: model, UpstreamEndpoint: excelBPSResponsesPath, ReasoningEffort: &bridge.Effort, RequestedReasoningEffort: coalesceRequestedReasoningEffort(RequestedReasoningEffortFromContext(ctx), &bridge.RequestedEffort), ServiceTier: extractOpenAIServiceTierFromBody(wire), Stream: gjson.GetBytes(body, "stream").Bool(), RequestID: resp.Header.Get("x-request-id")}
	result, err = s.finishExcelBPS(ctx, c, resp, bridge, result, compact)
	if result != nil {
		result.Duration = time.Since(start)
	}
	if err != nil {
		err = writeExcelBPSError(c, err)
	}
	return result, true, err
}

// The native compatibility pipelines do not translate BPS responses. Report
// the supported endpoint before either pipeline acquires a different grant.
func (s *OpenAIGatewayService) rejectExcelBPSCompat(ctx context.Context, c *gin.Context, account *Account, model string, render func(*gin.Context, int, string, string)) error {
	if !ExcelModelCandidate(account, model, "text") {
		return nil
	}
	if s.excelAuthorization != nil {
		ready, err := s.excelAuthorization.RouteReady(ctx, account, model, "text")
		if err == nil && !ready {
			return nil
		}
		if err == nil {
			render(c, 400, "invalid_request_error", "This model uses Excel BPS. Send this request to /v1/responses.")
			MarkResponseCommitted(c)
			return &excelBPSStatusError{400, "basispoints_endpoint_unsupported"}
		}
	}
	render(c, 503, "api_error", "Excel authorization is unavailable")
	MarkResponseCommitted(c)
	return &excelBPSStatusError{503, "basispoints_authorization_unavailable"}
}
