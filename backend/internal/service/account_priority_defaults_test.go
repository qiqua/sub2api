package service

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestNormalizeOpenAIAccountPriority(t *testing.T) {
	tests := []struct {
		name        string
		platform    string
		accountType string
		credentials map[string]any
		priority    int
		want        int
	}{
		{
			name:        "non-openai untouched",
			platform:    PlatformAnthropic,
			accountType: AccountTypeOAuth,
			credentials: map[string]any{"plan_type": "free"},
			priority:    1,
			want:        1,
		},
		{
			name:        "openai apikey untouched",
			platform:    PlatformOpenAI,
			accountType: AccountTypeAPIKey,
			credentials: map[string]any{"plan_type": "free"},
			priority:    1,
			want:        1,
		},
		{
			name:        "free default priority becomes 200",
			platform:    PlatformOpenAI,
			accountType: AccountTypeOAuth,
			credentials: map[string]any{"plan_type": "free"},
			priority:    1,
			want:        openAIFreeDefaultAccountPriority,
		},
		{
			name:        "plus default priority becomes 20",
			platform:    PlatformOpenAI,
			accountType: AccountTypeOAuth,
			credentials: map[string]any{"chatgpt_plan_type": "plus"},
			priority:    50,
			want:        openAIPlusDefaultAccountPriority,
		},
		{
			name:        "pro max default priority becomes 100",
			platform:    PlatformOpenAI,
			accountType: AccountTypeOAuth,
			credentials: map[string]any{"plan_type": "pro_max"},
			priority:    0,
			want:        openAIProDefaultAccountPriority,
		},
		{
			name:        "explicit custom priority preserved",
			platform:    PlatformOpenAI,
			accountType: AccountTypeOAuth,
			credentials: map[string]any{"plan_type": "plus"},
			priority:    7,
			want:        7,
		},
		{
			name:        "team keeps priority 1",
			platform:    PlatformOpenAI,
			accountType: AccountTypeOAuth,
			credentials: map[string]any{"plan_type": "team"},
			priority:    1,
			want:        1,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := normalizeOpenAIAccountPriority(tc.platform, tc.accountType, tc.credentials, tc.priority)
			require.Equal(t, tc.want, got)
		})
	}
}
