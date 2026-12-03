//go:build unit

package service

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type recoveryStore struct {
	ExcelStore
	row              ExcelGrantRow
	claim            ExcelProbeClaim
	beginErr         error
	began, recovered bool
}

func (r *recoveryStore) ClaimProbe(context.Context, int64) (ExcelProbeClaim, error) {
	return r.claim, nil
}
func (r *recoveryStore) Load(context.Context, int64) (*ExcelGrantRow, error) { return &r.row, nil }
func (r *recoveryStore) BeginProbe(_ context.Context, claim ExcelProbeClaim) error {
	if claim != r.claim || r.began {
		return ErrExcelConflict
	}
	r.began = true
	return r.beginErr
}
func (r *recoveryStore) Recover(_ context.Context, id, version int64) error {
	if !r.began || id != r.claim.AccountID || version != r.claim.Version {
		return ErrExcelConflict
	}
	r.recovered = true
	return nil
}

type recoveryAccount struct {
	AccountRepository
	account *Account
}

func (r recoveryAccount) GetByID(context.Context, int64) (*Account, error) { return r.account, nil }

type recoverySettings struct {
	SettingRepository
	value string
}

func (r recoverySettings) GetValue(context.Context, string) (string, error) { return r.value, nil }

type recoveryRound func(context.Context, *Account, ExcelRouteGrant, string) error

func (f recoveryRound) ProbeExcel(ctx context.Context, a *Account, g ExcelRouteGrant, m string) error {
	return f(ctx, a, g, m)
}

func TestExcelRecoveryUsesClaimedGrantWithoutRefresh(t *testing.T) {
	for _, scenario := range []string{"same grant", "different registration", "different workspace", "different local account", "expired token", "expired claim", "missing denied model", "model deselected", "retired model", "global opt-out", "account opt-out", "probe rejected"} {
		t.Run(scenario, func(t *testing.T) {
			p := excelFixtureConfig(t)
			a := &Account{ID: 24, Platform: PlatformOpenAI, Type: AccountTypeOAuth, Status: StatusActive, Schedulable: true, Credentials: map[string]any{"plan_type": "plus", "chatgpt_account_id": "w", "chatgpt_user_id": "u"}, Extra: map[string]any{excelIntent: false, "openai_excel_bps_auto_disable_403": true, "openai_excel_bps_recovery_probe": true, "openai_excel_bps_models": []string{"other", "gpt-6-astra"}}}
			r := &recoveryStore{claim: ExcelProbeClaim{AccountID: a.ID, Version: 6, Model: "gpt-6-astra"}, row: ExcelGrantRow{Version: 6, State: "forbidden", AccountID: "w", UserID: "u", Fence: "current"}}
			policy := `{"enabled":true,"auto_disable_403":true,"recovery_probe":true}`
			tokens := excelTokens{AccessToken: "existing-grant", RefreshToken: "existing-refresh", AccountID: "w", UserID: "u", ExpiresAt: time.Now().Add(time.Hour), Issuer: p.issuer, ClientID: p.clientID, Audience: p.audience, BPSScope: p.bpsScope, Audiences: []string{p.audience}, Scopes: []string{p.bpsScope}, Subject: "subject", Nonce: "consent"}
			switch scenario {
			case "different registration":
				tokens.ClientID = "another-registration"
			case "different workspace":
				a.Credentials["chatgpt_account_id"] = "other-workspace"
			case "different local account":
				a.ID++
			case "expired token":
				tokens.ExpiresAt = time.Now().Add(-time.Minute)
			case "expired claim":
				r.beginErr = ErrExcelConflict
			case "missing denied model":
				r.claim.Model = ""
			case "model deselected":
				a.Extra["openai_excel_bps_models"] = []string{"other"}
			case "retired model":
				r.claim.Model = "gpt-5.5"
				a.Extra["openai_excel_bps_all_models"] = true
			case "global opt-out":
				policy = `{"enabled":true,"auto_disable_403":true}`
			case "account opt-out":
				delete(a.Extra, "openai_excel_bps_recovery_probe")
			}
			cipher := &plainEncryptor{}
			var err error
			r.row.Ciphertext, err = sealExcel(cipher, "excel-grant-v1", r.claim.AccountID, tokens)
			require.NoError(t, err)
			probes := 0
			s := &ExcelAuthorizationService{store: r, provider: p, accounts: recoveryAccount{account: a}, settings: recoverySettings{value: policy}, cipher: cipher}
			s.probeExit = func(ctx context.Context, _ *Account, fn func(context.Context) error) error { return fn(ctx) }
			s.probe = recoveryRound(func(_ context.Context, actual *Account, grant ExcelRouteGrant, model string) error {
				probes++
				require.Same(t, a, actual)
				require.True(t, r.began)
				require.Equal(t, "gpt-6-astra", model)
				require.Equal(t, "existing-grant", grant.AccessToken)
				require.Equal(t, r.row.Version, grant.Version)
				if scenario == "probe rejected" {
					return ErrExcelRejected
				}
				return nil
			})
			err = s.Probe(context.Background(), r.claim.AccountID)
			require.Equal(t, scenario == "same grant", err == nil)
			require.Equal(t, scenario == "same grant", r.recovered)
			if scenario == "same grant" || scenario == "probe rejected" {
				require.Equal(t, 1, probes)
			} else {
				require.Zero(t, probes)
			}
		})
	}
}
