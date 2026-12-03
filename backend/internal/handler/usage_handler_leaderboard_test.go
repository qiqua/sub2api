package handler

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/usagestats"
	middleware2 "github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type leaderboardSettingsStub struct {
	service.SettingRepository
	value string
	err   error
}

func (s leaderboardSettingsStub) GetValue(_ context.Context, key string) (string, error) {
	if key != service.SettingKeyChannelMonitorHideUserRanking {
		return "", errors.New("unknown setting")
	}
	return s.value, s.err
}

type leaderboardUsageStub struct {
	service.UsageLogRepository
	start, end time.Time
	dimension  usagestats.LeaderboardDimension
	owner      int64
	limit      int64
}

func (s *leaderboardUsageStub) GetLeaderboard(_ context.Context, start, end time.Time, dimension usagestats.LeaderboardDimension, limit, owner int64) (*usagestats.LeaderboardResponse, error) {
	s.start, s.end, s.dimension, s.owner, s.limit = start, end, dimension, owner, limit
	return &usagestats.LeaderboardResponse{
		Items:           []usagestats.LeaderboardItem{{Name: "Work", ActualCost: 2.5, Requests: 2, Tokens: 9}},
		TotalActualCost: 2.5, TotalRequests: 2, TotalTokens: 9, TotalItems: 1,
	}, nil
}

func requestLeaderboard(query string, userID int64, repo *leaderboardUsageStub, settings *service.SettingService) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/usage/leaderboard?"+query, nil)
	if userID > 0 {
		c.Set(string(middleware2.ContextKeyUser), middleware2.AuthSubject{UserID: userID})
	}
	h := NewUsageHandler(service.NewUsageService(repo, nil, nil, nil), nil, nil, settings, nil)
	h.Leaderboard(c)
	return w
}

func TestLeaderboardPeriodIncludesTodayAcrossDST(t *testing.T) {
	loc, err := time.LoadLocation("America/New_York")
	require.NoError(t, err)
	now := time.Date(2025, 3, 9, 23, 15, 0, 0, loc)
	for _, tc := range []struct{ period, startUTC string }{
		{"today", "2025-03-09T05:00:00Z"},
		{"week", "2025-03-03T05:00:00Z"},
		{"month", "2025-02-08T05:00:00Z"},
	} {
		t.Run(tc.period, func(t *testing.T) {
			start, end, ok := leaderboardPeriod(tc.period, now)
			require.True(t, ok)
			require.Equal(t, tc.startUTC, start.UTC().Format(time.RFC3339))
			require.Equal(t, "2025-03-10T04:00:00Z", end.UTC().Format(time.RFC3339))
		})
	}
}

func TestLeaderboardTodayAtMidnightTransition(t *testing.T) {
	for _, tc := range []struct{ zone, day, start, end string }{
		{"America/Sao_Paulo", "2018-11-04", "2018-11-04T03:00:00Z", "2018-11-05T02:00:00Z"},
		{"America/Havana", "2024-11-03", "2024-11-03T04:00:00Z", "2024-11-04T05:00:00Z"},
	} {
		t.Run(tc.zone, func(t *testing.T) {
			loc, err := time.LoadLocation(tc.zone)
			require.NoError(t, err)
			now, err := time.ParseInLocation(time.DateTime, tc.day+" 12:00:00", loc)
			require.NoError(t, err)
			start, end, ok := leaderboardPeriod("today", now)
			require.True(t, ok)
			require.Equal(t, tc.start, start.UTC().Format(time.RFC3339))
			require.Equal(t, tc.end, end.UTC().Format(time.RFC3339))
		})
	}
}

func TestLeaderboardRejectsInvalidQuery(t *testing.T) {
	for _, query := range []string{
		"period=year", "period=", "timezone=Nowhere/Invalid", "timezone=", "dimension=accounts",
		"limit=-1", "limit=0", "limit=51", "limit=all", "limit=", "start_date=1999-01-01", "end_date=2100-01-01",
	} {
		t.Run(query, func(t *testing.T) {
			repo := &leaderboardUsageStub{}
			w := requestLeaderboard(query, 17, repo, nil)
			require.Equal(t, http.StatusBadRequest, w.Code)
			require.Zero(t, repo.owner)
		})
	}
	w := requestLeaderboard("dimension=models", 0, &leaderboardUsageStub{}, nil)
	require.Equal(t, http.StatusUnauthorized, w.Code)
}

func TestLeaderboardSiteRankingVisibility(t *testing.T) {
	for _, tc := range []struct {
		name     string
		settings *service.SettingService
		status   int
	}{
		{"visible", service.NewSettingService(leaderboardSettingsStub{value: "false"}, nil), http.StatusOK},
		{"hidden", service.NewSettingService(leaderboardSettingsStub{value: "on"}, nil), http.StatusForbidden},
		{"unavailable", nil, http.StatusServiceUnavailable},
		{"read error", service.NewSettingService(leaderboardSettingsStub{err: errors.New("unavailable")}, nil), http.StatusServiceUnavailable},
		{"malformed", service.NewSettingService(leaderboardSettingsStub{value: "unrecognized"}, nil), http.StatusServiceUnavailable},
	} {
		for _, dimension := range []string{"balance_users", "subscription_users"} {
			t.Run(tc.name+"/"+dimension, func(t *testing.T) {
				repo := &leaderboardUsageStub{}
				w := requestLeaderboard("dimension="+dimension, 17, repo, tc.settings)
				require.Equal(t, tc.status, w.Code)
				if tc.status != http.StatusOK {
					require.Zero(t, repo.owner)
					require.NotContains(t, w.Body.String(), "items")
				} else {
					var envelope struct {
						Data struct{ Items []json.RawMessage }
					}
					require.NoError(t, json.Unmarshal(w.Body.Bytes(), &envelope))
					require.Len(t, envelope.Data.Items, 1)
					require.JSONEq(t, `{"name":"","actual_cost":2.5,"requests":2,"tokens":9}`, string(envelope.Data.Items[0]))
				}
			})
		}
	}
}

func TestLeaderboardPersonalResponse(t *testing.T) {
	loc, err := time.LoadLocation("Asia/Tokyo")
	require.NoError(t, err)
	for _, dimension := range []string{"api_keys", "models"} {
		t.Run(dimension, func(t *testing.T) {
			repo := &leaderboardUsageStub{}
			before := time.Now().In(loc).Format(time.DateOnly)
			w := requestLeaderboard("period=today&timezone=Asia/Tokyo&limit=3&user_id=99&dimension="+dimension, 17, repo, nil)
			after := time.Now().In(loc).Format(time.DateOnly)
			require.Equal(t, http.StatusOK, w.Code)
			require.Equal(t, int64(17), repo.owner)
			require.Equal(t, int64(3), repo.limit)
			require.Equal(t, dimension, string(repo.dimension))
			require.Equal(t, loc.String(), repo.start.Location().String())
			day := repo.start.Format(time.DateOnly)
			require.Contains(t, []string{before, after}, day)
			require.Equal(t, "00:00:00", repo.start.Format(time.TimeOnly))
			require.True(t, repo.start.AddDate(0, 0, 1).Equal(repo.end))
			var envelope struct{ Data json.RawMessage }
			require.NoError(t, json.Unmarshal(w.Body.Bytes(), &envelope))
			require.JSONEq(t, fmt.Sprintf(`{"items":[{"name":"Work","actual_cost":2.5,"requests":2,"tokens":9}],
				"total_actual_cost":2.5,"total_requests":2,"total_tokens":9,"total_items":1,"my_rank":null,
				"start_date":%q,"end_date":%q}`, day, day), string(envelope.Data))
		})
	}
}
