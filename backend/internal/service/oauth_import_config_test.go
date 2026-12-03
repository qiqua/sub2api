package service

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestOAuthImportPolicyPartialSave(t *testing.T) {
	policy := DefaultOAuthImportPolicy()
	apply := func(body string) error {
		var fields map[string]json.RawMessage
		require.NoError(t, json.Unmarshal([]byte(body), &fields))
		return policy.Patch(PlatformOpenAI, fields)
	}
	require.NoError(t, apply(`{"enabled":true,"group_ids":[8],"rate_multiplier":0.5,"bps_enabled":true,"bps_model_ids":["gpt-5"],"json_auto_schedule":false}`))
	require.NoError(t, apply(`{"priority":0}`))
	require.Equal(t, 0, *policy.Priority)
	require.Equal(t, 0.5, *policy.RateMultiplier)
	require.Equal(t, []int64{8}, policy.GroupIDs)
	require.False(t, policy.JSONAutoSchedule)
	require.True(t, policy.TwoFAAutoSchedule)
	require.True(t, policy.BPSEnabled)
	require.Equal(t, []string{"gpt-5"}, policy.BPSModelIDs)
	require.Error(t, apply(`{"priority":6,"group_ids":[-1],"rate_multiplier":4}`))
	require.Equal(t, 0, *policy.Priority)
	require.Equal(t, 0.5, *policy.RateMultiplier)
	require.Equal(t, []int64{8}, policy.GroupIDs)
	require.Error(t, apply(`{"two_fa_auto_schedule":null}`))
	require.Error(t, apply(`{"credentials":{"refresh_token":"fixture"}}`))
	require.NoError(t, apply(`{"rate_multiplier":null}`))
	require.Nil(t, policy.RateMultiplier)
}
