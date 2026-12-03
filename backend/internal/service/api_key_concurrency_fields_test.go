//go:build unit

package service

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	"github.com/stretchr/testify/require"
)

func TestAPIKeyConcurrencyLimitSnapshot(t *testing.T) {
	svc := &APIKeyService{}
	for _, limit := range []int{0, 37} {
		key := &APIKey{ID: 7, Key: "sk-cache", User: &User{ID: 2}, ConcurrencyLimit: limit}
		payload, err := json.Marshal(svc.snapshotFromAPIKey(context.Background(), key))
		require.NoError(t, err)
		var snapshot APIKeyAuthSnapshot
		require.NoError(t, json.Unmarshal(payload, &snapshot))
		got, used, err := svc.applyAuthCacheEntry(key.Key, &APIKeyAuthCacheEntry{Snapshot: &snapshot})
		require.NoError(t, err)
		require.True(t, used)
		require.Equal(t, limit, got.ConcurrencyLimit)
	}
	var legacy APIKeyAuthCacheEntry
	require.NoError(t, json.Unmarshal([]byte(`{"snapshot":{"version":28,"api_key_id":7}}`), &legacy))
	_, used, err := svc.applyAuthCacheEntry("sk-cache", &legacy)
	require.NoError(t, err)
	require.False(t, used, "a snapshot without the limit must trigger a fresh lookup")
}

type keyUpdateEventCache struct {
	apiKeyCacheStub
	published []string
}

func (c *keyUpdateEventCache) PublishAuthCacheInvalidation(_ context.Context, key string) error {
	c.published = append(c.published, key)
	return nil
}

func TestAPIKeyUpdatingConcurrencyLimitInvalidatesAuth(t *testing.T) {
	for _, limit := range []int{0, 7} {
		svc, repo := newUpdateFieldsAPIKeyService(&APIKey{ID: 1, UserID: 2, Key: "sk-cached", ConcurrencyLimit: 4})
		cache := &keyUpdateEventCache{}
		svc.cache = cache
		got, err := svc.Update(context.Background(), 1, 2, UpdateAPIKeyRequest{ConcurrencyLimit: &limit})
		require.NoError(t, err)
		require.Equal(t, limit, got.ConcurrencyLimit)
		require.Equal(t, []APIKeyUpdateFields{{ConcurrencyLimit: true}}, repo.updateFields)
		require.Equal(t, []string{svc.authCacheKey("sk-cached")}, cache.deleteAuthKeys)
		require.Equal(t, cache.deleteAuthKeys, cache.published)
	}
}

type keyListStatsCache struct {
	stubConcurrencyCacheForTest
	waiting   map[int64]int
	requested [][]int64
	err       error
}

func (c *keyListStatsCache) GetAPIKeyWaitingBatch(_ context.Context, ids []int64) (map[int64]int, error) {
	c.requested = append(c.requested, ids)
	return c.waiting, c.err
}

func TestAPIKeyWaitingCountsOnlyReadForListedPage(t *testing.T) {
	cache := &keyListStatsCache{
		stubConcurrencyCacheForTest: stubConcurrencyCacheForTest{apiKeyConcurrency: map[int64]int{1: 2, 2: 4}},
		waiting:                     map[int64]int{1: 0, 2: 3},
	}
	repo := &apiKeyRepoStub{allowListAllByUserID: true, listAllByUserIDKeys: []APIKey{{ID: 1, UserID: 7}, {ID: 2, UserID: 7}}}
	svc := &APIKeyService{apiKeyRepo: repo, concurrencyService: NewConcurrencyService(cache)}
	page := pagination.PaginationParams{Page: 1, PageSize: 1, SortBy: "current_concurrency", SortOrder: "desc"}
	keys, _, err := svc.List(context.Background(), 7, page, APIKeyListFilters{})
	require.NoError(t, err)
	require.Len(t, keys, 1)
	require.Equal(t, 4, keys[0].CurrentConcurrency)
	require.NotNil(t, keys[0].WaitingCount)
	require.Equal(t, 3, *keys[0].WaitingCount)
	require.Equal(t, [][]int64{{2}}, cache.requested)

	cache.err = errors.New("stats unavailable")
	keys, _, err = svc.List(context.Background(), 7, page, APIKeyListFilters{})
	require.NoError(t, err)
	require.Equal(t, 4, keys[0].CurrentConcurrency)
	require.Nil(t, keys[0].WaitingCount)
}
