package service

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestEnableBPSPlanValidation(t *testing.T) {
	plan := &ScheduledTestPlan{AccountID: 1, ModelID: "gpt-test", Quality: &AccountQualityConfig{Action: QualityActionEnableBPS}}
	require.Error(t, validateAccountQualityPlan(plan))
	p := &AccountQualityBPSConfig{Models: []string{"m1"}, PassThreshold: 1}
	plan.Quality.BPS = p
	require.Error(t, validateAccountQualityPlan(plan))
	p.UsagePercent = 81.5
	require.NoError(t, validateAccountQualityPlan(plan))
	p.Models = []string{"*"}
	require.Error(t, validateAccountQualityPlan(plan))
	p.AllModels = true
	require.NoError(t, validateAccountQualityPlan(plan))
	require.Empty(t, p.Models)
}

func TestQualityBPSThresholds(t *testing.T) {
	p := &AccountQualityBPSConfig{FailureThreshold: 2, UsagePercent: 80, HoldOnUsage: true}
	require.Empty(t, p.Trigger(1, 79.9, true))
	require.Equal(t, "quality_failure", p.Trigger(2, 0, false))
	require.Equal(t, "usage", p.Trigger(0, 80, true))
	require.True(t, p.HoldForUsage(80, true))
	p.RequireAll = true
	require.Empty(t, p.Trigger(2, 99, false))
	require.Empty(t, p.Trigger(1, 80, true))
	require.Equal(t, "quality_and_usage", p.Trigger(2, 80, true))
	require.False(t, p.HoldForUsage(80, true))
	p.FailureThreshold = 0
	require.Equal(t, "usage", p.Trigger(0, 80, true))
	require.True(t, p.HoldForUsage(80, true))
}

func TestQualityBPSCurrentUsage(t *testing.T) {
	now := time.Date(2026, 1, 10, 12, 0, 0, 0, time.UTC)
	a := &Account{Platform: PlatformOpenAI, Type: AccountTypeOAuth, Extra: map[string]any{
		"codex_5h_used_percent": 98.0, "codex_5h_reset_at": now.Format(time.RFC3339),
		"codex_7d_used_percent": 83.5, "codex_usage_updated_at": now.Add(-time.Minute).Format(time.RFC3339), "codex_7d_reset_after_seconds": 120,
	}}
	usage, ok := QualityBPSCurrentUsage(a, now)
	require.True(t, ok)
	require.Equal(t, 83.5, usage)
	_, ok = QualityBPSCurrentUsage(a, now.Add(time.Minute))
	require.False(t, ok)
	delete(a.Extra, "codex_usage_updated_at")
	_, ok = QualityBPSCurrentUsage(a, now)
	require.False(t, ok)
	a.Credentials = map[string]any{"chatgpt_account_id": "current"}
	a.Extra["chatgpt_account_id"] = "previous"
	a.Extra["codex_7d_reset_at"] = now.Add(time.Hour).Format(time.RFC3339)
	_, ok = QualityBPSCurrentUsage(a, now)
	require.False(t, ok)
}
