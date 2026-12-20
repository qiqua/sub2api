package service

/**
 * [INPUT]: 依赖 PluginManager、qualityGuardedHTTP、applyCodexRequestCompression 与 OAuth429Service
 * [OUTPUT]: 对外提供 doOpenAIUpstream 与 doOpenAIAccountTestUpstream 统一上游传输封装
 * [POS]: 位于 service 层 OpenAI OAuth 传输边界，保证质量熔断守卫在 Codex zstd 压缩前读取明文模型并衔接 429 观测
 * [PROTOCOL]: Update this header on change, then check GEMINI.md
 */

import (
	"errors"
	"net/http"
)

func (s *OpenAIGatewayService) SetPluginManager(manager *PluginManager) {
	s.pluginManager = manager
}

// doOpenAIUpstream 只在 OpenAI OAuth 能力绑定已启用时把真实请求交给插件。
// 插件返回标准 http.Response，响应解析、错误映射、SSE 和计费仍由现有核心链处理。
func (s *OpenAIGatewayService) doOpenAIUpstream(request *http.Request, proxyURL string, account *Account) (*http.Response, error) {
	if s.pluginManager != nil {
		if err := s.qualityGuard.request(request, account.ID); err != nil {
			return nil, err
		}
		response, handled, err := s.pluginManager.RoundTripOpenAIOAuth(request.Context(), request, proxyURL, account)
		if handled {
			return response, err
		}
	}
	upstream := s.httpUpstream
	if guarded, ok := upstream.(qualityGuardedHTTP); ok {
		if err := guarded.guard.request(request, account.ID); err != nil {
			return nil, err
		}
		upstream = guarded.HTTPUpstream
	}
	// Compress only what goes over the wire, after every step that reads or
	// rewrites the body (including plugins and quality guard) has run.
	if err := applyCodexRequestCompression(request, account); err != nil {
		return nil, err
	}
	observation := s.oauth429.beginBusinessRequest(request, proxyURL, account)
	response, err := upstream.Do(request, proxyURL, account.ID, account.Concurrency)
	if observation != nil {
		s.oauth429.ObserveOAuth429HTTP(*observation, request, response, err)
	}
	return response, err
}

// doOpenAIAccountTestUpstream 让 OpenAI OAuth 账号测试与真实转发使用同一插件路径。
// API Key 和未命中插件的账号保持各自原有的 HTTPUpstream 行为。
func (s *AccountTestService) doOpenAIAccountTestUpstream(
	request *http.Request,
	proxyURL string,
	account *Account,
	useTLSFallback bool,
) (*http.Response, error) {
	if manualChallengeFromContext(request.Context()) != nil {
		if s.pluginManager != nil && s.pluginManager.ShouldRouteOpenAIOAuth(account) {
			return nil, errors.New("the enabled OpenAI OAuth plugin cannot pin the selected account for a challenge")
		}
	} else if s.pluginManager != nil {
		response, handled, err := s.pluginManager.RoundTripOpenAIOAuth(request.Context(), request, proxyURL, account)
		if handled {
			return response, err
		}
	}
	if useTLSFallback {
		return s.httpUpstream.DoWithTLS(
			request,
			proxyURL,
			account.ID,
			account.Concurrency,
			s.tlsFPProfileService.ResolveTLSProfile(account),
		)
	}
	return s.httpUpstream.Do(request, proxyURL, account.ID, account.Concurrency)
}
