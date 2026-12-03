//go:build unit

package handler

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/repository"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/Wei-Shaw/sub2api/internal/service/basispoints"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

type excelBillingGrantStore struct {
	service.ExcelStore
	row service.ExcelGrantRow
}

func (s excelBillingGrantStore) Load(_ context.Context, id int64) (*service.ExcelGrantRow, error) {
	if id != 1 {
		return nil, nil
	}
	return &s.row, nil
}

type excelBillingPoolStore struct{ service.BPSPoolRepository }

func (excelBillingPoolStore) Get(context.Context, int64) (*service.BPSPoolConfig, error) {
	return nil, nil
}

type excelBillingAccounts struct {
	openAIImagesFailoverAccountRepo
}

func (excelBillingAccounts) AccountQualityHeld(context.Context, int64, int64, string) (bool, error) {
	return false, nil
}

func excelBillingAuth(t *testing.T, cfg *config.Config, accounts service.AccountRepository) *service.ExcelAuthorizationService {
	t.Helper()
	const audience = "https://bps.openai.com"
	const scope = "fixture.responses"
	for key, value := range map[string]string{"CLIENT_ID": "billing-fixture", "CLIENT_SECRET": "fixture-only", "REDIRECT_URI": "https://fixture.invalid/callback", "AUDIENCE": audience, "BPS_SCOPE": scope, "SEARCH_SCOPE": ""} {
		t.Setenv("OPENAI_EXCEL_OAUTH_"+key, value)
	}
	var key [32]byte
	_, err := rand.Read(key[:])
	require.NoError(t, err)
	cfg.Totp.EncryptionKey = hex.EncodeToString(key[:])
	cipher, err := repository.NewAESEncryptor(cfg)
	require.NoError(t, err)
	expires := time.Now().Add(time.Hour)
	envelope, err := json.Marshal(map[string]any{"Purpose": "excel-grant-v1", "LocalID": 1, "Value": map[string]any{
		"access_token": "fixture-grant", "refresh_token": "fixture-refresh", "issuer": "https://auth.openai.com", "client_id": "billing-fixture", "expires_at": expires,
		"audience": audience, "bps_scope": scope, "signed_audiences": []string{audience}, "signed_scopes": []string{scope},
		"chatgpt_account_id": "workspace-fixture", "chatgpt_user_id": "user-fixture", "subject": "subject-fixture", "nonce": "nonce-fixture",
	}})
	require.NoError(t, err)
	sealed, err := cipher.Encrypt(string(envelope))
	require.NoError(t, err)
	store := excelBillingGrantStore{row: service.ExcelGrantRow{Version: 1, State: "ready", AccountID: "workspace-fixture", UserID: "user-fixture", Fence: "billing-fixture", ExpiresAt: expires, Ciphertext: sealed}}
	settings := &contentModerationHandlerSettingRepo{values: map[string]string{"excel_bps_policy": `{"enabled":true}`}}
	return service.NewExcelAuthorizationService(store, accounts, settings, cipher)
}

type excelBillingUpstream struct {
	service.HTTPUpstream
	failCorrection bool
	accounts       []int64
}

func (u *excelBillingUpstream) Do(req *http.Request, proxy string, accountID int64, _ int) (*http.Response, error) {
	u.accounts = append(u.accounts, accountID)
	if req.URL.String() != basispoints.ResponsesURL || proxy != "" || accountID != 1 || req.Header.Get("Authorization") != "Bearer fixture-grant" || len(u.accounts) > 2 {
		return nil, fmt.Errorf("unexpected billing fixture dispatch (account %d, path %s)", accountID, req.URL.Path)
	}
	wire, err := io.ReadAll(req.Body)
	if err != nil || gjson.GetBytes(wire, "model").String() != "gpt-6-astra" || gjson.GetBytes(wire, "reasoning_effort").String() != "medium" {
		return nil, fmt.Errorf("fixture received a different model or effort")
	}
	status, body := http.StatusOK, ""
	if len(u.accounts) == 2 && u.failCorrection {
		status, body = http.StatusBadGateway, `{"error":{"code":"provider_unavailable"}}`
	} else {
		summary, id, input, output, cached := "Read cell", "first", 10, 3, 2
		if len(u.accounts) == 2 {
			summary, id, input, output, cached = "codex2api.custom/read_cell", "fixed", 20, 4, 5
		}
		args, _ := json.Marshal(map[string]any{"summary": summary, "code": "A1", "extended_summary": "{}", "destructive": false, "references": []string{}})
		item := map[string]any{"type": "function_call", "name": "run_officejs", "call_id": "call_" + id, "id": "fc_" + id, "arguments": string(args), "status": "completed"}
		event, err := json.Marshal(map[string]any{"type": "response.completed", "response": map[string]any{
			"id": "resp_" + id, "status": "completed", "model": "gpt-6-astra", "output": []any{item}, "usage": map[string]any{"input_tokens": input, "output_tokens": output, "input_tokens_details": map[string]int{"cached_tokens": cached}},
		}})
		if err != nil {
			return nil, err
		}
		body = "data: " + string(event) + "\n\n"
	}
	return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}, nil
}

func TestExcelBPSResponsesCorrectionBillsOneUsageRow(t *testing.T) {
	for _, tc := range []struct {
		name                          string
		fail                          bool
		status, input, output, cached int
	}{
		{"corrected", false, 200, 23, 7, 7},
		{"correction rejected", true, 502, 8, 3, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := &config.Config{RunMode: config.RunModeSimple}
			primary := service.Account{ID: 1, Platform: service.PlatformOpenAI, Type: service.AccountTypeOAuth, Status: service.StatusActive, Schedulable: true,
				Credentials: map[string]any{"access_token": "fixture-codex", "chatgpt_account_id": "workspace-fixture", "chatgpt_user_id": "user-fixture", "plan_type": "plus"},
				Extra:       map[string]any{"openai_excel_bps": true, "openai_excel_bps_all_models": true},
			}
			secondary := primary
			secondary.ID, secondary.Priority = 2, 1
			accounts := excelBillingAccounts{openAIImagesFailoverAccountRepo{accounts: []service.Account{primary, secondary}}}
			usage := &openAIWSUsageHandlerUsageLogRepoStub{created: make(chan *service.UsageLog, 3)}
			upstream := &excelBillingUpstream{failCorrection: tc.fail}
			billing := service.NewBillingCacheService(nil, nil, nil, nil, nil, nil, cfg, nil)
			t.Cleanup(billing.Stop)
			gateway := service.NewOpenAIGatewayService(accounts, usage, nil, nil, nil, nil, nil, cfg, nil, nil, service.NewBillingService(cfg, nil), nil, billing, upstream, &service.DeferredService{}, nil, nil, nil, nil, nil, nil, nil)
			gateway.SetExcelBPS(excelBillingAuth(t, cfg, accounts), service.NewBPSExitPool(excelBillingPoolStore{}, nil))
			h := NewOpenAIGatewayHandler(gateway, service.NewConcurrencyService(nil), billing, service.NewAPIKeyService(nil, nil, nil, nil, nil, nil, cfg), nil, nil, nil, nil, cfg)
			h.maxAccountSwitches = 10
			c, rec := newOpenAIResponsesFailoverTestContext(t, nil)
			key, _ := c.Get("api_key")
			group := key.(*service.APIKey).Group
			group.MaxReasoningEffort = "medium"
			group.RateMultiplier = 1
			body := `{"model":"gpt-6-astra","input":"Read cell A1","reasoning":{"effort":"high"},"tools":[{"type":"custom","name":"read_cell"}]}`
			c.Request.Body = io.NopCloser(strings.NewReader(body))
			c.Request.ContentLength = int64(len(body))
			h.Responses(c)
			require.Equal(t, []int64{1, 1}, upstream.accounts, "%s", rec.Body.String())
			require.Equal(t, tc.status, rec.Code, "%s", rec.Body.String())
			if !tc.fail {
				require.Equal(t, "read_cell", gjson.GetBytes(rec.Body.Bytes(), "output.0.name").String())
			}
			require.Len(t, usage.created, 1)
			row := <-usage.created
			require.Equal(t, int64(1), row.AccountID)
			require.Equal(t, int64(99), row.APIKeyID)
			require.Equal(t, int64(3131), *row.GroupID)
			require.Equal(t, "gpt-6-astra", row.Model)
			require.Equal(t, "gpt-6-astra", row.RequestedModel)
			require.Equal(t, "medium", *row.ReasoningEffort)
			require.Equal(t, "high", *row.RequestedReasoningEffort)
			require.Equal(t, tc.input, row.InputTokens)
			require.Equal(t, tc.output, row.OutputTokens)
			require.Equal(t, tc.cached, row.CacheReadTokens)
			require.Positive(t, row.TotalCost)
		})
	}
}
