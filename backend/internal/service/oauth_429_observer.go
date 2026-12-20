package service

/**
 * [INPUT]: 依赖 internal/pkg/openai 模型归一化能力、ctxkey 请求上下文与 Codex 限流响应头解析器
 * [OUTPUT]: 对外提供 OAuth429ReviewModel、OAuth429RouteMatches、OAuth429RouteHash 及业务 429 采样方法
 * [POS]: 位于 service 层 OpenAI OAuth 限流复测观测入口，在真实业务响应返回后异步投递高阶模型 429 样本
 * [PROTOCOL]: Update this header on change, then check GEMINI.md
 */

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"math"
	"net/http"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
	"github.com/tidwall/gjson"
)

const (
	oauth429Responses = "/backend-api/codex/responses"
	oauth429Compact   = "/backend-api/codex/responses/compact"
)

func OAuth429ReviewModel(model string) bool {
	canonical := normalizeKnownOpenAICodexModel(model)
	switch canonical {
	case "gpt-5.6-sol", "gpt-6-sol", "gpt-6-astra", "gpt-6.1-sol", "gpt-6.2-sol", "gpt-6.2-astra", "gpt-6.3-astra":
		return true
	}
	return openai.GPT63ModelID(canonical) != ""
}

func OAuth429RouteMatches(a *Account, requestModel, model, endpoint string, compactFallback ...string) bool {
	if a == nil || a.Platform != PlatformOpenAI || a.Type != AccountTypeOAuth || a.ParentAccountID != nil || requestModel == "" || !OAuth429ReviewModel(model) {
		return false
	}
	compact := endpoint == oauth429Compact
	if (!compact && endpoint != oauth429Responses) || (compact && !a.AllowsOpenAICompact()) || !supportsOpenAIRequestModel(a, requestModel, compact) {
		return false
	}
	target := resolveOpenAIAccountUpstreamModelForRequest(a, requestModel, compact)
	if compact && len(compactFallback) > 0 && compactFallback[0] != "" {
		if _, matched := a.ResolveCompactMappedModel(requestModel); !matched {
			target = resolveOpenAIAccountUpstreamModelForRequest(a, compactFallback[0], false)
		}
	}
	return target == model
}

// Include credentials and proxy identity only in the fingerprint. Neither the
// observation queue nor the persisted history ever contains a bearer or proxy URL.
func OAuth429RouteHash(a *Account) string {
	if a == nil || a.GetOpenAIAccessToken() == "" || (a.ProxyID != nil && (a.Proxy == nil || a.Proxy.ID != *a.ProxyID)) || (a.ProxyID == nil && a.Proxy != nil) {
		return ""
	}
	proxy := ""
	if a.Proxy != nil {
		proxy = a.Proxy.URL()
	}
	raw, err := json.Marshal([]any{a.ID, a.ProxyID, proxy, a.GetChatGPTAccountID(), a.IsChatGPTAccountFedRAMP(), a.GetOpenAIAccessToken(), a.GetOpenAIUserAgent(), a.Credentials["header_overrides"], a.IsOpenAIPassthroughEnabled()})
	if err != nil {
		return ""
	}
	return oauth429Digest(raw)
}

func oauth429Digest(raw []byte) string {
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

type oauth429WireModelKey struct{}

func (s *OAuth429Service) withWireModel(ctx context.Context, body []byte) context.Context {
	if s == nil || s.enabledRevision.Load() == 0 {
		return ctx
	}
	model := gjson.GetBytes(body, "model").String()
	if len(model) == 0 || len(model) > 256 || !OAuth429ReviewModel(model) {
		return ctx
	}
	return context.WithValue(ctx, oauth429WireModelKey{}, model)
}

func (s *OAuth429Service) beginBusinessRequest(req *http.Request, proxyURL string, a *Account) *OAuth429Observation {
	if s == nil || req == nil || a == nil || a.Platform != PlatformOpenAI || a.Type != AccountTypeOAuth || a.ParentAccountID != nil {
		return nil
	}
	revision := s.enabledRevision.Load()
	if revision == 0 || req.Method != http.MethodPost || req.URL == nil || req.URL.Scheme != "https" || req.URL.Host != "chatgpt.com" || req.URL.User != nil || req.URL.RawQuery != "" || (req.URL.Path != oauth429Responses && req.URL.Path != oauth429Compact) {
		return nil
	}
	ctx := req.Context()
	wire, _ := ctx.Value(oauth429WireModelKey{}).(string)
	requested, _ := ctx.Value(ctxkey.Model).(string)
	id, _ := ctx.Value(ctxkey.ClientRequestID).(string)
	if wire == "" || requested == "" || len(requested) > 256 || id == "" || ctx.Err() != nil || (a.ProxyID == nil && proxyURL != "") || (a.ProxyID != nil && (a.Proxy == nil || proxyURL != a.Proxy.URL())) {
		return nil
	}
	// A token refresh or a header override may have changed the actual wire
	// identity. If a worker cannot reproduce it, leave the request out.
	if req.Header.Get("Authorization") != "Bearer "+a.GetOpenAIAccessToken() || req.Header.Get("Chatgpt-Account-Id") != a.GetChatGPTAccountID() {
		return nil
	}
	hash := OAuth429RouteHash(a)
	if hash == "" {
		return nil
	}
	return &OAuth429Observation{AccountID: a.ID, Revision: revision, Model: wire, RequestModel: requested, Endpoint: req.URL.Path, CompactFallback: s.compactFallback, Request: oauth429Digest([]byte(id)), RouteHash: hash, StartedAt: time.Now().UTC()}
}

// Called on direct HTTPUpstream.Do only, after plugin/admission decisions and
// before error translation. Do not consume the business response body here.
func (s *OAuth429Service) ObserveOAuth429HTTP(o OAuth429Observation, request *http.Request, resp *http.Response, err error) {
	if s == nil || err != nil || request == nil || request.Context().Err() != nil || resp == nil || resp.Request == nil || resp.Request.URL == nil || request.URL == nil || resp.Request.URL.String() != request.URL.String() || resp.Request.Method != http.MethodPost || resp.Request.Response != nil || resp.StatusCode < 200 || resp.StatusCode > 599 || o.Revision != s.enabledRevision.Load() {
		return
	}
	o.At = time.Now().UTC()
	o.Status = resp.StatusCode
	o.RetryAt = oauth429NotBefore(resp.Header, o.At)
	select {
	case s.samples <- o:
	default:
		s.dropped.Add(1)
	}
}

// Unusable reset information fails closed beyond the lifetime of the review.
func oauth429NotBefore(h http.Header, now time.Time) time.Time {
	var retry time.Time
	if raw := strings.TrimSpace(h.Get("Retry-After")); raw != "" {
		at := parseRetryAfterResetTime(h, now)
		if at == nil || (at.Before(now) && !strings.Contains(raw, ",")) {
			return now.Add(24 * time.Hour)
		}
		retry = *at
	}
	if usage := ParseCodexRateLimitHeaders(h).Normalize(); usage != nil {
		for _, w := range []struct {
			used  *float64
			reset *int
		}{{usage.Used5hPercent, usage.Reset5hSeconds}, {usage.Used7dPercent, usage.Reset7dSeconds}} {
			if w.used == nil || *w.used < 100 {
				continue
			}
			if w.reset == nil || *w.reset <= 0 || int64(*w.reset) > math.MaxInt64/int64(time.Second) {
				return now.Add(24 * time.Hour)
			}
			if reset := now.Add(time.Duration(*w.reset) * time.Second); reset.After(retry) {
				retry = reset
			}
		}
	}
	return retry
}
