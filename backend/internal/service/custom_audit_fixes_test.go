//go:build unit

package service

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/klauspost/compress/zstd"
	"github.com/stretchr/testify/require"
)

func TestDoOpenAIUpstreamChecksQualityGuardBeforeZstdCompression(t *testing.T) {
	groupID := int64(23)
	account := &Account{
		ID:          41,
		Platform:    PlatformOpenAI,
		Type:        AccountTypeOAuth,
		Status:      StatusActive,
		Schedulable: true,
		Concurrency: 1,
		Credentials: map[string]any{
			"access_token":       "fixture",
			"chatgpt_account_id": "test-account",
		},
		Extra: map[string]any{
			"codex_request_compression": true,
		},
	}
	repo := &qualityHTTPAccounts{
		account:   account,
		heldModel: "gpt-5.3-codex",
		owner:     70,
	}
	var gotEncoding string
	var decompressedBody []byte
	wire := qualityProbeWire(func(req *http.Request, _ string, id int64, _ int) (*http.Response, error) {
		require.Equal(t, account.ID, id)
		gotEncoding = req.Header.Get("Content-Encoding")
		dec, err := zstd.NewReader(req.Body)
		require.NoError(t, err)
		defer dec.Close()
		decompressedBody, err = io.ReadAll(dec)
		require.NoError(t, err)
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": []string{"application/json"}},
			Body:       io.NopCloser(strings.NewReader(`{"id":"resp_ok","status":"completed","output":[]}`)),
		}, nil
	})
	svc := qualityHTTPGateway(repo, wire)

	body := []byte(`{"model":"gpt-5.4","stream":false,"instructions":"test","input":"hello"}`)
	ctx := withQualityRouteGroup(context.Background(), &groupID)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, chatgptCodexURL, bytes.NewReader(body))
	require.NoError(t, err)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer fixture")

	resp, err := svc.doOpenAIUpstream(req, "", account)
	require.NoError(t, err)
	require.NotNil(t, resp)
	_ = resp.Body.Close()
	require.Equal(t, "zstd", gotEncoding)
	require.JSONEq(t, string(body), string(decompressedBody))
}

func TestClassifyAccountHealthCheckErrorDistinguishesPaymentAuthAndQuota(t *testing.T) {
	status, category, code, _ := ClassifyAccountHealthCheckError("failed", "HTTP 402: Your credit balance is too low to access the Anthropic API")
	require.Equal(t, AccountHealthStatusUnavailable, status)
	require.Equal(t, AccountHealthCategoryPaymentRequired, category)
	require.Equal(t, http.StatusPaymentRequired, code)

	status, category, code, _ = ClassifyAccountHealthCheckError("failed", "HTTP 401: invalid credit token provided")
	require.Equal(t, AccountHealthStatusUnavailable, status)
	require.Equal(t, AccountHealthCategoryAuthInvalid, category)
	require.Equal(t, http.StatusUnauthorized, code)

	status, category, code, _ = ClassifyAccountHealthCheckError("failed", "HTTP 429: insufficient_quota: You exceeded your current quota")
	require.Equal(t, AccountHealthStatusRateLimited, status)
	require.Equal(t, AccountHealthCategoryQuotaExhausted, category)
	require.Equal(t, http.StatusTooManyRequests, code)
}

func TestOAuth429ReviewModelIncludesGPT63Astra(t *testing.T) {
	require.True(t, OAuth429ReviewModel("gpt-6.3-astra"))
	require.True(t, OAuth429ReviewModel("gpt-6.3-astra-2026-10-01"))
	require.False(t, OAuth429ReviewModel("gpt-4o-mini"))
}

func TestAPIKeyAutoRouterSupportsCompositeAccountPoolGroups(t *testing.T) {
	primaryID := int64(101)
	secondaryID := int64(102)
	primary := &Group{ID: primaryID, Platform: PlatformComposite, Status: StatusActive, Hydrated: true}
	secondary := &Group{ID: secondaryID, Platform: PlatformComposite, Status: StatusActive, Hydrated: true}
	groupRepo := &apiKeyAutoRouteGroupRepoStub{groups: map[int64]*Group{
		primaryID:   primary,
		secondaryID: secondary,
	}}
	accountRepo := &apiKeyAutoRouteAccountRepoStub{accounts: map[int64][]Account{
		primaryID: {},
		secondaryID: {
			{ID: 1, Platform: PlatformOpenAI, Status: StatusActive, Schedulable: true, Concurrency: 4, Credentials: map[string]any{"model_mapping": map[string]any{"shared-alias": "gpt-5.4"}}},
			{ID: 2, Platform: PlatformAnthropic, Status: StatusActive, Schedulable: true, Concurrency: 4, Credentials: map[string]any{"model_mapping": map[string]any{"shared-alias": "claude-sonnet-4-5"}}},
		},
	}}
	resolver := NewCompositeRouteResolver(nil)
	resolver.SetModelOwnershipResolver(func(_ context.Context, _ int64, _ string) (CompositeModelOwnership, error) {
		return CompositeModelOwnership{
			Ambiguous:          true,
			CandidatePlatforms: []string{PlatformOpenAI, PlatformAnthropic},
		}, nil
	})
	router := NewAPIKeyAutoRouter(
		groupRepo,
		accountRepo,
		NewGroupCapacityService(accountRepo, groupRepo, nil, nil, nil),
		autoRouteTestUser(),
		nil,
		nil,
		resolver,
	)
	apiKey := &APIKey{
		ID:                9,
		UserID:            7,
		GroupID:           &primaryID,
		Group:             primary,
		RoutingMode:       APIKeyRoutingModeAuto,
		AutoRouteGroupIDs: []int64{secondaryID},
	}

	group, decision, err := router.Resolve(
		context.Background(),
		apiKey,
		"shared-alias",
		WithAPIKeyAutoRouteCompositeEndpoint(CompositeRouteEndpointChatCompletions),
	)
	require.NoError(t, err)
	require.NotNil(t, group)
	require.Equal(t, secondaryID, group.ID)
	require.True(t, decision.Routed)
	require.Equal(t, CompositeRouteSourceAccountPool, decision.CompositeRoute.Source)
	require.ElementsMatch(t, []string{PlatformOpenAI, PlatformAnthropic}, decision.CompositeRoute.CandidatePlatforms)
}
