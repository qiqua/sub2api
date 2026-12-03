package service

import (
	"context"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

type excelJWK struct {
	Kty, Kid, Use, Alg, N, E string
	KeyOps                   []string `json:"key_ops"`
}

type excelKeySet struct {
	Keys []excelJWK `json:"keys"`
}

func (p *excelProvider) fetchKeys(ctx context.Context, client *http.Client) (*excelKeySet, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.issuer+"/.well-known/jwks.json", nil)
	if err != nil {
		return nil, errExcelUnavailable
	}
	req.Header.Set("Accept", "application/json")
	body, status, err := excelRequest(client, req)
	if err != nil {
		return nil, err
	}
	var set excelKeySet
	if status != http.StatusOK || json.Unmarshal(body, &set) != nil || len(set.Keys) == 0 {
		return nil, errExcelUnavailable
	}
	return &set, nil
}

func (s *excelKeySet) signingKey(token *jwt.Token) (any, error) {
	kid, _ := token.Header["kid"].(string)
	if kid == "" || token.Method != jwt.SigningMethodRS256 || token.Header["crit"] != nil {
		return nil, errExcelGrant
	}
	var match *rsa.PublicKey
	for _, k := range s.Keys {
		if k.Kid != kid || k.Kty != "RSA" || (k.Alg != "" && k.Alg != "RS256") || (k.Use != "" && k.Use != "sig") || (k.KeyOps != nil && !slices.Contains(k.KeyOps, "verify")) {
			continue
		}
		n, nErr := base64.RawURLEncoding.DecodeString(k.N)
		e, eErr := base64.RawURLEncoding.DecodeString(k.E)
		if match != nil || nErr != nil || eErr != nil || len(n) > 1024 || len(e) == 0 || len(e) > 4 {
			return nil, errExcelGrant
		}
		modulus := new(big.Int).SetBytes(n)
		exponent := new(big.Int).SetBytes(e).Int64()
		if modulus.BitLen() < 2048 || modulus.Bit(0) == 0 || exponent < 3 || exponent > 2147483647 || exponent%2 == 0 {
			return nil, errExcelGrant
		}
		match = &rsa.PublicKey{N: modulus, E: int(exponent)}
	}
	if match == nil {
		return nil, errExcelGrant
	}
	return match, nil
}

type excelIdentity struct {
	AccountID string `json:"chatgpt_account_id"`
	UserID    string `json:"chatgpt_user_id"`
}

type excelClaims struct {
	jwt.RegisteredClaims
	Identity excelIdentity    `json:"https://api.openai.com/auth"`
	ClientID string           `json:"client_id"`
	Party    string           `json:"azp"`
	Nonce    string           `json:"nonce"`
	AtHash   string           `json:"at_hash"`
	Scope    string           `json:"scope"`
	SCP      jwt.ClaimStrings `json:"scp"`
}

func (p *excelProvider) verifyJWT(raw, audience string, keys *excelKeySet) (*excelClaims, error) {
	c := new(excelClaims)
	_, err := jwt.ParseWithClaims(raw, c, keys.signingKey,
		jwt.WithValidMethods([]string{"RS256"}), jwt.WithIssuer(p.issuer), jwt.WithAudience(audience),
		jwt.WithExpirationRequired(), jwt.WithIssuedAt(), jwt.WithStrictDecoding())
	if err != nil || !excelOpaque(c.Subject) || !excelOpaque(c.Identity.AccountID) || !excelOpaque(c.Identity.UserID) {
		return nil, errExcelGrant
	}
	if (c.ClientID != "" && c.ClientID != p.clientID) || (c.Party != "" && c.Party != p.clientID) {
		return nil, errExcelGrant
	}
	return c, nil
}

func (p *excelProvider) verifyGrant(reply excelTokenResponse, keys *excelKeySet, nonce string, previous *excelTokens, started time.Time) (excelTokens, error) {
	at, err := p.verifyJWT(reply.AccessToken, p.audience, keys)
	if err != nil || (at.ClientID == "" && at.Party == "") {
		return excelTokens{}, errExcelGrant
	}
	// A scope reported by the endpoint can narrow the signed grant, never extend it.
	scopes := strings.Fields(at.Scope)
	if at.SCP != nil {
		if at.Scope == "" {
			scopes = at.SCP
		} else {
			scopes = excelIntersectScopes(scopes, at.SCP)
		}
	}
	if reply.Scope != "" {
		scopes = excelIntersectScopes(scopes, strings.Fields(reply.Scope))
	}
	if !slices.Contains(scopes, p.bpsScope) {
		return excelTokens{}, errExcelGrant
	}
	if previous != nil && (at.Identity.AccountID != previous.AccountID || at.Identity.UserID != previous.UserID || at.Subject != previous.Subject) {
		return excelTokens{}, errExcelGrant
	}
	if previous == nil || reply.IDToken != "" {
		id, err := p.verifyJWT(reply.IDToken, p.clientID, keys)
		if err != nil || id.IssuedAt == nil || id.Identity != at.Identity || id.Subject != at.Subject || len(id.Audience) != 1 {
			return excelTokens{}, errExcelGrant
		}
		// On refresh the issuer may omit nonce. When present it must be the original.
		if (previous == nil || id.Nonce != "") && subtle.ConstantTimeCompare([]byte(id.Nonce), []byte(nonce)) != 1 {
			return excelTokens{}, errExcelGrant
		}
		if id.AtHash != "" {
			sum := sha256.Sum256([]byte(reply.AccessToken))
			if id.AtHash != base64.RawURLEncoding.EncodeToString(sum[:16]) {
				return excelTokens{}, errExcelGrant
			}
		}
	}
	if previous != nil && reply.RefreshToken == "" {
		// RFC 6749 section 6 only replaces the prior refresh token when a new one is issued.
		reply.RefreshToken = previous.RefreshToken
	}
	if !excelOpaque(reply.RefreshToken) {
		return excelTokens{}, errExcelGrant
	}
	expires := at.ExpiresAt.Time
	if reply.ExpiresIn > 0 && reply.ExpiresIn <= expires.Unix()-started.Unix() {
		expires = time.Unix(started.Unix()+reply.ExpiresIn, 0)
	}
	if !expires.After(time.Now()) {
		return excelTokens{}, errExcelGrant
	}
	return excelTokens{
		AccessToken: reply.AccessToken, RefreshToken: reply.RefreshToken, ExpiresAt: expires,
		AccountID: at.Identity.AccountID, UserID: at.Identity.UserID, Subject: at.Subject, Nonce: nonce,
		Issuer: p.issuer, ClientID: p.clientID, Audience: p.audience, BPSScope: p.bpsScope, SearchScope: p.searchScope,
		Audiences: at.Audience, Scopes: scopes,
	}, nil
}

func excelIntersectScopes(scopes, allowed []string) []string {
	return slices.DeleteFunc(scopes, func(s string) bool { return !slices.Contains(allowed, s) })
}
