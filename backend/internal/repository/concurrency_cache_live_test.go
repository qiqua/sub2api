package repository

import (
	"context"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
)

func TestLiveLeaseReplacesRegularSlotsAndCountsTowardLimits(t *testing.T) {
	redisServer := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: redisServer.Addr()})
	regular := NewConcurrencyCache(client, 15, 900)
	live, ok := regular.(service.LiveConcurrencyCache)
	require.True(t, ok)
	ctx := context.Background()

	accountAcquired, err := regular.AcquireAccountSlot(ctx, 10, 1, "regular-account")
	require.NoError(t, err)
	require.True(t, accountAcquired)
	userAcquired, err := regular.AcquireUserSlot(ctx, 20, 1, "regular-user")
	require.NoError(t, err)
	require.True(t, userAcquired)

	acquired, err := live.AcquireLiveLease(ctx, 10, 1, 20, 1, 30, "live-lease", true)
	require.NoError(t, err)
	require.True(t, acquired)
	require.NoError(t, regular.ReleaseAccountSlot(ctx, 10, "regular-account"))
	require.NoError(t, regular.ReleaseUserSlot(ctx, 20, "regular-user"))

	accountCount, err := regular.GetAccountConcurrency(ctx, 10)
	require.NoError(t, err)
	require.Equal(t, 1, accountCount)
	userCount, err := regular.GetUserConcurrency(ctx, 20)
	require.NoError(t, err)
	require.Equal(t, 1, userCount)
	accountAcquired, err = regular.AcquireAccountSlot(ctx, 10, 1, "ordinary-blocked")
	require.NoError(t, err)
	require.False(t, accountAcquired)

	refreshed, err := live.RefreshLiveLease(ctx, 10, 20, 30, "live-lease")
	require.NoError(t, err)
	require.True(t, refreshed)
	require.NoError(t, live.ReleaseLiveLease(ctx, 10, 20, 30, "live-lease"))
	accountAcquired, err = regular.AcquireAccountSlot(ctx, 10, 1, "ordinary-allowed")
	require.NoError(t, err)
	require.True(t, accountAcquired)
}

func TestLiveLeaseExpiresWithoutRefresh(t *testing.T) {
	redisServer := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: redisServer.Addr()})
	regular := NewConcurrencyCache(client, 15, 900)
	live, ok := regular.(service.LiveConcurrencyCache)
	require.True(t, ok)
	ctx := context.Background()

	acquired, err := live.AcquireLiveLease(ctx, 10, 1, 20, 1, 30, "expired-live", false)
	require.NoError(t, err)
	require.True(t, acquired)

	redisServer.FastForward(61 * time.Second)
	acquired, err = regular.AcquireAccountSlot(ctx, 10, 1, "ordinary-after-expiry")
	require.NoError(t, err)
	require.True(t, acquired)
	refreshed, err := live.RefreshLiveLease(ctx, 10, 20, 30, "expired-live")
	require.NoError(t, err)
	require.False(t, refreshed)
}

func TestLiveTransferRequiresFreshReservationAndRegularOwner(t *testing.T) {
	ctx := context.Background()
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	t.Cleanup(func() { _ = client.Close() })
	regular, concrete := NewConcurrencyCache(client, 1, 60).(*concurrencyCache)
	require.True(t, concrete)
	now := time.Unix(1700000000, 0)
	server.SetTime(now)
	require.NoError(t, regular.TrackAPIKeySlot(ctx, 30, "mine"))
	require.NoError(t, regular.TrackAPIKeySlot(ctx, 30, "other"))
	reserve := func(id string) {
		t.Helper()
		ok, err := regular.AcquireLiveLease(ctx, 10, 5, 20, 5, 0, id, false)
		require.NoError(t, err)
		require.True(t, ok)
	}
	transfer := func(id, owner string, limited bool, want bool) {
		t.Helper()
		ok, err := regular.TransferLiveLease(ctx, 10, 20, 30, id, owner, limited)
		require.NoError(t, err)
		require.Equal(t, want, ok)
	}
	reserve("first")
	transfer("first", "absent", true, false)
	transfer("first", "mine", true, true)
	transfer("first", "other", true, false)
	counts, err := regular.GetAPIKeyConcurrencyBatch(ctx, []int64{30})
	require.NoError(t, err)
	require.Equal(t, 2, counts[30])
	require.Equal(t, []string{"other"}, client.ZRange(ctx, apiKeySlotKey(30), 0, -1).Val())
	reserve("stale")
	server.SetTime(now.Add(time.Minute)) // Keep the keys, expire individual member scores.
	transfer("stale", "untracked", false, false)
	reserve("fresh")
	transfer("fresh", "other", true, false)
	transfer("fresh", "untracked", false, true)
	ok, err := regular.RefreshLiveLease(ctx, 10, 20, 30, "first")
	require.NoError(t, err)
	require.False(t, ok)
}
