package service

import (
	"errors"
	"math"
	"time"
)

const QualityActionEnableBPS = "enable_bps"

type AccountQualityBPSConfig struct {
	FailureThreshold int      `json:"failure_threshold"`
	UsagePercent     float64  `json:"usage_percent"`
	RequireAll       bool     `json:"require_all"`
	AllModels        bool     `json:"all_models"`
	Models           []string `json:"models"`
	PassThreshold    int      `json:"pass_threshold"`
	HoldOnUsage      bool     `json:"hold_on_usage"`
	AutoRestore      bool     `json:"auto_restore"`
}

func (p *AccountQualityBPSConfig) Validate() error {
	if p == nil {
		return errors.New("enable_bps requires BPS settings")
	}
	if p.FailureThreshold < 0 || p.FailureThreshold > 100 || math.IsNaN(p.UsagePercent) || p.UsagePercent < 0 || p.UsagePercent > 100 || (p.FailureThreshold == 0 && p.UsagePercent == 0) {
		return errors.New("BPS requires a failure or usage threshold between 0 and 100")
	}
	if p.PassThreshold == 0 {
		p.PassThreshold = 1
	}
	if p.PassThreshold < 1 || p.PassThreshold > 100 {
		return errors.New("BPS recovery requires 1 to 100 native passes")
	}
	if p.AllModels {
		p.Models = nil
		return nil
	}
	if len(p.Models) == 0 || len(p.Models) > 50 {
		return errors.New("select 1 to 50 BPS models or all models")
	}
	seen := make(map[string]bool, len(p.Models))
	for _, model := range p.Models {
		if !validQualityModel(model) || seen[model] {
			return errors.New("BPS model IDs must be exact and distinct")
		}
		seen[model] = true
	}
	return nil
}

// QualityBPSCurrentUsage evaluates only windows for the current identity with a known future reset.
func QualityBPSCurrentUsage(a *Account, now time.Time) (float64, bool) {
	if a == nil || !openAICodexSnapshotIdentityTrusted(a) {
		return 0, false
	}
	var highest float64
	var found bool
	for _, window := range [...]string{"5h", "7d"} {
		if !openAIQuotaWindowResetPending(a.Extra, window, now) {
			continue
		}
		used, ok := resolveAccountExtraNumber(a.Extra, "codex_"+window+"_used_percent")
		if ok && used >= 0 && !math.IsInf(used, 0) {
			highest, found = math.Max(highest, used), true
		}
	}
	return highest, found
}

func (p *AccountQualityBPSConfig) Trigger(failures int, usage float64, hasUsage bool) string {
	failed := p.FailureThreshold > 0 && failures >= p.FailureThreshold
	high := p.UsagePercent > 0 && hasUsage && usage >= p.UsagePercent
	switch {
	case failed && high:
		return "quality_and_usage"
	case p.RequireAll && p.FailureThreshold > 0 && p.UsagePercent > 0:
		return ""
	case failed:
		return "quality_failure"
	case high:
		return "usage"
	default:
		return ""
	}
}

func (p *AccountQualityBPSConfig) HoldForUsage(usage float64, hasUsage bool) bool {
	return p.HoldOnUsage && (!p.RequireAll || p.FailureThreshold == 0) && p.UsagePercent > 0 && hasUsage && usage >= p.UsagePercent
}
