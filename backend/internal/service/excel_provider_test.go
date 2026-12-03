package service

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

const (
	excelFixtureVerifier = "dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk"
	excelFixtureNonce    = "fixture-request-nonce"
)

func excelFixtureConfig(t *testing.T) *excelProvider {
	t.Helper()
	for k, v := range map[string]string{
		"CLIENT_ID": "fixture-deployment", "CLIENT_SECRET": "fixture-secret",
		"REDIRECT_URI": "https://admin.example/excel/callback", "AUDIENCE": "https://bps.openai.com",
		"BPS_SCOPE": "fixture.bps", "SEARCH_SCOPE": "fixture.search",
	} {
		t.Setenv("OPENAI_EXCEL_OAUTH_"+k, v)
	}
	p := newExcelProviderFromEnv()
	if p == nil {
		t.Fatal("fixture registration rejected")
	}
	return p
}

func TestExcelProviderAuthorization(t *testing.T) {
	p := excelFixtureConfig(t)
	u, err := url.Parse(p.authorize("fixture-state", excelFixtureVerifier, excelFixtureNonce))
	if err != nil || u.Scheme != "https" || u.Host != "auth.openai.com" || u.Path != "/oauth/authorize" {
		t.Fatal("incorrect authorization endpoint")
	}
	q := u.Query()
	for k, v := range map[string]string{
		"state": "fixture-state", "nonce": excelFixtureNonce, "response_type": "code", "prompt": "consent",
		"redirect_uri": p.redirectURI, "client_id": p.clientID, "audience": p.audience,
		"code_challenge_method": "S256", "code_challenge": "E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM",
	} {
		if q.Get(k) != v {
			t.Errorf("incorrect %s", k)
		}
	}
	for _, scope := range []string{"openid", "offline_access", "fixture.bps", "fixture.search"} {
		if !slices.Contains(strings.Fields(q.Get("scope")), scope) {
			t.Errorf("scope %s not requested", scope)
		}
	}
	if strings.Contains(u.String(), p.clientSecret) || strings.Contains(u.String(), excelFixtureVerifier) {
		t.Fatal("secret in authorization URL")
	}
	for _, tc := range []struct{ key, value string }{
		{"CLIENT_ID", ""}, {"CLIENT_SECRET", ""}, {"CLIENT_ID", "app_EMoamEEZ73f0CkXaXp7hrann"},
		{"CLIENT_ID", "app_fnr0pYvVwwFDocDumLG3H2Bp"}, {"REDIRECT_URI", "http://admin.example/callback"},
		{"AUDIENCE", "https://bps.openai.com.evil.example"}, {"BPS_SCOPE", "profile"},
		{"SEARCH_SCOPE", "fixture.bps"}, {"BPS_SCOPE", "two scopes"},
	} {
		t.Run(tc.key+"/"+tc.value, func(t *testing.T) {
			t.Setenv("OPENAI_EXCEL_OAUTH_"+tc.key, tc.value)
			if newExcelProviderFromEnv() != nil {
				t.Fatal("invalid deployment configuration enabled provider")
			}
		})
	}
}

type excelIssuerFixture struct {
	provider *excelProvider
	grants   atomic.Int32
	// Install the mutation before sending any requests to this server.
	change    func(grant int, access, id jwt.MapClaims, response map[string]any)
	status    int
	errorCode string
}

func excelFixtureTransport(t *testing.T, server *httptest.Server) *http.Transport {
	t.Helper()
	transport, ok := server.Client().Transport.(*http.Transport)
	if !ok {
		t.Fatalf("unexpected fixture transport: %T", server.Client().Transport)
	}
	return transport
}

func newExcelIssuerFixture(t *testing.T, configure ...func(*excelIssuerFixture)) *excelIssuerFixture {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	f := &excelIssuerFixture{provider: excelFixtureConfig(t)}
	for _, setup := range configure {
		setup(f)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /.well-known/jwks.json", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			t.Error("credentials on JWKS request")
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"keys": []any{map[string]string{
			"kid": "fixture-key", "use": "sig", "alg": "RS256", "kty": "RSA",
			"n": base64.RawURLEncoding.EncodeToString(key.N.Bytes()), "e": "AQAB",
		}}})
	})
	mux.HandleFunc("POST /oauth/token", func(w http.ResponseWriter, r *http.Request) {
		i := int(f.grants.Add(1))
		p := f.provider
		id, secret, ok := r.BasicAuth()
		if !ok || id != p.clientID || secret != p.clientSecret || r.URL.RawQuery != "" || r.ParseForm() != nil {
			t.Error("client authentication or form incorrect")
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if i == 1 {
			if r.PostForm.Get("grant_type") != "authorization_code" || r.PostForm.Get("code") != "fixture-code" || r.PostForm.Get("code_verifier") != excelFixtureVerifier || r.PostForm.Get("redirect_uri") != p.redirectURI {
				t.Error("incorrect code exchange")
			}
		} else if r.PostForm.Get("grant_type") != "refresh_token" || r.PostForm.Get("refresh_token") != fmt.Sprintf("rt-%d", i-1) || r.PostForm.Has("code") {
			t.Error("refresh did not use current rotating credential")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if f.status != 0 {
			w.WriteHeader(f.status)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": f.errorCode, "error_description": "sensitive-upstream-diagnostic"})
			return
		}
		now := time.Now()
		claims := func() jwt.MapClaims {
			return jwt.MapClaims{"iss": p.issuer, "sub": "subject", "iat": now.Unix(), "exp": now.Add(time.Hour).Unix(),
				"https://api.openai.com/auth": map[string]any{"chatgpt_account_id": "workspace", "chatgpt_user_id": "member"}}
		}
		access, identity := claims(), claims()
		access["aud"] = []string{p.audience, excelSearchAudience}
		access["client_id"], access["scp"], access["jti"] = p.clientID, []string{p.bpsScope, p.searchScope}, fmt.Sprint(i)
		identity["aud"], identity["nonce"] = p.clientID, excelFixtureNonce
		response := map[string]any{"refresh_token": fmt.Sprintf("rt-%d", i), "token_type": "Bearer", "expires_in": 1200}
		if f.change != nil {
			f.change(i, access, identity, response)
		}
		sign := func(c jwt.MapClaims) string {
			token := jwt.NewWithClaims(jwt.SigningMethodRS256, c)
			token.Header["kid"] = "fixture-key"
			signed, err := token.SignedString(key)
			if err != nil {
				t.Error("could not sign fixture")
			}
			return signed
		}
		if _, present := response["access_token"]; !present {
			response["access_token"] = sign(access)
		}
		if i != 2 { // An OIDC refresh may omit the ID token.
			if _, present := identity["at_hash"]; !present {
				token, ok := response["access_token"].(string)
				if !ok {
					t.Error("fixture access token must be a string")
					return
				}
				sum := sha256.Sum256([]byte(token))
				identity["at_hash"] = base64.RawURLEncoding.EncodeToString(sum[:16])
			}
			response["id_token"] = sign(identity)
		}
		_ = json.NewEncoder(w).Encode(response)
	})
	server := httptest.NewTLSServer(mux)
	t.Cleanup(server.Close)
	f.provider.issuer = server.URL
	f.provider.transport = excelFixtureTransport(t, server)
	return f
}

func TestExcelProviderExchangeAndTwoRotatingRefreshes(t *testing.T) {
	f := newExcelIssuerFixture(t)
	p := f.provider
	grant, err := p.exchange(t.Context(), "fixture-code", excelFixtureVerifier, excelFixtureNonce)
	if err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 3; i++ {
		if grant.RefreshToken != fmt.Sprintf("rt-%d", i) || grant.AccountID != "workspace" || grant.UserID != "member" || !p.accepts(grant) || !p.authorizesSearch(grant) {
			t.Fatalf("incorrect verified grant at exchange %d", i)
		}
		if ttl := time.Until(grant.ExpiresAt); ttl < 19*time.Minute || ttl > 20*time.Minute {
			t.Fatal("did not honor token endpoint lifetime")
		}
		if i < 3 {
			prev := grant
			grant, err = p.refresh(t.Context(), prev)
			if err != nil || grant.AccessToken == prev.AccessToken {
				t.Fatalf("refresh %d failed: %v", i, err)
			}
		}
	}
	if f.grants.Load() != 3 {
		t.Fatal("expected three token requests")
	}
	for _, mutate := range []func(*excelProvider){
		func(p *excelProvider) { p.issuer += "/changed" }, func(p *excelProvider) { p.clientID += "-changed" },
		func(p *excelProvider) { p.audience += "/changed" }, func(p *excelProvider) { p.bpsScope += ".changed" },
	} {
		changed := *p
		mutate(&changed)
		if changed.accepts(grant) || changed.authorizesSearch(grant) {
			t.Fatal("accepted stale deployment binding")
		}
	}
}

func TestExcelProviderErrorClassification(t *testing.T) {
	for _, tc := range []struct {
		status    int
		code      string
		permanent bool
	}{
		{400, "invalid_grant", true}, {400, "invalid_client", false}, {401, "invalid_client", false},
		{429, "invalid_grant", false}, {503, "invalid_grant", false}, {400, "temporarily_unavailable", false},
	} {
		t.Run(fmt.Sprintf("%d/%s", tc.status, tc.code), func(t *testing.T) {
			f := newExcelIssuerFixture(t, func(f *excelIssuerFixture) { f.status, f.errorCode = tc.status, tc.code })
			_, err := f.provider.exchange(t.Context(), "fixture-code", excelFixtureVerifier, excelFixtureNonce)
			if err == nil || errors.Is(err, ErrExcelRejected) != tc.permanent || strings.Contains(err.Error(), "sensitive-upstream-diagnostic") {
				t.Fatal("unsanitized or incorrectly classified error")
			}
		})
	}
}

func changeExcelFixtureIdentity(t *testing.T, claims jwt.MapClaims, field string) {
	t.Helper()
	auth, ok := claims["https://api.openai.com/auth"].(map[string]any)
	if !ok || auth == nil {
		t.Error("fixture auth claim must be an object")
		return
	}
	auth[field] = "different"
}

func TestExcelProviderRejectsInvalidTokens(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(at, id jwt.MapClaims, reply map[string]any)
	}{
		{"workspace", func(at, id jwt.MapClaims, _ map[string]any) { changeExcelFixtureIdentity(t, id, "chatgpt_account_id") }},
		{"user", func(at, id jwt.MapClaims, _ map[string]any) { changeExcelFixtureIdentity(t, at, "chatgpt_user_id") }},
		{"nonce", func(at, id jwt.MapClaims, _ map[string]any) { delete(id, "nonce") }},
		{"subject", func(at, id jwt.MapClaims, _ map[string]any) { id["sub"] = "different" }},
		{"issuer", func(at, id jwt.MapClaims, _ map[string]any) { id["iss"] = "https://other.example" }},
		{"ID audience", func(at, id jwt.MapClaims, _ map[string]any) { id["aud"] = "different" }},
		{"access audience", func(at, id jwt.MapClaims, _ map[string]any) { at["aud"] = excelSearchAudience }},
		{"client", func(at, id jwt.MapClaims, _ map[string]any) { at["azp"] = "different" }},
		{"expired", func(at, id jwt.MapClaims, _ map[string]any) { at["exp"] = time.Now().Add(-time.Minute).Unix() }},
		{"scope", func(at, id jwt.MapClaims, reply map[string]any) { delete(at, "scp"); reply["scope"] = "fixture.bps" }},
		{"narrow response scope", func(at, id jwt.MapClaims, reply map[string]any) { reply["scope"] = "openid" }},
		{"at_hash", func(at, id jwt.MapClaims, _ map[string]any) { id["at_hash"] = "different" }},
		{"unsigned", func(at, id jwt.MapClaims, reply map[string]any) {
			unsigned := jwt.NewWithClaims(jwt.SigningMethodNone, at)
			reply["access_token"], _ = unsigned.SignedString(jwt.UnsafeAllowNoneSignatureType)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newExcelIssuerFixture(t, func(f *excelIssuerFixture) {
				f.change = func(_ int, at, id jwt.MapClaims, reply map[string]any) { tc.change(at, id, reply) }
			})
			got, err := f.provider.exchange(t.Context(), "fixture-code", excelFixtureVerifier, excelFixtureNonce)
			if err == nil || got.AccessToken != "" || got.RefreshToken != "" {
				t.Fatal("invalid token accepted")
			}
		})
	}
}

func TestExcelProviderRefreshRejectsIdentityDriftWithoutIDToken(t *testing.T) {
	for _, field := range []string{"chatgpt_account_id", "chatgpt_user_id"} {
		t.Run(field, func(t *testing.T) {
			f := newExcelIssuerFixture(t, func(f *excelIssuerFixture) {
				f.change = func(i int, at, id jwt.MapClaims, _ map[string]any) {
					if i == 2 {
						changeExcelFixtureIdentity(t, at, field)
					}
				}
			})
			p := f.provider
			previous, err := p.exchange(t.Context(), "fixture-code", excelFixtureVerifier, excelFixtureNonce)
			if err != nil {
				t.Fatal(err)
			}
			got, err := p.refresh(t.Context(), previous)
			if err == nil || got.RefreshToken != "" || got.AccessToken != "" {
				t.Fatal("refresh accepted identity drift")
			}
		})
	}
}

func TestExcelProviderSearchRequiresSeparateSignedPermission(t *testing.T) {
	f := newExcelIssuerFixture(t, func(f *excelIssuerFixture) {
		f.change = func(i int, at, id jwt.MapClaims, reply map[string]any) {
			switch i {
			case 1:
				at["aud"] = []string{f.provider.audience, "https://chatgpt.com"}
			case 2:
				at["scp"] = []string{f.provider.bpsScope}
				reply["scope"] = f.provider.bpsScope + " " + f.provider.searchScope
			}
		}
	})
	p := f.provider
	grant, err := p.exchange(t.Context(), "fixture-code", excelFixtureVerifier, excelFixtureNonce)
	if err != nil || !p.accepts(grant) || p.authorizesSearch(grant) {
		t.Fatal("incorrect search audience handling")
	}
	grant, err = p.refresh(t.Context(), grant)
	if err != nil || !p.accepts(grant) || p.authorizesSearch(grant) {
		t.Fatal("unsigned scope enabled search")
	}
}

func TestExcelProviderKeepsTokenRequestOnSelectedExit(t *testing.T) {
	p := excelFixtureConfig(t)
	var redirected atomic.Int32
	trap := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { redirected.Add(1) }))
	defer trap.Close()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /.well-known/jwks.json", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"keys":[{"kid":"fixture"}]}`))
	})
	var posts atomic.Int32
	mux.HandleFunc("POST /oauth/token", func(w http.ResponseWriter, r *http.Request) {
		posts.Add(1)
		http.Redirect(w, r, trap.URL, http.StatusTemporaryRedirect)
	})
	issuer := httptest.NewTLSServer(mux)
	defer issuer.Close()
	p.issuer = issuer.URL
	ctx := t.Context()
	tryExchange := func() error {
		_, err := p.exchange(ctx, "fixture-code", excelFixtureVerifier, excelFixtureNonce)
		return err
	}
	if tryExchange() == nil || posts.Load() != 0 {
		t.Fatal("untrusted TLS issuer accepted")
	}
	p.transport = excelFixtureTransport(t, issuer)
	ctx = excelProviderProxyContext(t.Context(), 42, "invalid://broken-sensitive-proxy")
	if err := tryExchange(); err == nil || strings.Contains(err.Error(), "sensitive") || posts.Load() != 0 {
		t.Fatal("invalid fallback proxy bypassed or disclosed")
	}
	exit := &BPSExit{pool: &BPSExitPool{}, ctx: t.Context(), accountID: 42}
	ctx = exit.Context(ctx)
	if err := tryExchange(); err == nil || posts.Load() != 1 || redirected.Load() != 0 {
		t.Fatal("did not honor pinned direct exit or followed token redirect")
	}
}
