package service

import (
	"context"
	"encoding/json"
	"math"
	"slices"
	"strings"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

const (
	excelIntent           = "openai_excel_bps"
	excelAutoMoveOn403    = "openai_excel_bps_auto_move_on_403"
	excel403TargetGroupID = "openai_excel_bps_403_target_group_id"
)

func ExcelEligible(a *Account) bool {
	return a != nil && a.Platform == PlatformOpenAI && a.Type == AccountTypeOAuth && !a.IsShadow() &&
		!a.IsOpenAIPersonalAccessToken() && !a.IsOpenAIAgentIdentity() && !strings.EqualFold(strings.TrimSpace(a.GetCredential("plan_type")), "free")
}

func excelOption(key string) bool {
	return key == excelIntent || strings.HasPrefix(key, excelIntent+"_")
}

func hasExcelOptions(extra map[string]any) bool {
	for k := range extra {
		if excelOption(k) {
			return true
		}
	}
	return false
}

func excelEnabled(a *Account, key string) bool {
	v, _ := a.Extra[key].(bool)
	return v
}

func excelGroupID(raw any) (int64, bool) {
	switch n := raw.(type) {
	case int:
		return int64(n), n >= 0
	case int64:
		return n, n >= 0
	case float64:
		return int64(n), n >= 0 && n <= 1<<53-1 && n == math.Trunc(n)
	case json.Number:
		v, err := n.Int64()
		return v, err == nil && v >= 0
	default:
		return 0, false
	}
}

func excelModelList(raw any) ([]string, bool) {
	switch v := raw.(type) {
	case []string:
		return v, true
	case []any:
		if len(v) > 256 {
			return nil, false
		}
		out := make([]string, len(v))
		for i, item := range v {
			s, ok := item.(string)
			if !ok {
				return nil, false
			}
			out[i] = s
		}
		return out, true
	default:
		return nil, false
	}
}

// ValidateExcelAccountOptions validates only fields supplied by the caller. Authorization material never belongs in generic extra.
func ValidateExcelAccountOptions(a *Account, patch map[string]any) error {
	for k, v := range patch {
		if !excelOption(k) {
			continue
		}
		if !ExcelEligible(a) {
			return infraerrors.BadRequest("EXCEL_ACCOUNT_INELIGIBLE", "Excel BPS requires a supported primary OpenAI OAuth account")
		}
		valid := false
		switch k {
		case excelIntent, excelAutoMoveOn403, "openai_excel_bps_all_models", "openai_excel_bps_image", "openai_excel_bps_search", "openai_excel_bps_web_search_auto", "openai_excel_bps_recovery_probe", "openai_excel_bps_auto_disable_403", "openai_excel_bps_ignore_encrypted_content":
			_, valid = v.(bool)
		case excel403TargetGroupID, "openai_excel_bps_recovery_group_id":
			_, valid = excelGroupID(v)
		case "openai_excel_bps_403_recovery_interval_minutes":
			minutes, ok := excelGroupID(v)
			valid = ok && minutes >= 1 && minutes <= 10080
		case "openai_excel_bps_models":
			models, ok := excelModelList(v)
			valid = ok && len(models) <= 256
			for _, m := range models {
				if m == "" || len(m) > 256 || strings.ContainsAny(m, " \t\n\r*") {
					valid = false
					break
				}
			}
		}
		if !valid {
			return infraerrors.BadRequest("INVALID_EXCEL_OPTION", "Invalid Excel BPS option")
		}
	}
	return nil
}

func (s *adminServiceImpl) validateExcelAccountOptions(ctx context.Context, a *Account, patch map[string]any) error {
	if err := ValidateExcelAccountOptions(a, patch); err != nil {
		return err
	}
	move, changeMove := patch[excelAutoMoveOn403]
	target, changeTarget := patch[excel403TargetGroupID]
	if !changeMove && !changeTarget {
		return nil
	}
	// Partial edits may enable a previously saved target, including explicit zero.
	if !changeTarget {
		if move != true {
			return nil
		}
		target = a.Extra[excel403TargetGroupID]
	}
	id, ok := excelGroupID(target)
	if !ok {
		return infraerrors.BadRequest("INVALID_EXCEL_OPTION", "Select a 403 destination group or explicitly choose 0 to leave all groups")
	}
	if id == 0 {
		return nil
	}
	if s.groupRepo == nil {
		return ErrGroupNotFound
	}
	group, err := s.groupRepo.GetByIDLite(ctx, id)
	if err != nil {
		return err
	}
	if group == nil || !group.IsActive() || (group.Platform != PlatformOpenAI && group.Platform != PlatformComposite) {
		return infraerrors.BadRequest("INVALID_EXCEL_OPTION", "Select an active OpenAI or composite destination group")
	}
	return s.ValidateAccountGroupBindings(ctx, []int64{id})
}

// ExcelModelCandidate selects a transport for an already authorized, mapped model. It does not grant model access.
func ExcelModelCandidate(a *Account, model, mode string) bool {
	if !ExcelEligible(a) || !excelEnabled(a, excelIntent) || model == "" {
		return false
	}
	switch mode {
	case "image", "search":
		if !excelEnabled(a, excelIntent+"_"+mode) {
			return false
		}
	case "text":
	default:
		return false
	}
	if excelEnabled(a, "openai_excel_bps_all_models") {
		return true
	}
	switch models := a.Extra["openai_excel_bps_models"].(type) {
	case []string:
		return slices.Contains(models, model)
	case []any:
		for _, v := range models {
			if name, ok := v.(string); ok && name == model {
				return true
			}
		}
	}
	return false
}
