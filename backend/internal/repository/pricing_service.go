/**
 * [INPUT]: 依赖 internal/pkg/httpclient 构建可选代理 HTTP 客户端，依赖 internal/util/urlvalidator 做 DNS 解析 IP 安全校验
 * [OUTPUT]: 对外提供 NewPricingRemoteClient，实现 service.PricingRemoteClient 与全局模型价卡防重定向拉取能力（FetchCatalogJSON）
 * [POS]: repository 层远程价格数据读取适配器，为 PricingService 与全局模型价卡审阅提供受限大小与防 SSRF 重定向的远程抓取
 * [PROTOCOL]: Update this header on change, then check GEMINI.md
 */

package repository

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/httpclient"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/Wei-Shaw/sub2api/internal/util/urlvalidator"
)

// ============================================================================
// 远程价格客户端定义与构造
// ============================================================================

type pricingRemoteClient struct {
	httpClient *http.Client
}

// pricingRemoteClientError 代理初始化失败时的错误占位客户端
// 所有请求直接返回初始化错误，禁止回退到直连
type pricingRemoteClientError struct {
	err error
}

func (c *pricingRemoteClientError) FetchPricingJSON(_ context.Context, _ string) ([]byte, error) {
	return nil, c.err
}

func (c *pricingRemoteClientError) FetchCatalogJSON(ctx context.Context, raw string) ([]byte, error) {
	return c.FetchPricingJSON(ctx, raw)
}

func (c *pricingRemoteClientError) FetchHashText(_ context.Context, _ string) (string, error) {
	return "", c.err
}

// NewPricingRemoteClient 创建定价数据远程客户端
func NewPricingRemoteClient(proxyURL string, allowDirectOnProxyError bool) service.PricingRemoteClient {
	sharedClient, err := httpclient.GetClient(httpclient.Options{
		Timeout:  30 * time.Second,
		ProxyURL: proxyURL,
	})
	if err != nil {
		if strings.TrimSpace(proxyURL) != "" && !allowDirectOnProxyError {
			slog.Warn("proxy client init failed, all requests will fail", "service", "pricing", "error", err)
			return &pricingRemoteClientError{err: fmt.Errorf("proxy client init failed and direct fallback is disabled; set security.proxy_fallback.allow_direct_on_error=true to allow fallback: %w", err)}
		}
		sharedClient = &http.Client{Timeout: 30 * time.Second}
	}
	return &pricingRemoteClient{
		httpClient: sharedClient,
	}
}

// ============================================================================
// 价格 JSON 与哈希拉取（防重定向 + 32 MiB 体积上限）
// ============================================================================

func (c *pricingRemoteClient) FetchPricingJSON(ctx context.Context, rawURL string) ([]byte, error) {
	return fetchPricingBody(ctx, c.httpClient, rawURL)
}

// FetchCatalogJSON 拉取管理员选定的价格目录 JSON：强校验解析后 IP 并禁止跨域重定向。
func (c *pricingRemoteClient) FetchCatalogJSON(ctx context.Context, raw string) ([]byte, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return nil, err
	}
	if err = urlvalidator.ValidateResolvedIP(u.Hostname()); err != nil {
		return nil, err
	}
	client := *c.httpClient
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return fetchPricingBody(ctx, &client, raw)
}

func fetchPricingBody(ctx context.Context, client *http.Client, targetURL string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return nil, err
	}

	//nolint:gosec // G704: targetURL 已由 PricingService 白名单与 urlvalidator 校验主机及解析 IP
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}

	const maxSize = 32 << 20
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxSize+1))
	if len(body) > maxSize {
		return nil, fmt.Errorf("price file exceeds 32 MiB")
	}
	return body, err
}

func (c *pricingRemoteClient) FetchHashText(ctx context.Context, targetURL string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return "", err
	}

	//nolint:gosec // G704: targetURL 已由 PricingService.validatePricingURL 校验域名白名单
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("HTTP %d", resp.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if err != nil {
		return "", err
	}

	hash := strings.TrimSpace(string(body))
	parts := strings.Fields(hash)
	if len(parts) > 0 {
		return parts[0], nil
	}
	return hash, nil
}
