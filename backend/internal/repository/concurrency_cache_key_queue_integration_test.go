//go:build integration

package repository

import (
	"fmt"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
)

// Each pool represents a separate gateway process. Both see the same test keys.
func admissionTestClients(t *testing.T) (*concurrencyCache, *concurrencyCache) {
	t.Helper()
	prefix := prefixHook{prefix: fmt.Sprintf("it:%s:%d:", sanitizeRedisNamespace(t.Name()), time.Now().UnixNano())}
	newCache := func() *concurrencyCache {
		opts := *integrationRedis.Options()
		client := redis.NewClient(&opts)
		client.AddHook(prefix)
		t.Cleanup(func() { _ = client.Close() })
		cache, ok := NewConcurrencyCache(client, testSlotTTLMinutes, 900).(*concurrencyCache)
		require.True(t, ok)
		return cache
	}
	return newCache(), newCache()
}

func TestAPIKeyAdmissionConcurrentClients(t *testing.T) {
	first, second := admissionTestClients(t)
	ctx := t.Context()
	const id, attempts, limit, maxWaiting = 11, 24, 3, 4
	type outcome struct {
		owner string
		state int
		err   error
	}
	race := func(owners []string, waiting bool) map[int][]string {
		start := make(chan struct{})
		results := make(chan outcome, len(owners))
		for i, owner := range owners {
			cache := []*concurrencyCache{first, second}[i%2]
			go func() {
				<-start
				state, err := cache.TryAPIKeyAdmission(ctx, id, owner, limit, maxWaiting, waiting)
				results <- outcome{owner, state, err}
			}()
		}
		close(start)
		byState := make(map[int][]string)
		for range owners {
			result := <-results
			require.NoError(t, result.err)
			byState[result.state] = append(byState[result.state], result.owner)
		}
		return byState
	}

	owners := make([]string, attempts)
	for i := range owners {
		owners[i] = fmt.Sprintf("request-%d", i)
	}
	states := race(owners, false)
	require.Len(t, states[1], limit)
	require.Len(t, states[2], maxWaiting)
	require.Len(t, states[0], attempts-limit-maxWaiting)
	active, err := second.GetAPIKeyConcurrencyBatch(ctx, []int64{id})
	require.NoError(t, err)
	require.Equal(t, limit, active[id])
	waiting, err := second.GetAPIKeyWaitingBatch(ctx, []int64{id})
	require.NoError(t, err)
	require.Equal(t, maxWaiting, waiting[id])

	// A single vacancy can promote exactly one waiter across both processes.
	require.NoError(t, first.ReleaseAPIKeyAdmission(ctx, id, states[1][0]))
	promoted := race(states[2], true)
	require.Len(t, promoted[1], 1)
	require.Len(t, promoted[2], maxWaiting-1)
	waiting, err = first.GetAPIKeyWaitingBatch(ctx, []int64{id})
	require.NoError(t, err)
	require.Equal(t, maxWaiting-1, waiting[id])
}

func TestAPIKeyAdmissionRetryAndRelease(t *testing.T) {
	first, second := admissionTestClients(t)
	ctx := t.Context()
	const id = 12
	try := func(cache *concurrencyCache, owner string, waiting bool, want int) {
		t.Helper()
		got, err := cache.TryAPIKeyAdmission(ctx, id, owner, 1, 1, waiting)
		require.NoError(t, err)
		require.Equal(t, want, got)
	}
	try(first, "running", false, 1)
	try(second, "running", false, 1) // lost acquire reply
	try(first, "cancelled", false, 2)
	try(second, "cancelled", false, 2) // lost enqueue reply, queue already full
	try(first, "blocked", false, 0)
	require.NoError(t, second.ReleaseAPIKeyAdmission(ctx, id, "cancelled"))
	try(first, "next", false, 2)
	require.NoError(t, first.ReleaseAPIKeyAdmission(ctx, id, "cancelled"))
	require.NoError(t, first.ReleaseAPIKeyAdmission(ctx, id, "running"))
	try(first, "cancelled", true, -1) // capacity is free but the waiter was removed
	try(second, "next", true, 1)
	try(first, "next", true, 1) // lost promotion reply
	active, err := first.GetAPIKeyConcurrencyBatch(ctx, []int64{id})
	require.NoError(t, err)
	require.Equal(t, 1, active[id])
	waiting, err := second.GetAPIKeyWaitingBatch(ctx, []int64{id})
	require.NoError(t, err)
	require.Equal(t, 0, waiting[id])
	require.NoError(t, second.ReleaseAPIKeyAdmission(ctx, id, "next"))
	state, err := first.RefreshAPIKeyAdmission(ctx, id, "next", 0)
	require.NoError(t, err)
	require.Equal(t, -1, state)
}

func TestAPIKeyAdmissionLegacyAndLiveOccupancy(t *testing.T) {
	first, second := admissionTestClients(t)
	ctx := t.Context()
	const id = 13
	require.NoError(t, first.TrackAPIKeySlot(ctx, id, "legacy"))
	ok, err := first.AcquireLiveLease(ctx, 71, 1, 81, 1, id, "live", false)
	require.NoError(t, err)
	require.True(t, ok)
	try := func(limit int, want int) {
		t.Helper()
		state, err := second.TryAPIKeyAdmission(ctx, id, "limited", limit, 0, false)
		require.NoError(t, err)
		require.Equal(t, want, state)
	}
	try(2, 0)
	try(3, 1)
	active, err := first.GetAPIKeyConcurrencyBatch(ctx, []int64{id})
	require.NoError(t, err)
	require.Equal(t, 3, active[id])
	refresh := func(limit, want int) {
		t.Helper()
		state, err := second.RefreshAPIKeyAdmission(ctx, id, "limited", limit)
		require.NoError(t, err)
		require.Equal(t, want, state)
	}
	now, err := first.redisUnixSeconds(ctx)
	require.NoError(t, err)
	age := func(key, owner string, seconds int64) {
		t.Helper()
		require.NoError(t, first.rdb.ZAdd(ctx, key, redis.Z{Score: float64(now - seconds), Member: owner}).Err())
	}
	// A regular owner older than a Live lease still consumes a regular slot.
	age(apiKeySlotKey(id), "legacy", 70)
	age(apiKeySlotKey(id), "limited", 70)
	refresh(2, 0)
	score, err := first.rdb.ZScore(ctx, apiKeySlotKey(id), "limited").Result()
	require.NoError(t, err)
	require.GreaterOrEqual(t, score, float64(now), "an over-limit owner still renews")
	ttl, err := first.rdb.TTL(ctx, apiKeySlotKey(id)).Result()
	require.NoError(t, err)
	assertTTLWithin(t, ttl, testSlotTTL-time.Second*5, testSlotTTL)
	refresh(0, 1)
	refresh(3, 1)
	age(liveAPIKeySlotKey(id), "live", 60)
	refresh(2, 1)
	state, err := first.TryAPIKeyAdmission(ctx, id, "extra", 2, 0, false)
	require.NoError(t, err)
	require.Equal(t, 0, state)
	age(apiKeySlotKey(id), "limited", int64(first.slotTTLSeconds))
	refresh(0, -1)
	state, err = first.TryAPIKeyAdmission(ctx, id, "replacement", 2, 0, false)
	require.NoError(t, err)
	require.Equal(t, 1, state)
	refresh(2, -1)
}

func TestAPIKeyAdmissionWaiterExpiryAndBatch(t *testing.T) {
	first, second := admissionTestClients(t)
	ctx := t.Context()
	try := func(id int64, owner string, waiting bool, want int) {
		t.Helper()
		got, err := first.TryAPIKeyAdmission(ctx, id, owner, 1, 3, waiting)
		require.NoError(t, err)
		require.Equal(t, want, got)
	}
	const id, other = 14, 15
	try(id, "running", false, 1)
	try(id, "healthy", false, 2)
	try(id, "expired", false, 2)
	try(id, "crashed", false, 2)
	try(other, "running", false, 1)
	try(other, "expired", false, 2)

	key := apiKeyWaitingKey(id)
	now, err := second.redisUnixSeconds(ctx)
	require.NoError(t, err)
	require.NoError(t, second.rdb.ZAdd(ctx, key, redis.Z{Score: float64(now - 5), Member: "healthy"}).Err())
	require.NoError(t, second.rdb.Expire(ctx, key, 5*time.Second).Err())
	try(id, "healthy", true, 2)
	score, err := second.rdb.ZScore(ctx, key, "healthy").Result()
	require.NoError(t, err)
	require.GreaterOrEqual(t, score, float64(now))
	ttl, err := second.rdb.TTL(ctx, key).Result()
	require.NoError(t, err)
	assertTTLWithin(t, ttl, (apiKeyWaiterTTLSeconds-3)*time.Second, apiKeyWaiterTTLSeconds*time.Second)

	stale := float64(now - apiKeyWaiterTTLSeconds)
	require.NoError(t, second.rdb.ZAdd(ctx, key, redis.Z{Score: stale, Member: "crashed"}).Err())
	counts, err := second.GetAPIKeyWaitingBatch(ctx, []int64{id, other, 99, id})
	require.NoError(t, err)
	require.Equal(t, map[int64]int{id: 2, other: 1, 99: 0}, counts)
	empty, err := second.GetAPIKeyWaitingBatch(ctx, nil)
	require.NoError(t, err)
	require.Equal(t, map[int64]int{}, empty)

	// The retry must detect expiry even without an intervening count read.
	require.NoError(t, second.rdb.ZAdd(ctx, key, redis.Z{Score: stale, Member: "expired"}).Err())
	require.NoError(t, second.ReleaseAPIKeyAdmission(ctx, id, "running"))
	try(id, "expired", true, -1)
	try(id, "healthy", true, 1)
	counts, err = second.GetAPIKeyWaitingBatch(ctx, []int64{id, other})
	require.NoError(t, err)
	require.Equal(t, map[int64]int{id: 0, other: 1}, counts)
}
