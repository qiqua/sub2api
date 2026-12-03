package service

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
	"github.com/Wei-Shaw/sub2api/internal/pkg/proxyurl"
	"github.com/Wei-Shaw/sub2api/internal/pkg/proxyutil"
)

const (
	excelOAuthIssuer    = "https://auth.openai.com"
	excelSearchAudience = "https://chatgpt.com/backend-api/codex/alpha/search"
)

var (
	errExcelUnavailable = errors.New("Excel OAuth provider unavailable")
	errExcelGrant       = errors.New("Excel OAuth grant could not be verified")
	excelPKCEVerifier   = regexp.MustCompile(`^[a-zA-Z0-9._~-]{43,128}$`)
)

// excelTokens lives exclusively in the authenticated, encrypted grant store. The
// policy fields are the verified claims of this access token, replaced on rotation.
// This type must never be used as an API response.
type excelTokens struct {
	AccessToken  string    `json:"access_token"`
	RefreshToken string    `json:"refresh_token"`
	AccountID    string    `json:"chatgpt_account_id"`
	UserID       string    `json:"chatgpt_user_id"`
	ExpiresAt    time.Time `json:"expires_at"`
	Issuer       string    `json:"issuer"`
	ClientID     string    `json:"client_id"`
	Audience     string    `json:"audience"`
	BPSScope     string    `json:"bps_scope"`
	SearchScope  string    `json:"search_scope,omitempty"`
	Audiences    []string  `json:"signed_audiences"`
	Scopes       []string  `json:"signed_scopes"`
	Subject      string    `json:"subject"`
	Nonce        string    `json:"nonce"`
}

type excelProvider struct {
	issuer, clientID, clientSecret, redirectURI string
	audience, bpsScope, searchScope             string
	transport                                   *http.Transport
}

// The deployment must supply its own OpenAI-approved confidential registration
// for Excel/BPS, including PKCE, client_secret_basic and offline access. There
// is deliberately no public-client fallback and no configurable issuer or JWKS.
func newExcelProviderFromEnv() *excelProvider {
	get := func(key string) string { return os.Getenv("OPENAI_EXCEL_OAUTH_" + key) }
	p := &excelProvider{
		issuer: excelOAuthIssuer, clientID: get("CLIENT_ID"), clientSecret: get("CLIENT_SECRET"),
		redirectURI: get("REDIRECT_URI"), audience: get("AUDIENCE"), bpsScope: get("BPS_SCOPE"), searchScope: get("SEARCH_SCOPE"),
		transport: &http.Transport{TLSHandshakeTimeout: 10 * time.Second},
	}
	if !excelOpaque(p.clientID) || !excelOpaque(p.clientSecret) || p.clientID == openai.ClientID || p.clientID == "app_fnr0pYvVwwFDocDumLG3H2Bp" {
		return nil
	}
	redirect, err := url.Parse(p.redirectURI)
	if err != nil || redirect.Scheme != "https" || redirect.Hostname() == "" || redirect.User != nil || strings.Contains(p.redirectURI, "#") {
		return nil
	}
	if p.audience != "https://bps.openai.com" {
		return nil
	}
	if !excelResourceScope(p.bpsScope) || p.searchScope != "" && (!excelResourceScope(p.searchScope) || p.searchScope == p.bpsScope) {
		return nil
	}
	return p
}

func excelOpaque(s string) bool {
	if s == "" {
		return false
	}
	for i := range len(s) {
		if s[i] < 0x21 || s[i] > 0x7e {
			return false
		}
	}
	return true
}

func excelResourceScope(s string) bool {
	switch s {
	case "openid", "offline_access", "profile", "email", "address", "phone", "organization.read":
		return false
	}
	return excelOpaque(s) && !strings.ContainsAny(s, `"\`)
}

func (p *excelProvider) authorize(state, verifier, nonce string) string {
	if p == nil || !excelOpaque(state) || !excelOpaque(nonce) || !excelPKCEVerifier.MatchString(verifier) {
		return ""
	}
	scope := "openid offline_access " + p.bpsScope
	if p.searchScope != "" {
		scope += " " + p.searchScope
	}
	q := url.Values{
		"response_type": {"code"}, "client_id": {p.clientID}, "redirect_uri": {p.redirectURI}, "scope": {scope},
		"state": {state}, "nonce": {nonce}, "prompt": {"consent"}, "audience": {p.audience},
		"code_challenge_method": {"S256"}, "code_challenge": {openai.GenerateCodeChallenge(verifier)},
	}
	return p.issuer + "/oauth/authorize?" + q.Encode()
}

// Expired access tokens still bind their refresh credentials to this deployment.
// Callers must also match AccountID and UserID to the selected OpenAI account.
func (p *excelProvider) accepts(t excelTokens) bool {
	return p != nil && t.Issuer == p.issuer && t.ClientID == p.clientID && t.Audience == p.audience && t.BPSScope == p.bpsScope &&
		slices.Contains(t.Audiences, p.audience) && slices.Contains(t.Scopes, p.bpsScope) &&
		t.AccessToken != "" && t.RefreshToken != "" && !t.ExpiresAt.IsZero() &&
		t.AccountID != "" && t.UserID != "" && t.Subject != "" && t.Nonce != ""
}

func (p *excelProvider) authorizesSearch(t excelTokens) bool {
	return p.accepts(t) && t.ExpiresAt.After(time.Now()) && p.searchScope != "" && t.SearchScope == p.searchScope &&
		slices.Contains(t.Scopes, p.searchScope) && slices.Contains(t.Audiences, excelSearchAudience)
}

func (p *excelProvider) exchange(ctx context.Context, code, verifier, nonce string) (excelTokens, error) {
	if p == nil || !excelOpaque(code) || !excelPKCEVerifier.MatchString(verifier) || !excelOpaque(nonce) {
		return excelTokens{}, errExcelGrant
	}
	return p.grant(ctx, url.Values{
		"grant_type": {"authorization_code"}, "code": {code}, "code_verifier": {verifier}, "redirect_uri": {p.redirectURI},
	}, nonce, nil)
}

func (p *excelProvider) refresh(ctx context.Context, previous excelTokens) (excelTokens, error) {
	if !p.accepts(previous) {
		return excelTokens{}, errExcelGrant
	}
	return p.grant(ctx, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {previous.RefreshToken}}, previous.Nonce, &previous)
}

type excelProviderRoute struct {
	accountID int64
	proxy     string
}
type excelProviderRouteKey struct{}

func excelProviderProxyContext(ctx context.Context, id int64, fallbackProxy string) context.Context {
	return context.WithValue(ctx, excelProviderRouteKey{}, excelProviderRoute{id, fallbackProxy})
}

func (p *excelProvider) httpClient(ctx context.Context) (*http.Client, error) {
	route, _ := ctx.Value(excelProviderRouteKey{}).(excelProviderRoute)
	if exit, ok := BPSPinnedExit(ctx, route.accountID); ok {
		route.proxy = exit.ProxyURL
	}
	_, proxy, err := proxyurl.Parse(route.proxy)
	if err != nil || (route.proxy != "" && proxy == nil) {
		return nil, errExcelUnavailable
	}
	transport := p.transport.Clone()
	transport.Proxy = nil // Only the selected exit or explicit direct transport is allowed.
	if proxyutil.ConfigureTransportProxy(transport, proxy) != nil {
		return nil, errExcelUnavailable
	}
	return &http.Client{Transport: transport, Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}, nil
}

type excelTokenResponse struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	IDToken      string `json:"id_token"`
	Type         string `json:"token_type"`
	Scope        string `json:"scope"`
	ExpiresIn    int64  `json:"expires_in"`
}

func (p *excelProvider) grant(ctx context.Context, form url.Values, nonce string, previous *excelTokens) (excelTokens, error) {
	client, err := p.httpClient(ctx)
	if err != nil {
		return excelTokens{}, err
	}
	defer client.CloseIdleConnections()
	// Fetch trusted keys before spending a single-use code or rotating refresh token.
	keys, err := p.fetchKeys(ctx, client)
	if err != nil {
		return excelTokens{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.issuer+"/oauth/token", strings.NewReader(form.Encode()))
	if err != nil {
		return excelTokens{}, errExcelUnavailable
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	req.SetBasicAuth(url.QueryEscape(p.clientID), url.QueryEscape(p.clientSecret))
	started := time.Now()
	body, status, err := excelRequest(client, req)
	if err != nil {
		return excelTokens{}, err
	}
	if status != http.StatusOK {
		var rejection struct {
			Code string `json:"error"`
		}
		if status == http.StatusBadRequest && json.Unmarshal(body, &rejection) == nil && rejection.Code == "invalid_grant" {
			return excelTokens{}, ErrExcelRejected
		}
		return excelTokens{}, errExcelUnavailable
	}
	var reply excelTokenResponse
	if json.Unmarshal(body, &reply) != nil || !strings.EqualFold(reply.Type, "Bearer") || !excelOpaque(reply.AccessToken) || reply.ExpiresIn < 0 {
		return excelTokens{}, errExcelGrant
	}
	return p.verifyGrant(reply, keys, nonce, previous, started)
}

func excelRequest(client *http.Client, req *http.Request) ([]byte, int, error) {
	resp, err := client.Do(req)
	if err != nil {
		if req.Context().Err() != nil {
			return nil, 0, req.Context().Err()
		}
		return nil, 0, errExcelUnavailable
	}
	defer func() { _ = resp.Body.Close() }()
	const limit = 256 << 10
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil || len(body) > limit {
		return nil, 0, errExcelUnavailable
	}
	return body, resp.StatusCode, nil
}
