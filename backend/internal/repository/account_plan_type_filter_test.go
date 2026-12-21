package repository

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestNormalizedAccountPlanTypeCandidates(t *testing.T) {
	require.Equal(t, []string{"pro", "chatgptpro"}, normalizedAccountPlanTypeCandidates("Pro-200"))
	require.Equal(t, []string{"promax"}, normalizedAccountPlanTypeCandidates("pro_max"))
	require.Equal(t, []string{"prolite"}, normalizedAccountPlanTypeCandidates("pro-lite"))
	require.Equal(t, []string{"team"}, normalizedAccountPlanTypeCandidates("business_standard"))
	require.Equal(t, []string{"free"}, normalizedAccountPlanTypeCandidates(" Free "))
}

func TestAccountUsageWindowPredicateRecognizesSupportedModes(t *testing.T) {
	for _, mode := range []string{"5h_full", "7d_full", "any_full", "5h_available", "7d_available", "any_available"} {
		require.NotNil(t, accountUsageWindowPredicate(mode), mode)
	}
	require.Nil(t, accountUsageWindowPredicate("invalid_window"))
}
