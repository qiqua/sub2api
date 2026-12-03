package handler

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/repository"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/alicebob/miniredis/v2"
	coderws "github.com/coder/websocket"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
)

func wsAdmissionCase(t *testing.T, limit int) (openAIResponsesWSUsageLogCase, *wsGroupPricingAPIKeyRepoStub) {
	t.Helper()
	srv := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: srv.Addr(), MaxRetries: -1})
	t.Cleanup(func() { _ = client.Close() })
	repo := newWSGroupPricingAPIKeyRepoStub(1)
	repo.apiKey.ConcurrencyLimit = limit
	return openAIResponsesWSUsageLogCase{
		apiKeyService: newWSGroupPricingAPIKeyService(repo), apiKeyCredential: wsGroupPricingKey,
		concurrency:  service.NewConcurrencyService(repository.NewConcurrencyCache(client, 1, 60)),
		firstPayload: wsGroupPricingFirst, secondPayload: wsGroupPricingSecond,
		queue: config.APIKeyQueueConfig{TimeoutSeconds: 2},
	}, repo
}

func wsExpectIdleKey(t *testing.T, svc *service.ConcurrencyService, id int64) {
	t.Helper()
	require.Eventually(t, func() bool {
		counts, err := svc.GetAPIKeyConcurrencyBatch(context.Background(), []int64{id})
		return err == nil && counts[id] == 0
	}, time.Second, 5*time.Millisecond)
}

func TestResponsesWebSocketKeyAdmissionReleasesWhileIdleAndReacquires(t *testing.T) {
	for _, mode := range []string{service.OpenAIWSIngressModePassthrough, service.OpenAIWSIngressModeCtxPool} {
		t.Run(mode, func(t *testing.T) {
			tc, repo := wsAdmissionCase(t, 1)
			keyID := repo.apiKey.ID
			tc.ingressMode = mode
			tc.observeUpstreamTurn = func(turn int) error {
				counts, err := tc.concurrency.GetAPIKeyConcurrencyBatch(context.Background(), []int64{keyID})
				if err == nil && counts[keyID] != 1 {
					return fmt.Errorf("turn %d forwarded with %d key slots", turn, counts[keyID])
				}
				return err
			}
			tc.afterFirstTerminal = func() { wsExpectIdleKey(t, tc.concurrency, keyID) }
			got := runOpenAIResponsesWebSocketUsageLogCase(t, tc)
			require.Len(t, got.logs, 2)
			require.Len(t, got.upstreamPayloads, 2)
			wsExpectIdleKey(t, tc.concurrency, keyID)
		})
	}
}

func TestResponsesWebSocketOriginallyUnlimitedKeyHonorsNewLimit(t *testing.T) {
	tc, repo := wsAdmissionCase(t, 0)
	keyID := repo.apiKey.ID
	tc.afterFirstTerminal = func() {
		wsExpectIdleKey(t, tc.concurrency, keyID)
		require.NoError(t, repo.adminUpdate(tc.apiKeyService, func(key *service.APIKey, _ *service.Group) { key.ConcurrencyLimit = 1 }))
		other, err := tc.concurrency.AcquireAPIKeyAdmission(context.Background(), keyID, 1, 0, time.Second)
		require.NoError(t, err)
		t.Cleanup(other.Release)
	}
	tc.secondTurnCloseExpected = true
	tc.closeStatus, tc.closeReason = coderws.StatusTryAgainLater, "capacity"
	runOpenAIResponsesWebSocketUsageLogCase(t, tc)
}

func TestResponsesWebSocketFailedUserSlotReleasesKey(t *testing.T) {
	tc, repo := wsAdmissionCase(t, 1)
	held, err := tc.concurrency.AcquireUserSlot(context.Background(), repo.apiKey.UserID, 1)
	require.NoError(t, err)
	require.True(t, held.Acquired)
	defer held.ReleaseFunc()
	tc.firstFrameCloseExpected = true
	tc.closeStatus, tc.closeReason = coderws.StatusTryAgainLater, "concurrent requests"
	runOpenAIResponsesWebSocketUsageLogCase(t, tc)
	wsExpectIdleKey(t, tc.concurrency, repo.apiKey.ID)
}

func TestResponsesWebSocketQueuedFollowupRechecksRevokedKey(t *testing.T) {
	tc, repo := wsAdmissionCase(t, 1)
	keyID := repo.apiKey.ID
	tc.queue.MaxWaiting = 1
	done := make(chan error, 1)
	tc.afterFirstTerminal = func() {
		wsExpectIdleKey(t, tc.concurrency, keyID)
		held, err := tc.concurrency.AcquireAPIKeyAdmission(context.Background(), keyID, 1, 0, time.Second)
		require.NoError(t, err)
		go func() {
			defer held.Release()
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			poll := time.NewTicker(5 * time.Millisecond)
			defer poll.Stop()
			for {
				select {
				case <-ctx.Done():
					done <- fmt.Errorf("follow-up never entered key queue: %w", ctx.Err())
					return
				case <-poll.C:
					counts, err := tc.concurrency.GetAPIKeyWaitingBatch(ctx, []int64{keyID})
					if err != nil {
						done <- err
						return
					}
					if counts[keyID] == 1 {
						done <- repo.adminUpdate(tc.apiKeyService, func(key *service.APIKey, _ *service.Group) { key.Status = service.StatusDisabled })
						return
					}
				}
			}
		}()
	}
	tc.secondTurnCloseExpected = true
	tc.closeStatus, tc.closeReason = coderws.StatusPolicyViolation, "access"
	runOpenAIResponsesWebSocketUsageLogCase(t, tc)
	require.NoError(t, <-done)
	wsExpectIdleKey(t, tc.concurrency, keyID)
}
