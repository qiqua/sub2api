package service

import (
	"math"
	"slices"
	"strings"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
)

const oauthImportPauseReason = "oauth_import_pause_reason"

func invalidOAuthImport(message string) error {
	return infraerrors.BadRequest("INVALID_OAUTH_IMPORT", message)
}

// PrepareOAuthImport constructs a new account from a trusted source and a policy snapshot.
// Callers doing deduplication must never write this account over an existing one.
func PrepareOAuthImport(input *CreateAccountInput, source OAuthImportSource, policy OAuthImportPolicy, now time.Time) (*Account, error) {
	if input == nil || input.Type != AccountTypeOAuth || !SupportsOAuthImportPolicy(input.Platform) {
		return nil, invalidOAuthImport("Expected a supported OAuth account")
	}
	if source != OAuthImportJSON && source != OAuthImportTwoFA {
		return nil, invalidOAuthImport("Unknown OAuth import source")
	}
	if strings.TrimSpace(input.Name) == "" {
		return nil, invalidOAuthImport("Account name is required")
	}
	if err := policy.Validate(input.Platform); err != nil {
		return nil, err
	}
	in := *input
	var err error
	in.Credentials, err = cloneAccountJSONMap(input.Credentials)
	if err != nil {
		return nil, invalidOAuthImport("Invalid OAuth credentials object")
	}
	extra, err := cloneAccountJSONMap(input.Extra)
	if err != nil {
		return nil, invalidOAuthImport("Invalid account metadata object")
	}
	if err := ValidateOAuthImportMaterial(in.Credentials, extra); err != nil {
		return nil, err
	}
	DropOAuthImportMarkers(extra)
	DropOAuthImportMarkers(in.Credentials)
	if policy.Enabled {
		if len(policy.GroupIDs) > 0 {
			in.GroupIDs = policy.GroupIDs
		}
		if policy.Concurrency != nil {
			in.Concurrency = *policy.Concurrency
		}
		if policy.Priority != nil {
			in.Priority = *policy.Priority
		}
		if policy.LoadFactor != nil {
			in.LoadFactor = policy.LoadFactor
		}
		if in.RateMultiplier == nil {
			in.RateMultiplier = policy.RateMultiplier
		}
		if len(policy.ModelIDs) > 0 {
			if in.Credentials == nil {
				in.Credentials = make(map[string]any)
			}
			mapping := make(map[string]any, len(policy.ModelIDs))
			existing, _ := in.Credentials["model_mapping"].(map[string]any)
			for _, model := range policy.ModelIDs {
				mapping[model] = model
				if target, ok := existing[model].(string); ok && strings.TrimSpace(target) != "" {
					mapping[model] = target
				}
			}
			in.Credentials["model_mapping"] = mapping
			if (&Account{Platform: in.Platform, Type: in.Type, Extra: extra}).IsOpenAIPassthroughEnabled() {
				extra["openai_passthrough_model_filter"] = true
			}
		}
	}
	if in.RateMultiplier != nil && (math.IsNaN(*in.RateMultiplier) || math.IsInf(*in.RateMultiplier, 0)) {
		return nil, invalidOAuthImport("Rate multiplier must be finite")
	}
	extra, err = normalizeOpenAILongContextBillingExtra(in.Platform, extra)
	if err != nil {
		return nil, err
	}
	extra, err = normalizeGrokMediaEligibilityExtra(in.Platform, extra)
	if err != nil {
		return nil, err
	}
	extra, err = normalizeOpenAIAutoResetCreditExtra(in.Platform, in.Type, false, extra)
	if err != nil {
		return nil, err
	}
	if err := ValidateUpstreamRequestIDHeaderExtra(extra); err != nil {
		return nil, err
	}
	if err := NormalizeHeaderOverrideCredentials(in.Credentials); err != nil {
		return nil, err
	}
	if err := ValidateHeaderOverrideVariableUsage(in.Type, in.Credentials); err != nil {
		return nil, err
	}
	if err := NormalizeProtocolRulesCredentials(in.Credentials); err != nil {
		return nil, err
	}
	in.Credentials = SanitizeStoredCredentials(in.Platform, in.Credentials)
	a, err := buildAccountForCreate(&in, extra)
	if err != nil {
		return nil, err
	}
	a.GroupIDs = slices.Clone(in.GroupIDs)
	if a.Extra == nil {
		a.Extra = make(map[string]any)
	}
	reason := oauthImportCredentialPause(a, now)
	if reason == "" && policy.Enabled && ((source == OAuthImportJSON && !policy.JSONAutoSchedule) || (source == OAuthImportTwoFA && !policy.TwoFAAutoSchedule)) {
		reason = "auto_schedule_disabled"
	}
	if reason != "" {
		a.Schedulable = false
		a.Extra[oauthImportPauseReason] = reason
	}
	// M03 stores intent on the account. Grant readiness is owned by the separate
	// Excel authorization flow. An ineligible account still imports normally.
	if policy.Enabled && policy.BPSEnabled && ExcelEligible(a) {
		options := map[string]any{
			"openai_excel_bps": true, "openai_excel_bps_all_models": policy.BPSAllModels,
			"openai_excel_bps_models": slices.Clone(policy.BPSModelIDs),
			"openai_excel_bps_image":  policy.BPSImage, "openai_excel_bps_search": policy.BPSSearch,
		}
		if err := ValidateExcelAccountOptions(a, options); err != nil {
			return nil, err
		}
		for key, value := range options {
			a.Extra[key] = value
		}
	}
	return a, nil
}

func ValidateOAuthImportMaterial(credentials, extra map[string]any) error {
	if oauthImportContainsLoginSecret(credentials) || oauthImportContainsLoginSecret(extra) {
		return invalidOAuthImport("Remove password, cookie, and multi-factor sign-in material before importing")
	}
	return nil
}

// DropOAuthImportMarkers protects server-owned import and grant settings on reimport.
func DropOAuthImportMarkers(fields map[string]any) {
	for key := range fields {
		if reservedOAuthImportKey(key) {
			delete(fields, key)
		}
	}
}

var oauthImportKeyNormalizer = strings.NewReplacer("_", "", "-", "", " ", "", ".", "")

func oauthImportContainsLoginSecret(value any) bool {
	switch value := value.(type) {
	case map[string]any:
		for key, child := range value {
			key = oauthImportKeyNormalizer.Replace(strings.ToLower(key))
			switch {
			case strings.Contains(key, "password"), strings.Contains(key, "totp"), strings.Contains(key, "passwd"), strings.Contains(key, "cookie"), strings.HasPrefix(key, "twofactor"), strings.HasPrefix(key, "2fa"), strings.HasPrefix(key, "mfa"), strings.HasPrefix(key, "otp"), key == "sso", key == "ssorw", key == "ssotoken", key == "recoverycodes", key == "backupcodes":
				return true
			}
			if oauthImportContainsLoginSecret(child) {
				return true
			}
		}
	case []any:
		for _, child := range value {
			if oauthImportContainsLoginSecret(child) {
				return true
			}
		}
	}
	return false
}

func reservedOAuthImportKey(key string) bool {
	key = oauthImportKeyNormalizer.Replace(strings.ToLower(key))
	return strings.HasPrefix(key, "openaiexcel") || strings.HasPrefix(key, "excelbps") || strings.HasPrefix(key, "bps") || key == "schedulable" || strings.HasPrefix(key, "oauthimport") || key == "syntheticuitest"
}

func oauthImportCredentialPause(a *Account, now time.Time) string {
	if a.ExpiresAt != nil && a.AutoPauseOnExpired && !now.Before(*a.ExpiresAt) {
		return "account_expired"
	}
	if a.IsOpenAIAgentIdentity() {
		if _, err := agentIdentityKeyFromAccount(a); err != nil {
			return "missing_credentials"
		}
		return ""
	}
	refresh, _ := a.Credentials["refresh_token"].(string)
	if strings.TrimSpace(refresh) != "" && !a.IsOpenAIPersonalAccessToken() {
		return ""
	}
	access, _ := a.Credentials["access_token"].(string)
	access = strings.TrimSpace(access)
	if access == "" {
		return "missing_credentials"
	}
	if raw, ok := a.Credentials["expires_at"]; ok && raw != nil && raw != "" {
		expires := a.GetCredentialAsTime("expires_at")
		if expires == nil || !now.Before(*expires) {
			return "expired_credentials"
		}
	}
	// An explicitly later expires_at cannot extend an access-only JWT's lifetime.
	if claims, err := openai.DecodeIDToken(access); err == nil && claims.Exp != 0 && claims.Exp <= now.Unix() {
		return "expired_credentials"
	}
	return ""
}
