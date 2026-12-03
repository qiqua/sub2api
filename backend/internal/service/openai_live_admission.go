package service

import (
	"context"
	"fmt"
	"time"

	coderws "github.com/coder/websocket"
)

// Only one Live creation may use a given regular slot, including while the
// upstream request is pending. Failed attempts leave ownership with the caller.
func (l *APIKeyAdmission) beginLiveCreate(keyID int64) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.keyID != keyID || keyID <= 0 {
		return ErrLiveIdentityMismatch
	}
	if err := context.Cause(l.ctx); err != nil {
		return err
	}
	if l.released || l.transferred || l.creatingLive {
		return ErrAPIKeyAdmissionLeaseLost
	}
	l.creatingLive = true
	return nil
}

func (l *APIKeyAdmission) endLiveCreate() {
	l.mu.Lock()
	l.creatingLive = false
	l.mu.Unlock()
}

func transferAPIKeyAdmission(ctx context.Context, cache LiveConcurrencyCache, l *APIKeyAdmission, record *LiveCallRecord) error {
	return l.transfer(func() error {
		op, cancel := context.WithTimeout(ctx, liveRedisOperationTimeout)
		defer cancel()
		ok, err := cache.TransferLiveLease(op, record.AccountID, record.UserID, record.APIKeyID, record.LeaseID, l.owner, l.limited)
		if err != nil {
			return fmt.Errorf("%w: transfer Live lease: %w", ErrAPIKeyAdmissionUnavailable, err)
		}
		if !ok {
			return ErrAPIKeyAdmissionLeaseLost
		}
		return nil
	})
}

// Keep reservations alive through slow creates, controller dials, and reconnects.
// Refresh confirms all owned members and cannot recreate a transferred or closed lease.
func (s *OpenAIGatewayService) maintainLiveLease(parent context.Context, record *LiveCallRecord) (context.Context, func()) {
	ctx, cancel := context.WithCancelCause(parent)
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(liveLeaseRefreshInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if !s.refreshLiveLease(record) {
					cancel(ErrLiveUnavailable)
					return
				}
			}
		}
	}()
	return ctx, func() { cancel(nil); <-done }
}

func closeLiveSession(upstream liveFrameConn) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = upstream.WriteFrame(ctx, coderws.MessageText, []byte(`{"type":"session.close"}`))
}

// The upstream already accepted the call. Try to end its media session before
// releasing local capacity when persisting the call or taking ownership failed.
func (s *OpenAIGatewayService) closeCreatedLiveCall(record *LiveCallRecord) {
	ctx, cancel := context.WithTimeout(context.Background(), liveRedisOperationTimeout)
	defer cancel()
	if conn, err := s.dialLiveSideband(ctx, record); err == nil {
		closeLiveSession(conn)
		_ = conn.Close()
	}
}
