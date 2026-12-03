package service

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/tidwall/gjson"
)

// ProbeOAuth429Native consumes the already-fenced account snapshot, final wire
// model and original endpoint. It performs one dispatch and returns no body.
func (s *AccountTestService) ProbeOAuth429Native(ctx context.Context, account *Account, resolvedModel, endpoint string) (status int, retryAt time.Time, verdict string) {
	compact := endpoint == oauth429Compact
	if ctx == nil || ctx.Err() != nil || s == nil || s.httpUpstream == nil || account == nil || account.ID <= 0 || !account.IsOpenAIOAuth() || account.IsShadow() || account.IsOpenAIPersonalAccessToken() || account.IsOpenAIAgentIdentity() || account.IsSyntheticUITest() || !OAuth429ReviewModel(resolvedModel) || (!compact && endpoint != oauth429Responses) || (s.pluginManager != nil && s.pluginManager.ShouldRouteOpenAIOAuth(account)) {
		return 0, time.Time{}, "unknown"
	}
	ctx, cancel := context.WithTimeout(WithHTTPUpstreamRedirectsDisabled(ctx), qualityProbeTimeout)
	defer cancel()
	req, err := qualityCodexRequest(ctx, account, resolvedModel, "https://chatgpt.com"+endpoint, "Reply with a short greeting.", compact)
	if err != nil || ctx.Err() != nil {
		return 0, time.Time{}, "unknown"
	}
	resp, err := s.qualitySend(req, account, resolvedModel, nil)
	if err != nil || resp == nil {
		return 0, time.Time{}, "unknown"
	}
	status = resp.StatusCode
	if resp.Body != nil {
		defer func() { _ = resp.Body.Close() }()
	}
	switch status {
	case http.StatusUnauthorized, http.StatusForbidden:
		return status, time.Time{}, "auth_error"
	case http.StatusOK, http.StatusTooManyRequests:
	default:
		return status, time.Time{}, "unknown"
	}
	if resp.Body == nil || ctx.Err() != nil {
		return status, time.Time{}, "unknown"
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, qualityProbeBodyLimit+1))
	if err != nil || len(body) > qualityProbeBodyLimit || ctx.Err() != nil {
		return status, time.Time{}, "unknown"
	}
	if status == http.StatusTooManyRequests {
		retryAt, verdict = qualityOAuth429(resp.Header, body, time.Now())
		return status, retryAt, verdict
	}
	if compact {
		v := gjson.ParseBytes(body)
		if json.Valid(body) && v.Get("object").Str == "response.compaction" && qualityReportedModelMatches(resolvedModel, v.Get("model")) && v.Get("error").Type == gjson.Null && (!v.Get("status").Exists() || v.Get("status").Str == "completed") {
			for _, item := range v.Get("output").Array() {
				if isResponsesCompactionItemType(item.Get("type").Str) && strings.TrimSpace(item.Get("encrypted_content").Str) != "" {
					return status, time.Time{}, "success"
				}
			}
		}
	} else if answer, ok, clipped := qualityNativeAnswer(qualityResponses, resolvedModel, body, resp.Header.Get("Content-Type"), true); ok && !clipped && strings.TrimSpace(answer) != "" {
		return status, time.Time{}, "success"
	}
	return status, time.Time{}, "unknown"
}

// Quota and unrecognized error envelopes cannot authorize degradation. Only
// consume structured quota fields; never expose the upstream diagnostic text.
func qualityOAuth429(header http.Header, body []byte, now time.Time) (time.Time, string) {
	latest := oauth429NotBefore(header, now)
	update := func(t time.Time) {
		if t.After(now) && t.After(latest) {
			latest = t
		}
	}
	quota := false
	if limits := ParseCodexRateLimitHeaders(header).Normalize(); limits != nil {
		quota = (limits.Used5hPercent != nil && *limits.Used5hPercent >= 100) ||
			(limits.Used7dPercent != nil && *limits.Used7dPercent >= 100)
	}
	rateLimit := false
	if json.Valid(body) {
		v := gjson.GetBytes(body, "error")
		for _, key := range []string{"code", "type"} {
			switch v.Get(key).Str {
			case "insufficient_quota", "billing_hard_limit_reached":
				return latest, "unknown"
			case "usage_limit_reached", "GoUsageLimitError":
				quota = true
			case "rate_limit_exceeded", "rate_limit_error", "too_many_requests":
				rateLimit = true
			case "", "requests", "tokens":
			default:
				return latest, "unknown"
			}
		}
		if reset := parseOpenAIRateLimitResetTime(body); reset != nil {
			update(time.Unix(*reset, 0))
		}
	}
	if quota && !latest.IsZero() {
		return latest, "quota"
	}
	if !quota && (rateLimit || len(body) == 0) {
		return latest, "rate_limited"
	}
	return latest, "unknown"
}
