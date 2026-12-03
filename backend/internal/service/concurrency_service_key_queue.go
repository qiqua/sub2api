package service

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
)

var (
	ErrAPIKeyConcurrencyLimit     = errors.New("API key concurrency limit reached")
	ErrAPIKeyQueueFull            = errors.New("API key waiting queue full")
	ErrAPIKeyQueueTimeout         = errors.New("API key waiting queue timed out")
	ErrAPIKeyAdmissionUnavailable = errors.New("API key admission unavailable")
	ErrAPIKeyAdmissionLeaseLost   = fmt.Errorf("%w: lease lost", ErrAPIKeyAdmissionUnavailable)
)

const (
	apiKeyQueuePollInterval = 100 * time.Millisecond
	// Even the minimum configured regular slot TTL is one minute.
	apiKeyLeaseRefreshInterval = 15 * time.Second
)

type apiKeyAdmissionCache interface {
	// Try atomically returns 1 for a slot, 2 for a wait reservation, 0 when full,
	// or -1 when this request no longer owns its waiting reservation.
	TryAPIKeyAdmission(ctx context.Context, keyID int64, owner string, limit, maxWaiting int, waiting bool) (int, error)
	// Refresh returns 1 when owned, 0 when owned but above the current limit, -1 when lost.
	RefreshAPIKeyAdmission(ctx context.Context, keyID int64, owner string, limit int) (int, error)
	ReleaseAPIKeyAdmission(ctx context.Context, keyID int64, owner string) error
}

type apiKeyAdmissionContextKey struct{}

// APIKeyAdmission owns one logical request through downstream retries and failover.
// Propagate Context to downstream work and call Release on every exit.
// Waited requests must have their current authorization and limit rechecked first.
type APIKeyAdmission struct {
	ctx     context.Context
	cancel  context.CancelCauseFunc
	keyID   int64
	owner   string
	limited bool
	waited  bool
	cache   apiKeyAdmissionCache

	mu           sync.Mutex
	stopRefresh  chan struct{}
	statsRelease func()
	creatingLive bool
	transferred  bool
	released     bool
}

func (l *APIKeyAdmission) Context() context.Context { return l.ctx }
func (l *APIKeyAdmission) Waited() bool             { return l.waited }

func apiKeyAdmissionFromContext(ctx context.Context) *APIKeyAdmission {
	if ctx == nil {
		return nil
	}
	l, _ := ctx.Value(apiKeyAdmissionContextKey{}).(*APIKeyAdmission)
	return l
}

// WithoutAPIKeyAdmission starts a separate logical request on a derived context.
// Detaching its deadline or cancellation remains the caller's responsibility.
func WithoutAPIKeyAdmission(ctx context.Context) context.Context {
	return context.WithValue(ctx, apiKeyAdmissionContextKey{}, (*APIKeyAdmission)(nil))
}

// ReleaseAPIKeyAdmission completes submission before dispatching independent work.
func ReleaseAPIKeyAdmission(ctx context.Context) {
	apiKeyAdmissionFromContext(ctx).Release()
}

// AcquireAPIKeyAdmission reserves a distributed slot before account/user admission.
// A zero limit retains best-effort usage tracking without waiting on capacity.
func (s *ConcurrencyService) AcquireAPIKeyAdmission(ctx context.Context, keyID int64, limit, maxWaiting int, timeout time.Duration) (*APIKeyAdmission, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if limit < 0 || (limit > 0 && (keyID <= 0 || maxWaiting < 0 || timeout <= 0)) {
		return nil, fmt.Errorf("%w: invalid key admission parameters", ErrAPIKeyAdmissionUnavailable)
	}
	if apiKeyAdmissionFromContext(ctx) != nil {
		return nil, fmt.Errorf("%w: request already owns key admission", ErrAPIKeyAdmissionUnavailable)
	}
	l := &APIKeyAdmission{keyID: keyID, owner: generateRequestID(), limited: limit > 0}
	if limit == 0 {
		l.statsRelease = s.trackAPIKeySlot(ctx, keyID, l.owner)
	} else {
		if s != nil {
			l.cache, _ = s.cache.(apiKeyAdmissionCache)
		}
		if l.cache == nil {
			return nil, ErrAPIKeyAdmissionUnavailable
		}
		if err := l.acquire(ctx, limit, maxWaiting, timeout); err != nil {
			return nil, err
		}
		l.stopRefresh = make(chan struct{})
	}
	l.ctx, l.cancel = context.WithCancelCause(context.WithValue(ctx, apiKeyAdmissionContextKey{}, l))
	if err := l.ctx.Err(); err != nil {
		l.Release()
		return nil, err
	}
	if l.limited {
		go l.renew(l.stopRefresh)
	}
	return l, nil
}

func (l *APIKeyAdmission) acquire(parent context.Context, limit, maxWaiting int, timeout time.Duration) error {
	ctx := parent
	var poll *time.Ticker
	for {
		op, cancel := context.WithTimeout(ctx, apiKeySlotTrackTimeout)
		state, err := l.cache.TryAPIKeyAdmission(op, l.keyID, l.owner, limit, maxWaiting, l.waited)
		cancel()
		if err != nil || ctx.Err() != nil {
			// Redis may have committed the request even if its reply was lost.
			l.removeOwner()
			if parent.Err() != nil {
				return parent.Err()
			}
			if ctx.Err() != nil {
				return ErrAPIKeyQueueTimeout
			}
			return fmt.Errorf("%w: %w", ErrAPIKeyAdmissionUnavailable, err)
		}
		switch state {
		case 1:
			return nil
		case 0:
			if maxWaiting == 0 {
				return ErrAPIKeyConcurrencyLimit
			}
			return ErrAPIKeyQueueFull
		case 2:
			if !l.waited {
				l.waited = true
				var stop context.CancelFunc
				ctx, stop = context.WithTimeout(parent, timeout)
				defer stop()
				poll = time.NewTicker(apiKeyQueuePollInterval)
				defer poll.Stop()
			}
		default:
			l.removeOwner()
			return ErrAPIKeyAdmissionLeaseLost
		}
		select {
		case <-ctx.Done():
			l.removeOwner()
			if parent.Err() != nil {
				return parent.Err()
			}
			return ErrAPIKeyQueueTimeout
		case <-poll.C:
		}
	}
}

func (l *APIKeyAdmission) removeOwner() {
	ctx, cancel := context.WithTimeout(context.Background(), apiKeySlotTrackTimeout)
	defer cancel()
	if err := l.cache.ReleaseAPIKeyAdmission(ctx, l.keyID, l.owner); err != nil {
		logger.LegacyPrintf("service.concurrency", "release API key admission %d (request %s): %v", l.keyID, l.owner, err)
	}
}

func (l *APIKeyAdmission) renew(stop <-chan struct{}) {
	ticker := time.NewTicker(apiKeyLeaseRefreshInterval)
	defer ticker.Stop()
	for {
		select {
		case <-stop:
			return
		case <-l.ctx.Done():
			return
		case <-ticker.C:
			if err := l.RecheckLimit(l.ctx, 0); err != nil {
				return
			}
		}
	}
}

// RecheckLimit confirms ownership and current capacity in the same Redis operation.
// A denied waiter must release its reservation; existing in-flight work is unaffected.
func (l *APIKeyAdmission) RecheckLimit(ctx context.Context, currentLimit int) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if err := context.Cause(l.ctx); err != nil {
		return err
	}
	if l.released || l.transferred {
		return ErrAPIKeyAdmissionLeaseLost
	}
	if !l.limited {
		if currentLimit == 0 {
			return nil
		}
		return ErrAPIKeyAdmissionUnavailable
	}
	op, cancel := context.WithTimeout(ctx, apiKeySlotTrackTimeout)
	defer cancel()
	state, err := l.cache.RefreshAPIKeyAdmission(op, l.keyID, l.owner, currentLimit)
	if err == nil && state == 1 {
		return nil
	}
	if err == nil && state == 0 && currentLimit > 0 {
		return ErrAPIKeyConcurrencyLimit
	}
	if err != nil {
		logger.LegacyPrintf("service.concurrency", "refresh API key admission %d (request %s): %v", l.keyID, l.owner, err)
	}
	l.cancel(ErrAPIKeyAdmissionLeaseLost)
	return ErrAPIKeyAdmissionLeaseLost
}

// transfer serializes the Redis handoff with refresh/release. The new Live owner
// remains responsible for its lease after the HTTP request context is canceled.
func (l *APIKeyAdmission) transfer(fn func() error) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if err := context.Cause(l.ctx); err != nil {
		return err
	}
	if l.released || l.transferred {
		return ErrAPIKeyAdmissionLeaseLost
	}
	if err := fn(); err != nil {
		return err
	}
	l.transferred = true
	l.stopRenewal()
	return nil
}

func (l *APIKeyAdmission) stopRenewal() {
	if l.stopRefresh != nil {
		close(l.stopRefresh)
		l.stopRefresh = nil
	}
}

func (l *APIKeyAdmission) Release() {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.released {
		return
	}
	l.released = true
	l.cancel(nil)
	l.stopRenewal()
	if !l.transferred {
		if l.limited {
			l.removeOwner()
		} else {
			l.statsRelease()
		}
	}
}

func (s *ConcurrencyService) GetAPIKeyWaitingBatch(ctx context.Context, ids []int64) (map[int64]int, error) {
	if len(ids) == 0 {
		return map[int64]int{}, nil
	}
	if s == nil {
		return nil, ErrAPIKeyAdmissionUnavailable
	}
	cache, ok := s.cache.(interface {
		GetAPIKeyWaitingBatch(context.Context, []int64) (map[int64]int, error)
	})
	if !ok {
		return nil, ErrAPIKeyAdmissionUnavailable
	}
	op, cancel := context.WithTimeout(ctx, apiKeyConcurrencyFetchTimeout)
	defer cancel()
	return cache.GetAPIKeyWaitingBatch(op, ids)
}
