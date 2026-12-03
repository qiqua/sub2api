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

func admissionServices(t *testing.T) (*service.ConcurrencyService, *service.ConcurrencyService, *miniredis.Miniredis) {
	t.Helper()
	server := miniredis.RunT(t)
	newService := func() *service.ConcurrencyService {
		client := redis.NewClient(&redis.Options{Addr: server.Addr(), MaxRetries: -1})
		t.Cleanup(func() { _ = client.Close() })
		return service.NewConcurrencyService(NewConcurrencyCache(client, 1, 60))
	}
	return newService(), newService(), server
}

type admissionResult struct {
	lease *service.APIKeyAdmission
	err   error
}

func awaitAdmission(ctx context.Context, s *service.ConcurrencyService, limit int, timeout time.Duration) <-chan admissionResult {
	result := make(chan admissionResult, 1)
	go func() {
		lease, err := s.AcquireAPIKeyAdmission(ctx, 1, limit, 1, timeout)
		result <- admissionResult{lease, err}
	}()
	return result
}

func expectWaiting(t *testing.T, s *service.ConcurrencyService, n int) {
	t.Helper()
	require.Eventually(t, func() bool {
		counts, err := s.GetAPIKeyWaitingBatch(context.Background(), []int64{1, 2})
		return err == nil && counts[1] == n && counts[2] == 0
	}, 2*time.Second, 5*time.Millisecond)
}

func TestAPIKeyAdmissionAcrossClients(t *testing.T) {
	first, second, _ := admissionServices(t)
	ctx := context.Background()
	active, err := first.AcquireAPIKeyAdmission(ctx, 1, 1, 1, time.Second)
	require.NoError(t, err)
	t.Cleanup(active.Release)
	require.False(t, active.Waited())
	legacyRelease := second.TrackAPIKeySlot(active.Context(), 1)
	defer legacyRelease()
	counts, err := first.GetAPIKeyConcurrencyBatch(ctx, []int64{1})
	require.NoError(t, err)
	require.Equal(t, 1, counts[1])
	wait := awaitAdmission(ctx, second, 1, 5*time.Second)
	expectWaiting(t, first, 1)
	require.NoError(t, second.CleanupStaleProcessSlots(ctx))
	_, err = first.AcquireAPIKeyAdmission(ctx, 1, 1, 1, time.Second)
	require.ErrorIs(t, err, service.ErrAPIKeyQueueFull)
	_, err = second.AcquireAPIKeyAdmission(ctx, 1, 1, 0, time.Second)
	require.ErrorIs(t, err, service.ErrAPIKeyConcurrencyLimit)
	independent, err := first.AcquireAPIKeyAdmission(ctx, 2, 1, 0, time.Second)
	require.NoError(t, err)
	independent.Release()
	active.Release()
	res := <-wait
	require.NoError(t, res.err)
	defer res.lease.Release()
	require.True(t, res.lease.Waited())
	require.NoError(t, res.lease.RecheckLimit(ctx, 1))
	active.Release()
	_, err = first.AcquireAPIKeyAdmission(ctx, 1, 1, 0, time.Second)
	require.ErrorIs(t, err, service.ErrAPIKeyConcurrencyLimit)
	expectWaiting(t, second, 0)
}

func TestAPIKeyAdmissionWaitDeadlineAndCancellation(t *testing.T) {
	first, second, _ := admissionServices(t)
	ctx := context.Background()
	active, err := first.AcquireAPIKeyAdmission(ctx, 1, 1, 0, time.Second)
	require.NoError(t, err)
	defer active.Release()
	_, err = second.AcquireAPIKeyAdmission(ctx, 1, 1, 1, 30*time.Millisecond)
	require.ErrorIs(t, err, service.ErrAPIKeyQueueTimeout)
	expectWaiting(t, first, 0)
	client, cancel := context.WithCancel(ctx)
	wait := awaitAdmission(client, second, 1, time.Minute)
	expectWaiting(t, first, 1)
	cancel()
	require.ErrorIs(t, (<-wait).err, context.Canceled)
	expectWaiting(t, first, 0)
	deadline, stop := context.WithTimeout(ctx, 50*time.Millisecond)
	defer stop()
	require.ErrorIs(t, (<-awaitAdmission(deadline, second, 1, time.Minute)).err, context.DeadlineExceeded)
	expectWaiting(t, first, 0)
	counts, err := first.GetAPIKeyConcurrencyBatch(ctx, []int64{1})
	require.NoError(t, err)
	require.Equal(t, 1, counts[1])
}

func TestAPIKeyAdmissionRechecksLowerLimitAfterWaiting(t *testing.T) {
	first, second, _ := admissionServices(t)
	ctx := context.Background()
	one := first.TrackAPIKeySlot(ctx, 1)
	defer one()
	two, err := first.AcquireAPIKeyAdmission(ctx, 1, 2, 0, time.Second)
	require.NoError(t, err)
	defer two.Release()
	wait := awaitAdmission(ctx, second, 2, 5*time.Second)
	expectWaiting(t, first, 1)
	two.Release()
	res := <-wait
	require.NoError(t, res.err)
	defer res.lease.Release()
	require.ErrorIs(t, res.lease.RecheckLimit(res.lease.Context(), 1), service.ErrAPIKeyConcurrencyLimit)
	res.lease.Release()
	counts, err := first.GetAPIKeyConcurrencyBatch(ctx, []int64{1})
	require.NoError(t, err)
	require.Equal(t, 1, counts[1])
}

func TestAPIKeyAdmissionStorageFailureAndRecovery(t *testing.T) {
	first, second, server := admissionServices(t)
	ctx := context.Background()
	server.SetError("ERR injected outage")
	_, err := first.AcquireAPIKeyAdmission(ctx, 1, 1, 1, time.Second)
	require.ErrorIs(t, err, service.ErrAPIKeyAdmissionUnavailable)
	_, err = first.GetAPIKeyWaitingBatch(ctx, []int64{1})
	require.Error(t, err)
	statsOnly, err := first.AcquireAPIKeyAdmission(ctx, 1, 0, 1, time.Second)
	require.NoError(t, err)
	statsOnly.Release()
	server.SetError("")
	admitted, err := second.AcquireAPIKeyAdmission(ctx, 1, 1, 0, time.Second)
	require.NoError(t, err)
	admitted.Release()
	counts, err := first.GetAPIKeyConcurrencyBatch(ctx, []int64{1})
	require.NoError(t, err)
	require.Zero(t, counts[1])
}
