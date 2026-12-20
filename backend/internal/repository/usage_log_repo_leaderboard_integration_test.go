//go:build integration

package repository

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/usagestats"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestUsageLogLeaderboard(t *testing.T) {
	ctx := context.Background()
	tx := testEntTx(t)
	client := tx.Client()
	repo := newUsageLogRepositoryWithSQL(client, tx)
	owner := mustCreateUser(t, client, &service.User{Email: "leaderboard-owner@example.org"})
	other := mustCreateUser(t, client, &service.User{Email: "leaderboard-other@example.net"})
	work := mustCreateApiKey(t, client, &service.APIKey{UserID: owner.ID, Name: "Work", Key: "sk-leaderboard-work"})
	unnamed := mustCreateApiKey(t, client, &service.APIKey{UserID: owner.ID, Name: " ", Key: "sk-leaderboard-unnamed"})
	private := mustCreateApiKey(t, client, &service.APIKey{UserID: other.ID, Name: "Private key", Key: "sk-leaderboard-private"})
	account := mustCreateAccount(t, client, &service.Account{Name: "leaderboard-account"})
	start := time.Date(2002, 2, 23, 0, 0, 0, 0, time.UTC)
	end := start.AddDate(0, 0, 1)

	// Insert historical rows directly: current writers fill in missing requested_model.
	insert := func(at time.Time, key *service.APIKey, billing int8, model string, requested any, cost float64, input int) {
		t.Helper()
		_, err := tx.ExecContext(ctx, `INSERT INTO usage_logs
			(user_id, api_key_id, account_id, billing_type, model, requested_model, actual_cost,
			 input_tokens, output_tokens, cache_creation_tokens, cache_read_tokens, created_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, 2, 3, 4, $9)`,
			key.UserID, key.ID, account.ID, billing, model, requested, cost, input, at)
		require.NoError(t, err)
	}
	insert(start, work, service.BillingTypeBalance, "routed", "requested", 2.5, 1)
	insert(start, unnamed, service.BillingTypeBalance, "legacy", nil, 1.5, 2)
	insert(start, work, service.BillingTypeSubscription, "legacy", "  ", 10, 3)
	insert(start, private, service.BillingTypeBalance, "other-model", nil, 20, 2147483647)
	insert(start, private, service.BillingTypeSubscription, "other-model", nil, 9, 4)
	insert(end, work, service.BillingTypeBalance, "out-of-window", nil, 100, 5)

	first, second := int64(1), int64(2)
	for _, tc := range []struct {
		dimension usagestats.LeaderboardDimension
		limit     int64
		want      usagestats.LeaderboardResponse
	}{
		{usagestats.LeaderboardBalanceUsers, 1, usagestats.LeaderboardResponse{
			Items:           []usagestats.LeaderboardItem{{ActualCost: 20, Requests: 1, Tokens: 2147483656}},
			TotalActualCost: 24, TotalRequests: 3, TotalTokens: 2147483677, TotalItems: 2, MyRank: &second,
		}},
		{usagestats.LeaderboardSubscriptionUsers, 1, usagestats.LeaderboardResponse{
			Items:           []usagestats.LeaderboardItem{{ActualCost: 10, Requests: 1, Tokens: 12}},
			TotalActualCost: 19, TotalRequests: 2, TotalTokens: 25, TotalItems: 2, MyRank: &first,
		}},
		{usagestats.LeaderboardModels, 10, usagestats.LeaderboardResponse{
			Items: []usagestats.LeaderboardItem{
				{Name: "legacy", ActualCost: 11.5, Requests: 2, Tokens: 23},
				{Name: "requested", ActualCost: 2.5, Requests: 1, Tokens: 10},
			},
			TotalActualCost: 14, TotalRequests: 3, TotalTokens: 33, TotalItems: 2,
		}},
		{usagestats.LeaderboardAPIKeys, 10, usagestats.LeaderboardResponse{
			Items: []usagestats.LeaderboardItem{
				{Name: "Work", ActualCost: 12.5, Requests: 2, Tokens: 22},
				{Name: fmt.Sprintf("#%d", unnamed.ID), ActualCost: 1.5, Requests: 1, Tokens: 11},
			},
			TotalActualCost: 14, TotalRequests: 3, TotalTokens: 33, TotalItems: 2,
		}},
	} {
		t.Run(string(tc.dimension), func(t *testing.T) {
			got, err := repo.GetLeaderboard(ctx, start, end, tc.dimension, tc.limit, owner.ID)
			require.NoError(t, err)
			require.Equal(t, &tc.want, got)
		})
	}

	empty, err := repo.GetLeaderboard(ctx, start.AddDate(0, 0, -1), start, usagestats.LeaderboardBalanceUsers, 10, owner.ID)
	require.NoError(t, err)
	require.Equal(t, &usagestats.LeaderboardResponse{Items: []usagestats.LeaderboardItem{}}, empty)
}
