package service

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestPrepareOAuthImportSourceScheduling(t *testing.T) {
	now := time.Unix(1700000000, 0)
	input := &CreateAccountInput{
		Name: "session", Platform: PlatformOpenAI, Type: AccountTypeOAuth,
		Credentials: map[string]any{"access_token": "access"},
		Extra:       map[string]any{"schedulable": true, "openai_excel_bps": true, "oauth_import_pause_reason": "forged", "label": "keep"},
	}
	for _, jsonOn := range []bool{false, true} {
		for _, twoFAOn := range []bool{false, true} {
			policy := OAuthImportPolicy{Enabled: true, JSONAutoSchedule: jsonOn, TwoFAAutoSchedule: twoFAOn}
			for source, want := range map[OAuthImportSource]bool{OAuthImportJSON: jsonOn, OAuthImportTwoFA: twoFAOn} {
				a, err := PrepareOAuthImport(input, source, policy, now)
				require.NoError(t, err)
				require.Equal(t, want, a.Schedulable)
				require.Equal(t, StatusActive, a.Status)
				require.Equal(t, "keep", a.Extra["label"])
				require.NotContains(t, a.Extra, "schedulable")
				require.NotContains(t, a.Extra, "openai_excel_bps")
				if want {
					require.NotContains(t, a.Extra, "oauth_import_pause_reason")
				} else {
					require.Equal(t, "auto_schedule_disabled", a.Extra["oauth_import_pause_reason"])
				}
			}
		}
	}
	require.Equal(t, "forged", input.Extra["oauth_import_pause_reason"])
}

func TestPrepareOAuthImportRequiresUsableCredentials(t *testing.T) {
	now := time.Now()
	for _, tc := range []struct {
		credentials map[string]any
		reason      string
	}{
		{map[string]any{"email": "pending@example.invalid", "id_token": "metadata"}, "missing_credentials"},
		{map[string]any{"access_token": "expired", "expires_at": now.Add(-time.Hour).Unix()}, "expired_credentials"},
		{map[string]any{"access_token": "expired", "expires_at": now.Add(-time.Hour).Unix(), "refresh_token": "renewable"}, ""},
	} {
		in := &CreateAccountInput{Name: "pending", Type: AccountTypeOAuth, Platform: PlatformOpenAI, Credentials: tc.credentials}
		a, err := PrepareOAuthImport(in, OAuthImportJSON, DefaultOAuthImportPolicy(), now)
		require.NoError(t, err)
		require.Equal(t, tc.reason == "", a.Schedulable)
		if tc.reason != "" {
			require.Equal(t, tc.reason, a.Extra[oauthImportPauseReason])
		}
	}
}

func TestPrepareOAuthImportModelScopeAndExplicitRate(t *testing.T) {
	policy := DefaultOAuthImportPolicy()
	policy.Enabled, policy.BPSEnabled = true, true
	policy.ModelIDs = []string{"gpt-5"}
	policy.BPSModelIDs = []string{"gpt-5"}
	defaultRate, accountRate := 2.5, 0.7
	policy.RateMultiplier = &defaultRate
	in := &CreateAccountInput{Name: "free", Type: AccountTypeOAuth, Platform: PlatformOpenAI,
		Credentials: map[string]any{"refresh_token": "fixture", "plan_type": "free"}, RateMultiplier: &accountRate}
	a, err := PrepareOAuthImport(in, OAuthImportJSON, policy, time.Now())
	require.NoError(t, err)
	require.Equal(t, accountRate, *a.RateMultiplier)
	require.NotContains(t, a.Extra, "openai_excel_bps")
	require.False(t, a.IsModelSupported("unselected"))
	require.True(t, a.IsModelSupported("gpt-5"))
	in.Credentials["login"] = map[string]any{"totp_secret": "fixture"}
	_, err = PrepareOAuthImport(in, OAuthImportJSON, policy, time.Now())
	require.Error(t, err)
}
