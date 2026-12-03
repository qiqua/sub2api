//go:build unit

package service

import (
	"context"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
)

func TestExcel403MoveAccountOptions(t *testing.T) {
	groups := &groupRepoStubForAdmin{getByIDByID: map[int64]*Group{
		1: {Platform: PlatformOpenAI, Status: StatusActive},
		2: {Platform: PlatformComposite, Status: StatusActive},
		3: {Platform: PlatformAnthropic, Status: StatusActive},
		4: {Platform: PlatformOpenAI, Status: "inactive"},
	}}
	svc := &adminServiceImpl{groupRepo: groups}
	account := &Account{Platform: PlatformOpenAI, Type: AccountTypeOAuth, Extra: map[string]any{"openai_excel_bps_recovery_group_id": 1}}
	validate := func(patch map[string]any) error {
		return svc.validateExcelAccountOptions(context.Background(), account, patch)
	}
	on := map[string]any{excelAutoMoveOn403: true}
	require.Error(t, validate(on), "recovery destination does not supply the 403 target")
	require.NoError(t, validate(map[string]any{excelAutoMoveOn403: false}))
	for _, invalid := range []any{nil, "0", -1, 1.25} {
		require.Error(t, validate(map[string]any{excel403TargetGroupID: invalid}))
	}
	require.Error(t, validate(map[string]any{excelAutoMoveOn403: "true", excel403TargetGroupID: 0}))
	require.NoError(t, validate(map[string]any{excelAutoMoveOn403: true, excel403TargetGroupID: 0}))
	account.Extra[excel403TargetGroupID] = float64(0)
	require.NoError(t, validate(on), "partial enable reuses stored explicit zero")
	require.NoError(t, validate(map[string]any{excel403TargetGroupID: 1}))
	require.NoError(t, validate(map[string]any{excel403TargetGroupID: 2}))
	for _, id := range []int64{3, 4, 5} {
		require.Error(t, validate(map[string]any{excel403TargetGroupID: id}))
	}
	svc.cfg = &config.Config{RunMode: config.RunModeSimple}
	account.Extra[excel403TargetGroupID] = 2
	require.Error(t, validate(on), "simple mode binding guard rechecks stored composite destination on enable")
	require.NoError(t, validate(map[string]any{"openai_excel_bps_recovery_probe": true}), "unrelated patch leaves stored intent alone")
}

func TestExcel403RecoveryIntervalOptions(t *testing.T) {
	a := &Account{Platform: PlatformOpenAI, Type: AccountTypeOAuth}
	for _, minutes := range []any{0, -1, 10081, 1.5, "60", nil} {
		require.Error(t, ValidateExcelAccountOptions(a, map[string]any{"openai_excel_bps_403_recovery_interval_minutes": minutes}))
	}
	for _, minutes := range []any{1, 60, float64(10080)} {
		require.NoError(t, ValidateExcelAccountOptions(a, map[string]any{"openai_excel_bps_403_recovery_interval_minutes": minutes}))
	}
	require.NoError(t, ValidateExcelAccountOptions(a, nil))
}
