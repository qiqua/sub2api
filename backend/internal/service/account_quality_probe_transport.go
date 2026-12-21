/**
 * [INPUT]: 依赖 Account 凭据/头部覆写配置及 claude、openai_compat 协议工具包
 * [OUTPUT]: 对外提供账号质量巡检 HTTP 请求构造器（OpenAI/Anthropic/Gemini/Grok/国产兼容）
 * [POS]: internal/service 的质量探测传输构造层，被 AccountTestService 巡检执行器调用
 * [PROTOCOL]: Update this header on change, then check GEMINI.md
 */
package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/claude"
	"github.com/Wei-Shaw/sub2api/internal/pkg/openai_compat"
)

const (
	qualityResponses = "openai_responses"
	qualityChat      = "chat_completions"
	qualityMessages  = "anthropic_messages"
	qualityGemini    = "gemini_generate_content"
	qualityGrok      = "grok_responses"
	qualityCN        = "provider_responses"
	qualityBedrock   = "bedrock_invoke"
	qualityVertex    = "vertex_messages"
)

var errQualityRequestUnavailable = errors.New("native request unavailable")

func (s *AccountTestService) qualityRoute(ctx context.Context, a *Account, requested string) (path, model string) {
	model = a.GetMappedModel(requested)
	if a.IsOpenAI() {
		model = resolveOpenAIAccountUpstreamModelForRequest(a, requested, false)
	}
	if isOpenAIImageModel(model) || isGrokImageGenerationModel(model) || isGrokVideoGenerationModel(model) || isImageGenerationModel(model) {
		return "", ""
	}
	switch {
	case a.IsOpenAI():
		if (a.Type != AccountTypeAPIKey && !a.IsOAuth()) || a.IsOpenAIAgentIdentity() || (s.pluginManager != nil && s.pluginManager.ShouldRouteOpenAIOAuth(a)) {
			return "", ""
		}
		if a.Type == AccountTypeAPIKey && !openai_compat.ShouldUseResponsesAPI(a.Extra) {
			return qualityChat, model
		}
		return qualityResponses, model
	case a.routesByModel() || a.RoutesProtocolByInbound():
		if a.Type != AccountTypeAPIKey || (a.IsOpenCodeGo() && IsOpenCodeUnsupportedModel(model)) {
			return "", ""
		}
		protocol := a.GetAPIProtocol()
		if a.routesByModel() {
			protocol = a.resolveModelRoutedProtocol(model)
			if s.openaiGatewayService != nil {
				protocol = s.openaiGatewayService.resolveUpstreamProtocolFor(ctx, a, "", model)
			}
		}
		switch protocol {
		case APIProtocolAdaptive, APIProtocolChatCompletions:
			return qualityChat, model
		case APIProtocolResponses:
			return qualityCN, model
		case APIProtocolAnthropic:
			return qualityMessages, model
		}
	case a.IsGemini():
		return qualityGemini, model
	case a.IsGrok():
		return qualityGrok, model
	case a.IsAnthropic():
		switch {
		case a.IsBedrock():
			if target, ok := ResolveBedrockModelID(a, requested); ok {
				return qualityBedrock, target
			}
		case a.Type == AccountTypeServiceAccount:
			if _, matched := a.ResolveMappedModel(requested); !matched {
				model = normalizeVertexAnthropicModelID(claude.NormalizeModelID(model))
			}
			return qualityVertex, model
		case a.Type == AccountTypeAPIKey || a.IsOAuth():
			return qualityMessages, model
		}
	case a.Platform == PlatformAntigravity && a.Type == AccountTypeAPIKey && a.GetCredential("base_url") != "":
		if strings.HasPrefix(model, "gemini-") {
			return qualityGemini, model
		}
		if strings.HasPrefix(model, "claude-") {
			return qualityMessages, model
		}
	}
	return "", ""
}

func (s *AccountTestService) qualitySend(req *http.Request, a *Account, pinnedModel string, run *AccountQualityRun) (*http.Response, error) {
	if a.ProxyID != nil && (a.Proxy == nil || a.Proxy.ID != *a.ProxyID) {
		return nil, errQualityRequestUnavailable
	}
	proxy := s.grokTestProxyURL(a)
	if a.ProxyID != nil && proxy == "" {
		return nil, errQualityRequestUnavailable
	}
	// Recheck after credential acquisition and model serialization, immediately before dispatch.
	if pinnedModel == "" || qualityHTTPWireModel(req) != pinnedModel || authorizeQualityProbe(req.Context(), s.accountRepo, a, pinnedModel, run) != nil {
		return nil, errAccountQualityHeld
	}
	// A charged probe is never replayable (including the Grok proxy fallback).
	req.GetBody = nil
	if a.IsOpenAI() && a.IsOAuth() || a.IsGrok() {
		return s.httpUpstream.Do(req, proxy, a.ID, a.Concurrency)
	}
	return s.httpUpstream.DoWithTLS(req, proxy, a.ID, a.Concurrency, s.tlsFPProfileService.ResolveTLSProfile(a))
}

func qualityPOST(ctx context.Context, endpoint string, body []byte) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err == nil {
		req.Header.Set("Content-Type", "application/json")
	}
	return req, err
}

func qualityResponsesPayload(model, prompt string, oauth bool) map[string]any {
	body := createOpenAITestPayload(model, oauth)
	body["input"] = []map[string]any{{"role": "user", "content": []map[string]string{{"type": "input_text", "text": prompt}}}}
	body["stream"] = oauth
	return body
}

func qualityCodexRequest(ctx context.Context, a *Account, model, endpoint, prompt string, compact bool) (*http.Request, error) {
	token := a.GetOpenAIAccessToken()
	if token == "" || a.IsOpenAIAgentIdentity() {
		return nil, errQualityRequestUnavailable
	}
	payload := qualityResponsesPayload(model, prompt, true)
	if compact {
		delete(payload, "stream")
		delete(payload, "store")
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	req, err := qualityPOST(WithHTTPUpstreamProfile(ctx, HTTPUpstreamProfileOpenAI), endpoint, body)
	if err != nil {
		return nil, err
	}
	req.Host = "chatgpt.com"
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("OpenAI-Beta", "responses=experimental")
	req.Header.Set("Accept", "text/event-stream")
	if compact {
		req.Header.Set("Accept", "application/json")
	}
	canonical := resolveCodexOutboundIdentity("")
	req.Header.Set("Originator", canonical.originator)
	req.Header.Set("User-Agent", canonical.userAgent)
	setOpenAIChatGPTAccountHeaders(req.Header, a)
	enforceCodexIdentityHeadersWithUA(req.Header, a.GetOpenAIUserAgent())
	a.ApplyHeaderOverrides(ctx, req.Header)
	return req, nil
}

func (s *AccountTestService) qualityRequest(ctx context.Context, a *Account, model, path, prompt string) (*http.Request, error) {
	ctx = WithHTTPUpstreamRedirectsDisabled(ctx)
	if path == qualityResponses && a.IsOAuth() {
		return qualityCodexRequest(ctx, a, model, chatgptCodexAPIURL, prompt, false)
	}
	if path == qualityMessages || path == qualityBedrock || path == qualityVertex {
		return s.qualityClaudeRequest(ctx, a, model, path, prompt)
	}
	if path == qualityGemini {
		body := createGeminiTestPayload(model, prompt)
		var req *http.Request
		var err error
		switch a.Type {
		case AccountTypeAPIKey:
			if a.Platform == PlatformAntigravity {
				base, err := s.validateUpstreamBaseURL(a.GetGeminiBaseURL(""))
				if err != nil || a.GetCredential("api_key") == "" {
					return nil, errQualityRequestUnavailable
				}
				url, err := buildGeminiAIStudioModelActionURL(base, model, "streamGenerateContent", true)
				if err != nil {
					return nil, err
				}
				req, err = qualityPOST(ctx, url, body)
				if err != nil {
					return nil, err
				}
				req.Header.Set("x-goog-api-key", a.GetCredential("api_key"))
			} else {
				req, err = s.buildGeminiAPIKeyRequest(ctx, a, model, body)
			}
		case AccountTypeOAuth:
			req, err = s.buildGeminiOAuthRequest(ctx, a, model, body)
		case AccountTypeServiceAccount:
			req, err = s.buildGeminiServiceAccountRequest(ctx, a, model, body)
		default:
			return nil, errQualityRequestUnavailable
		}
		if err == nil {
			a.ApplyHeaderOverrides(ctx, req.Header)
		}
		return req, err
	}
	var endpoint, token string
	var payload map[string]any
	if path == qualityGrok {
		var err error
		endpoint, err = buildGrokResponsesURL(a, s.cfg, s.settingService)
		if err != nil {
			return nil, err
		}
		token, err = s.grokTestAccessToken(ctx, a)
		if err != nil {
			return nil, err
		}
		payload = qualityResponsesPayload(model, prompt, false)
		payload["stream"] = true
	} else {
		token = a.GetOpenAIProtocolAPIKey()
		base := a.GetOpenAIBaseURL()
		if path == qualityCN && a.IsAdaptiveAPIProtocol() {
			base = a.GetCNProtocolBaseURL(APIProtocolResponses)
		}
		base, err := s.validateUpstreamBaseURL(base)
		if err != nil {
			return nil, err
		}
		ctx = WithHTTPUpstreamProfile(ctx, HTTPUpstreamProfileOpenAI)
		if path == qualityChat {
			endpoint = buildOpenAIChatCompletionsURL(base)
			payload = createOpenAIChatCompletionsTestPayload(model, prompt)
			payload["stream"] = false
		} else {
			endpoint = buildOpenAIResponsesURLForPlatform(a.Platform, base)
			payload = qualityResponsesPayload(model, prompt, false)
			if path == qualityCN {
				delete(payload, "instructions")
			}
		}
	}
	if token == "" {
		return nil, errQualityRequestUnavailable
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	if path == qualityCN {
		body, err = normalizeDeepSeekResponsesRequestBody(a, body)
		if err != nil {
			return nil, err
		}
	}
	req, err := qualityPOST(ctx, endpoint, body)
	if err != nil {
		return nil, err
	}
	if path == qualityGrok {
		s.applyGrokTestRequestHeaders(req, a, token, "text/event-stream")
	} else {
		req.Header.Set("Accept", "application/json")
		req.Header.Set("Authorization", "Bearer "+token)
		applyOpenCodeUpstreamUserAgent(a, endpoint, req.Header)
		a.ApplyHeaderOverrides(ctx, req.Header)
		applyOpenCodeSessionHeader(nil, a, endpoint, req.Header, body)
	}
	return req, nil
}

func (s *AccountTestService) qualityClaudeRequest(ctx context.Context, a *Account, model, path, prompt string) (*http.Request, error) {
	payload, err := createPelicanClaudeTestPayload(model, prompt)
	if err != nil {
		return nil, err
	}
	payload["stream"] = false
	payload["max_tokens"] = 256
	if path == qualityBedrock {
		payload = buildBedrockTestPayload(model)
		payload["messages"] = []map[string]string{{"role": "user", "content": prompt}}
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	if path == qualityVertex {
		if s.claudeTokenProvider == nil {
			return nil, errQualityRequestUnavailable
		}
		body, err = buildVertexAnthropicRequestBody(body)
		if err != nil {
			return nil, err
		}
		endpoint, err := buildVertexAnthropicURL(a.VertexProjectID(), a.VertexLocation(model), model, false)
		if err != nil {
			return nil, err
		}
		token, err := s.claudeTokenProvider.GetAccessToken(ctx, a)
		if err != nil || token == "" {
			return nil, errQualityRequestUnavailable
		}
		req, err := qualityPOST(ctx, endpoint, body)
		if err == nil {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		return req, err
	}
	if path == qualityBedrock {
		req, err := qualityPOST(ctx, BuildBedrockURL(bedrockRuntimeRegion(a), model, false), body)
		if err != nil {
			return nil, err
		}
		if a.IsBedrockAPIKey() {
			if a.GetCredential("api_key") == "" {
				return nil, errQualityRequestUnavailable
			}
			req.Header.Set("Authorization", "Bearer "+a.GetCredential("api_key"))
		} else {
			signer, err := NewBedrockSignerFromAccount(a)
			if err != nil {
				return nil, err
			}
			if err := signer.SignRequest(ctx, req, body); err != nil {
				return nil, err
			}
		}
		return req, nil
	}
	token, endpoint, base := a.GetCredential("access_token"), testClaudeAPIURL, ""
	if !a.IsOAuth() {
		base, token = a.GetBaseURL(), a.GetCredential("api_key")
		multi := a.routesByModel() || a.RoutesProtocolByInbound()
		if multi {
			base, token = a.GetAnthropicProtocolBaseURL(), a.GetOpenAIProtocolAPIKey()
		}
		base, err = s.validateUpstreamBaseURL(base)
		if err != nil {
			return nil, err
		}
		endpoint = buildAnthropicMessagesURL(base)
		if multi {
			endpoint = nativeAnthropicMessagesURL(a, base)
		}
	}
	if token == "" {
		return nil, errQualityRequestUnavailable
	}
	req, err := qualityPOST(ctx, endpoint, body)
	if err != nil {
		return nil, err
	}
	for k, v := range claude.DefaultHeaders() {
		req.Header.Set(k, v)
	}
	req.Header.Set("anthropic-version", "2023-06-01")
	req.Header.Set("Accept", "application/json")
	if a.IsOAuth() {
		req.Header.Set("anthropic-beta", claude.DefaultBetaHeader)
		req.Header.Set("Authorization", "Bearer "+token)
	} else {
		req.Header.Set("anthropic-beta", claude.APIKeyBetaHeader)
		setAnthropicAPIKeyAuthHeader(req.Header, a, token, base)
	}
	applyOpenCodeUpstreamUserAgent(a, endpoint, req.Header)
	a.ApplyHeaderOverrides(ctx, req.Header)
	applyOpenCodeSessionHeader(nil, a, endpoint, req.Header, body)
	return req, nil
}
