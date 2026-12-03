package repository

import (
	"context"
	"fmt"
	"strconv"

	"github.com/redis/go-redis/v9"
)

// A waiter renews on each poll. A crashed waiter frees its place even when
// other waiters keep the Redis key alive.
const apiKeyWaiterTTLSeconds = 15

func apiKeyWaitingKey(id int64) string {
	return "concurrency:api_key_waiting:" + strconv.FormatInt(id, 10)
}

// Both scripts must check ownership and capacity against the same Redis time.
const apiKeyAdmissionLua = `
	redis.replicate_commands()
	local regular, live = KEYS[1], KEYS[2]
	local owner, limit = ARGV[1], tonumber(ARGV[2])
	local slotTTL, liveTTL = tonumber(ARGV[3]), tonumber(ARGV[4])
	local now = tonumber(redis.call('TIME')[1])
	redis.call('ZREMRANGEBYSCORE', regular, '-inf', now - slotTTL)
	redis.call('ZREMRANGEBYSCORE', live, '-inf', now - liveTTL)
	local function touch(key, ttl)
		redis.call('ZADD', key, now, owner)
		redis.call('EXPIRE', key, ttl)
	end
	local function activeCount()
		return redis.call('ZCARD', regular) + redis.call('ZCARD', live)
	end
`

var tryAPIKeyAdmissionScript = redis.NewScript(apiKeyAdmissionLua + `
	local queue = KEYS[3]
	local waitTTL, maxWaiting = tonumber(ARGV[5]), tonumber(ARGV[6])
	redis.call('ZREMRANGEBYSCORE', queue, '-inf', now - waitTTL)

	-- A reply can be lost after an acquire or promotion. The active owner
	-- wins even when the caller still believes it is waiting.
	if redis.call('ZSCORE', regular, owner) then
		touch(regular, slotTTL)
		return 1
	end
	local enqueued = redis.call('ZSCORE', queue, owner)
	if ARGV[7] == '1' and not enqueued then return -1 end
	if limit == 0 or activeCount() < limit then
		if enqueued then redis.call('ZREM', queue, owner) end
		touch(regular, slotTTL)
		return 1
	end
	if enqueued or redis.call('ZCARD', queue) < maxWaiting then
		touch(queue, waitTTL)
		return 2
	end
	return 0
`)

var refreshAPIKeyAdmissionScript = redis.NewScript(apiKeyAdmissionLua + `
	if not redis.call('ZSCORE', regular, owner) then return -1 end
	touch(regular, slotTTL)
	if limit == 0 or activeCount() <= limit then return 1 end
	return 0
`)

// TryAPIKeyAdmission returns 1 for an active owner, 2 for a waiting owner,
// 0 when full, and -1 when a caller polling an existing waiter lost ownership.
func (c *concurrencyCache) TryAPIKeyAdmission(ctx context.Context, id int64, owner string, limit, maxWaiting int, waiting bool) (int, error) {
	return tryAPIKeyAdmissionScript.Run(ctx, c.rdb,
		[]string{apiKeySlotKey(id), liveAPIKeySlotKey(id), apiKeyWaitingKey(id)},
		owner, limit, c.slotTTLSeconds, liveLeaseTTLSeconds, apiKeyWaiterTTLSeconds, maxWaiting, waiting,
	).Int()
}

// RefreshAPIKeyAdmission renews an existing owner even after a limit decrease.
// It returns 0 if current occupancy exceeds the limit, and -1 if ownership expired.
func (c *concurrencyCache) RefreshAPIKeyAdmission(ctx context.Context, id int64, owner string, limit int) (int, error) {
	return refreshAPIKeyAdmissionScript.Run(ctx, c.rdb,
		[]string{apiKeySlotKey(id), liveAPIKeySlotKey(id)},
		owner, limit, c.slotTTLSeconds, liveLeaseTTLSeconds,
	).Int()
}

func (c *concurrencyCache) ReleaseAPIKeyAdmission(ctx context.Context, id int64, owner string) error {
	pipe := c.rdb.TxPipeline()
	pipe.ZRem(ctx, apiKeySlotKey(id), owner)
	pipe.ZRem(ctx, apiKeyWaitingKey(id), owner)
	_, err := pipe.Exec(ctx)
	return err
}

func (c *concurrencyCache) GetAPIKeyWaitingBatch(ctx context.Context, ids []int64) (map[int64]int, error) {
	counts := make(map[int64]int, len(ids))
	if len(ids) == 0 {
		return counts, nil
	}
	now, err := c.redisUnixSeconds(ctx)
	if err != nil {
		return nil, err
	}
	cutoff := strconv.FormatInt(now-apiKeyWaiterTTLSeconds, 10)
	pipe := c.rdb.Pipeline()
	cmds := make([]*redis.IntCmd, len(ids))
	for i, id := range ids {
		key := apiKeyWaitingKey(id)
		pipe.ZRemRangeByScore(ctx, key, "-inf", cutoff)
		cmds[i] = pipe.ZCard(ctx, key)
	}
	if _, err := pipe.Exec(ctx); err != nil {
		return nil, fmt.Errorf("count API key waiters: %w", err)
	}
	for i, cmd := range cmds {
		counts[ids[i]] = int(cmd.Val())
	}
	return counts, nil
}
