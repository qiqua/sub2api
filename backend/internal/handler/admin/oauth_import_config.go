/**
 * [INPUT]: 依赖 OAuthImportConfigRepository、OpenAIOAuthService、AdminService 与 OIDC ID Token 校验器
 * [OUTPUT]: 对外提供 RegisterOAuthImportConfigRoutes、OAuth 导入门禁读写及 2FA 授权完成导入接口
 * [POS]: internal/handler/admin 的 OAuth 安全导入配置与异步隐私同步扩展处理器
 * [PROTOCOL]: Update this header on change, then check GEMINI.md
 */
package admin

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

func (h *AccountHandler) SetOAuthImportConfigRepository(repo service.OAuthImportConfigRepository) {
	h.oauthImportConfig = repo
}

func RegisterOAuthImportConfigRoutes(admin *gin.RouterGroup, h *AccountHandler) {
	group := admin.Group("/oauth-import-config")
	group.GET("/:platform", h.GetOAuthImportConfig)
	group.PATCH("/:platform", h.PatchOAuthImportConfig)
	group.POST("/completed/openai", h.ImportCompletedOpenAIOAuth)
}

func (h *AccountHandler) allowOAuthImport(c *gin.Context) bool {
	role, ok := middleware.GetUserRoleFromContext(c)
	if !ok || role != service.RoleAdmin || service.CheckOAuthImportAccess(c.Request.Context()) != nil {
		response.Forbidden(c, "A full administrator is required")
		return false
	}
	if h.oauthImportConfig == nil {
		response.Error(c, http.StatusServiceUnavailable, "OAuth imports are unavailable")
		return false
	}
	return true
}

func (h *AccountHandler) GetOAuthImportConfig(c *gin.Context) {
	if !h.allowOAuthImport(c) {
		return
	}
	policy, err := h.oauthImportConfig.GetPolicy(c.Request.Context(), c.Param("platform"))
	if !response.ErrorFrom(c, err) {
		response.Success(c, policy)
	}
}

func (h *AccountHandler) PatchOAuthImportConfig(c *gin.Context) {
	if !h.allowOAuthImport(c) {
		return
	}
	var patch map[string]json.RawMessage
	if !decodeOAuthImportBody(c, &patch) {
		return
	}
	policy, err := h.oauthImportConfig.PatchPolicy(c.Request.Context(), c.Param("platform"), patch)
	if !response.ErrorFrom(c, err) {
		response.Success(c, policy)
	}
}

func decodeOAuthImportBody(c *gin.Context, dst any) bool {
	decoder := json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, 128*1024))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(dst); err != nil || decoder.Decode(new(any)) != io.EOF {
		response.BadRequest(c, "Invalid OAuth import request")
		return false
	}
	return true
}

func (h *AccountHandler) createImportedOAuth(ctx context.Context, input *service.CreateAccountInput, source service.OAuthImportSource) (*service.Account, bool, error) {
	if h.oauthImportConfig == nil {
		return nil, false, infraerrors.New(http.StatusServiceUnavailable, "OAUTH_IMPORT_UNAVAILABLE", "OAuth imports are unavailable")
	}
	account, created, err := h.oauthImportConfig.CreateImport(ctx, input, source)
	if err == nil && account == nil {
		return nil, false, infraerrors.New(http.StatusInternalServerError, "OAUTH_IMPORT_FAILED", "OAuth import did not return an account")
	}
	if err == nil && created && account.Schedulable && account.Platform == service.PlatformOpenAI && h.adminService != nil {
		// Deep-copy account maps before spawning background privacy check to avoid racing with HTTP response serialization.
		accountCopy := cloneImportedAccountForAsyncPrivacy(account)
		go func() {
			defer func() {
				if recover() != nil {
					slog.Warn("oauth_import_privacy_failed", "account_id", accountCopy.ID)
				}
			}()
			privacyCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			h.adminService.EnsureOpenAIPrivacy(privacyCtx, accountCopy)
		}()
	}
	return account, created, err
}

func cloneImportedAccountForAsyncPrivacy(src *service.Account) *service.Account {
	if src == nil {
		return nil
	}
	cp := *src
	if src.Credentials != nil {
		cp.Credentials = make(map[string]any, len(src.Credentials))
		for k, v := range src.Credentials {
			cp.Credentials[k] = v
		}
	}
	if src.Extra != nil {
		cp.Extra = make(map[string]any, len(src.Extra))
		for k, v := range src.Extra {
			cp.Extra[k] = v
		}
	}
	if len(src.GroupIDs) > 0 {
		cp.GroupIDs = append([]int64(nil), src.GroupIDs...)
	}
	return &cp
}

// An imported file is never evidence of interactive MFA. Inspect only the ID token obtained
// directly from the provider's TLS token endpoint using the server-held PKCE verifier.
func providerConfirmedMFA(info *service.OpenAITokenInfo, now time.Time) bool {
	if info == nil || info.ClientID == "" {
		return false
	}
	claims, err := openai.ParseIDToken(info.IDToken)
	if err != nil || claims.Iss != "https://auth.openai.com" || !slices.Contains(claims.Aud, info.ClientID) || claims.Sub == "" || claims.Exp <= now.Unix() {
		return false
	}
	return slices.Contains(claims.AMR, "mfa") || (slices.Contains(claims.AMR, "pwd") && slices.Contains(claims.AMR, "otp"))
}

func (h *AccountHandler) ImportCompletedOpenAIOAuth(c *gin.Context) {
	if !h.allowOAuthImport(c) {
		return
	}
	if h.openaiOAuthService == nil {
		response.Error(c, http.StatusServiceUnavailable, "OAuth authorization is unavailable")
		return
	}
	var req struct {
		SessionID string `json:"session_id"`
		Code      string `json:"code"`
		State     string `json:"state"`
		Name      string `json:"name"`
		ProxyID   *int64 `json:"proxy_id"`
	}
	if !decodeOAuthImportBody(c, &req) {
		return
	}
	if req.SessionID == "" || req.Code == "" || req.State == "" || len([]rune(req.Name)) > 100 || (req.ProxyID != nil && *req.ProxyID <= 0) {
		response.BadRequest(c, "A valid authorization session, code and returned state are required")
		return
	}
	ctx := c.Request.Context()
	info, err := h.openaiOAuthService.ExchangeCode(ctx, &service.OpenAIExchangeCodeInput{SessionID: req.SessionID, Code: req.Code, State: req.State})
	if err != nil {
		// Token-exchange errors may contain the provider's raw response body.
		response.Error(c, infraerrors.Code(err), "Authorization exchange failed. Start a new sign-in session.")
		return
	}
	if !providerConfirmedMFA(info, time.Now()) {
		response.BadRequest(c, "The provider did not confirm multi-factor authentication for this authorization")
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = info.Email
	}
	if name == "" {
		name = "OpenAI OAuth"
	}
	account, created, err := h.createImportedOAuth(ctx, &service.CreateAccountInput{
		Name: name, Platform: service.PlatformOpenAI, Type: service.AccountTypeOAuth,
		Credentials: h.openaiOAuthService.BuildAccountCredentials(info), ProxyID: req.ProxyID,
		Concurrency: 3, Priority: 50, SkipDefaultGroupBind: true,
	}, service.OAuthImportTwoFA)
	if response.ErrorFrom(c, err) {
		return
	}
	out := gin.H{"account_id": account.ID, "created": created, "schedulable": account.Schedulable}
	if reason, ok := account.Extra["oauth_import_pause_reason"].(string); !account.Schedulable && ok {
		out["pause_reason"] = reason
	}
	response.Success(c, out)
}
