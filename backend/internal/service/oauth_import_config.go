package service

import (
	"bytes"
	"context"
	"encoding/json"
	"math"
	"strings"
	"unicode"

	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

type OAuthImportSource string

const (
	OAuthImportJSON  OAuthImportSource = "json"
	OAuthImportTwoFA OAuthImportSource = "completed_2fa"
)

type OAuthImportPolicy struct {
	Enabled           bool     `json:"enabled"`
	GroupIDs          []int64  `json:"group_ids"`
	Concurrency       *int     `json:"concurrency"`
	Priority          *int     `json:"priority"`
	LoadFactor        *int     `json:"load_factor"`
	ModelIDs          []string `json:"model_ids"`
	RateMultiplier    *float64 `json:"rate_multiplier"`
	JSONAutoSchedule  bool     `json:"json_auto_schedule"`
	TwoFAAutoSchedule bool     `json:"two_fa_auto_schedule"`
	BPSEnabled        bool     `json:"bps_enabled"`
	BPSAllModels      bool     `json:"bps_all_models"`
	BPSModelIDs       []string `json:"bps_model_ids"`
	BPSImage          bool     `json:"bps_image"`
	BPSSearch         bool     `json:"bps_search"`
}

func DefaultOAuthImportPolicy() OAuthImportPolicy {
	return OAuthImportPolicy{JSONAutoSchedule: true, TwoFAAutoSchedule: true, GroupIDs: []int64{}, ModelIDs: []string{}, BPSModelIDs: []string{}}
}

type OAuthImportConfigRepository interface {
	GetPolicy(ctx context.Context, platform string) (OAuthImportPolicy, error)
	PatchPolicy(ctx context.Context, platform string, patch map[string]json.RawMessage) (OAuthImportPolicy, error)
	CreateImport(ctx context.Context, input *CreateAccountInput, source OAuthImportSource) (*Account, bool, error)
}

func CheckOAuthImportAccess(ctx context.Context) error {
	if adminaccess.RestrictedFromContext(ctx) != nil {
		return infraerrors.Forbidden("OAUTH_IMPORT_FORBIDDEN", "A full administrator is required for OAuth import policies and credentials")
	}
	return nil
}

func SupportsOAuthImportPolicy(platform string) bool {
	switch platform {
	case PlatformOpenAI, PlatformAnthropic, PlatformAntigravity, PlatformGemini, PlatformGrok:
		return true
	}
	return false
}

func invalidImportPolicy(message string) error {
	return infraerrors.BadRequest("INVALID_OAUTH_IMPORT_POLICY", message)
}

// Patch merges only supplied fields. A null numeric override restores the account's normal creation value.
func (p *OAuthImportPolicy) Patch(platform string, patch map[string]json.RawMessage) error {
	if patch == nil {
		return invalidImportPolicy("Expected a policy object")
	}
	next := *p
	for key, raw := range patch {
		var field any
		nullable := false
		switch key {
		case "enabled":
			field = &next.Enabled
		case "group_ids":
			field = &next.GroupIDs
		case "concurrency":
			field, nullable = &next.Concurrency, true
		case "priority":
			field, nullable = &next.Priority, true
		case "load_factor":
			field, nullable = &next.LoadFactor, true
		case "model_ids":
			field = &next.ModelIDs
		case "rate_multiplier":
			field, nullable = &next.RateMultiplier, true
		case "json_auto_schedule":
			field = &next.JSONAutoSchedule
		case "two_fa_auto_schedule":
			field = &next.TwoFAAutoSchedule
		case "bps_enabled":
			field = &next.BPSEnabled
		case "bps_all_models":
			field = &next.BPSAllModels
		case "bps_model_ids":
			field = &next.BPSModelIDs
		case "bps_image":
			field = &next.BPSImage
		case "bps_search":
			field = &next.BPSSearch
		default:
			return invalidImportPolicy("Unknown policy field")
		}
		if !nullable && bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
			return invalidImportPolicy("Null is not allowed for " + key)
		}
		// Decode into fresh storage: encoding/json reuses existing slice backing arrays and pointer targets.
		switch target := field.(type) {
		case *[]string:
			*target = nil
		case *[]int64:
			*target = nil
		case **int:
			*target = nil
		case **float64:
			*target = nil
		}
		if err := json.Unmarshal(raw, field); err != nil {
			return invalidImportPolicy("Invalid value for " + key)
		}
	}
	if err := next.Validate(platform); err != nil {
		return err
	}
	*p = next
	return nil
}

func (p OAuthImportPolicy) Validate(platform string) error {
	if !SupportsOAuthImportPolicy(platform) {
		return invalidImportPolicy("Unsupported OAuth platform")
	}
	if len(p.GroupIDs) > 100 {
		return invalidImportPolicy("Select up to 100 groups")
	}
	groups := make(map[int64]bool, len(p.GroupIDs))
	for _, id := range p.GroupIDs {
		if id < 1 || groups[id] {
			return invalidImportPolicy("Group IDs must be positive and unique")
		}
		groups[id] = true
	}
	if (p.Concurrency != nil && (*p.Concurrency < 1 || *p.Concurrency > 10000)) ||
		(p.LoadFactor != nil && (*p.LoadFactor < 1 || *p.LoadFactor > 10000)) ||
		(p.Priority != nil && (*p.Priority < 0 || *p.Priority > 10000)) {
		return invalidImportPolicy("Concurrency and load factor must be 1–10000; priority must be 0–10000")
	}
	if v := p.RateMultiplier; v != nil && (*v < 0 || *v > 999999.9999 || math.IsNaN(*v) || math.IsInf(*v, 0)) {
		return invalidImportPolicy("The rate multiplier must be between 0 and 999999.9999")
	}
	for _, models := range [][]string{p.ModelIDs, p.BPSModelIDs} {
		if len(models) > 256 {
			return invalidImportPolicy("Select up to 256 models")
		}
		seen := make(map[string]bool, len(models))
		for _, model := range models {
			if model == "" || len(model) > 256 || strings.IndexFunc(model, unicode.IsSpace) >= 0 || strings.IndexFunc(model, unicode.IsControl) >= 0 || strings.ContainsAny(model, "*?") || seen[model] {
				return invalidImportPolicy("Model IDs must be unique, exact model names")
			}
			seen[model] = true
		}
	}
	if platform != PlatformOpenAI && (p.BPSEnabled || p.BPSImage || p.BPSSearch || p.BPSAllModels || len(p.BPSModelIDs) > 0) {
		return invalidImportPolicy("BPS options apply only to OpenAI OAuth")
	}
	if p.BPSEnabled && !p.BPSAllModels && len(p.BPSModelIDs) == 0 {
		return invalidImportPolicy("Select BPS models or explicitly allow all models")
	}
	return nil
}
