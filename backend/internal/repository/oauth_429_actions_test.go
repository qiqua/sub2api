package repository

import (
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestOAuth429ModelIntersection(t *testing.T) {
	account := &service.Account{
		Platform: service.PlatformOpenAI, Type: service.AccountTypeOAuth,
		Credentials: map[string]any{
			"model_mapping":         map[string]any{"client-*": "outside", "client-team-*": "ordinary", "client-team-denied": "outside"},
			"compact_model_mapping": map[string]any{"client-team-bad*": "outside", "ordinary": "compact"},
		},
	}
	ordinary, compact := oauth429ModelIntersection(account, []string{
		"client-team-good", "client-team-bad-compact", "client-team-denied", "client-other", "ordinary", "compact", "ungranted",
	})
	require.Equal(t, map[string]string{"client-team-good": "ordinary"}, ordinary)
	require.Equal(t, map[string]string{"client-team-good": "compact"}, compact)
}

func TestOAuth429ModelIntersectionUsesLivePassthroughPermissions(t *testing.T) {
	a := &service.Account{Platform: service.PlatformOpenAI, Type: service.AccountTypeOAuth,
		Extra:       map[string]any{"openai_oauth_passthrough": true},
		Credentials: map[string]any{"model_mapping": map[string]any{"old": "stale-target"}},
	}
	allowed := []string{"old", "new", "claude-opus-4"}
	ordinary, compact := oauth429ModelIntersection(a, allowed)
	require.Equal(t, map[string]string{"old": "old", "new": "new"}, ordinary)
	require.Equal(t, ordinary, compact)
	a.Extra["openai_passthrough_model_filter"] = true
	ordinary, compact = oauth429ModelIntersection(a, allowed)
	require.Equal(t, map[string]string{"old": "old"}, ordinary)
	require.Equal(t, ordinary, compact)
}
