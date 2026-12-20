package service

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestOpenAIIQScheduleOrderTiers(t *testing.T) {
	paidNormalPlus := &Account{
		ID:          1,
		Platform:    PlatformOpenAI,
		Type:        AccountTypeOAuth,
		Priority:    20,
		Credentials: map[string]any{"plan_type": "plus"},
		Extra:       map[string]any{AccountExtraHookAIIQCheckKey: map[string]any{"status": "normal"}},
	}
	paidUncheckedTeam := &Account{
		ID:          2,
		Platform:    PlatformOpenAI,
		Type:        AccountTypeOAuth,
		Priority:    1,
		Credentials: map[string]any{"plan_type": "team"},
	}
	paidErrorTeam := &Account{
		ID:          3,
		Platform:    PlatformOpenAI,
		Type:        AccountTypeOAuth,
		Priority:    1,
		Credentials: map[string]any{"plan_type": "team"},
		Extra:       map[string]any{AccountExtraHookAIIQCheckKey: map[string]any{"status": "error"}},
	}
	paidDegradedTeam := &Account{
		ID:          4,
		Platform:    PlatformOpenAI,
		Type:        AccountTypeOAuth,
		Priority:    1,
		Credentials: map[string]any{"plan_type": "team"},
		Extra:       map[string]any{AccountExtraHookAIIQCheckKey: map[string]any{"status": "degraded"}},
	}
	freeNormal := &Account{
		ID:          5,
		Platform:    PlatformOpenAI,
		Type:        AccountTypeOAuth,
		Priority:    1,
		Credentials: map[string]any{"plan_type": "free"},
		Extra:       map[string]any{AccountExtraHookAIIQCheckKey: map[string]any{"status": "normal"}},
	}
	freeDegraded := &Account{
		ID:          6,
		Platform:    PlatformOpenAI,
		Type:        AccountTypeOAuth,
		Priority:    1,
		Credentials: map[string]any{"plan_type": "free"},
		Extra:       map[string]any{AccountExtraHookAIIQCheckKey: map[string]any{"status": "degraded"}},
	}

	candidates := []*Account{freeDegraded, paidDegradedTeam, freeNormal, paidErrorTeam, paidUncheckedTeam, paidNormalPlus}
	sortOpenAIAccountsByPriorityIQAndLastUsed(candidates)

	gotIDs := make([]int64, len(candidates))
	for i, acc := range candidates {
		gotIDs[i] = acc.ID
	}
	require.Equal(t, []int64{1, 2, 3, 4, 5, 6}, gotIDs)
}

func TestOpenAIEffectiveSchedulingPriorityPreservesAffineRatioForUncheckedPaid(t *testing.T) {
	a := &Account{ID: 1, Platform: PlatformOpenAI, Type: AccountTypeOAuth, Priority: 1}
	b := &Account{ID: 2, Platform: PlatformOpenAI, Type: AccountTypeOAuth, Priority: 5}
	c := &Account{ID: 3, Platform: PlatformOpenAI, Type: AccountTypeOAuth, Priority: 10}

	pa := openAIEffectiveSchedulingPriority(a)
	pb := openAIEffectiveSchedulingPriority(b)
	pc := openAIEffectiveSchedulingPriority(c)

	origRatio := float64(b.Priority-a.Priority) / float64(c.Priority-a.Priority)
	newRatio := float64(pb-pa) / float64(pc-pa)
	require.InDelta(t, origRatio, newRatio, 1e-12)
}

func TestOpenAIIQStickyYieldTargetMaxTier(t *testing.T) {
	normalPaid := &Account{
		Platform: PlatformOpenAI,
		Type:     AccountTypeOAuth,
		Extra:    map[string]any{AccountExtraHookAIIQCheckKey: map[string]any{"status": "normal"}},
	}
	_, shouldCheck := openAIIQStickyYieldTargetMaxTier(normalPaid)
	require.False(t, shouldCheck)

	degradedPaid := &Account{
		Platform: PlatformOpenAI,
		Type:     AccountTypeOAuth,
		Extra:    map[string]any{AccountExtraHookAIIQCheckKey: map[string]any{"status": "degraded"}},
	}
	maxTier, shouldCheck := openAIIQStickyYieldTargetMaxTier(degradedPaid)
	require.True(t, shouldCheck)
	require.Equal(t, 1, maxTier)

	freeAcc := &Account{
		Platform:    PlatformOpenAI,
		Type:        AccountTypeOAuth,
		Credentials: map[string]any{"plan_type": "free"},
	}
	maxTier, shouldCheck = openAIIQStickyYieldTargetMaxTier(freeAcc)
	require.True(t, shouldCheck)
	require.Equal(t, 1, maxTier)
}
