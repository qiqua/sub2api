package repository

import (
	"context"
	"fmt"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/usagestats"
	"github.com/Wei-Shaw/sub2api/internal/service"
)

func (r *usageLogRepository) GetLeaderboard(ctx context.Context, startTime, endTime time.Time, dimension usagestats.LeaderboardDimension, limit, currentUserID int64) (result *usagestats.LeaderboardResponse, err error) {
	var id, name, join, filter string
	myRank := "NULL::bigint"
	args := []any{startTime, endTime, currentUserID, limit}
	switch dimension {
	case usagestats.LeaderboardBalanceUsers, usagestats.LeaderboardSubscriptionUsers:
		id, name, filter = "u.user_id", "''::text", "u.billing_type = $5"
		billingType := service.BillingTypeBalance
		if dimension == usagestats.LeaderboardSubscriptionUsers {
			billingType = service.BillingTypeSubscription
		}
		args = append(args, billingType)
		myRank = "MAX(position) FILTER (WHERE id = $3) OVER ()"
	case usagestats.LeaderboardModels:
		id, filter = "0::bigint", "u.user_id = $3"
		name = resolveModelDimensionExpressionWithAlias(usagestats.ModelSourceRequested, "u") + ` COLLATE "C"`
	case usagestats.LeaderboardAPIKeys:
		id, filter = "k.id", "u.user_id = $3"
		join = "JOIN api_keys k ON k.id = u.api_key_id AND k.user_id = u.user_id"
		name = "COALESCE(NULLIF(TRIM(k.name), ''), '#' || k.id::text)"
	default:
		return nil, fmt.Errorf("unsupported leaderboard dimension %q", dimension)
	}

	query := fmt.Sprintf(`
WITH grouped AS (
    SELECT %s AS id, %s AS name, SUM(u.actual_cost) AS actual_cost, COUNT(*) AS requests,
           SUM(u.input_tokens::bigint + u.output_tokens + u.cache_creation_tokens + u.cache_read_tokens) AS tokens
    FROM usage_logs u %s
    WHERE u.created_at >= $1 AND u.created_at < $2 AND %s
    GROUP BY 1, 2
), ranked AS (
    SELECT *, ROW_NUMBER() OVER (ORDER BY actual_cost DESC, tokens DESC, id, name) AS position
    FROM grouped
)
SELECT name, actual_cost, requests, tokens,
       SUM(actual_cost) OVER (), SUM(requests) OVER (), SUM(tokens) OVER (), COUNT(*) OVER (), %s
FROM ranked
ORDER BY position
LIMIT $4`, id, name, join, filter, myRank)
	rows, err := r.sql.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer func() {
		if closeErr := rows.Close(); closeErr != nil && err == nil {
			result, err = nil, closeErr
		}
	}()

	result = &usagestats.LeaderboardResponse{Items: []usagestats.LeaderboardItem{}}
	for rows.Next() {
		var item usagestats.LeaderboardItem
		if err := rows.Scan(&item.Name, &item.ActualCost, &item.Requests, &item.Tokens,
			&result.TotalActualCost, &result.TotalRequests, &result.TotalTokens, &result.TotalItems, &result.MyRank); err != nil {
			return nil, err
		}
		result.Items = append(result.Items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return result, nil
}
