package service

import (
	"context"
	"errors"
	"io"
	"sync"
	"sync/atomic"
)

// BPSExit owns one reservation shared by every part of a logical request.
// ProxyURL can contain local proxy credentials. Never serialize or log it.
type BPSExit struct {
	ProxyURL  string `json:"-"`
	ProxyID   int64  `json:"-"`
	pool      *BPSExitPool
	accountID int64
	node      bpsNodeKey
	binding   *bpsBinding
	ctx       context.Context
	stop      func() bool
	// Protected by pool.mu together with the in-flight and binding counters.
	rootReleased bool
	refs         int
}

// Called with p.mu held, including when ctx is already being cancelled.
func newBPSExit(ctx context.Context, p *BPSExitPool, accountID int64, c bpsCandidate, bind *bpsBinding) *BPSExit {
	e := &BPSExit{ProxyURL: c.url, ProxyID: c.proxy.ID, pool: p, accountID: accountID, node: c.key, binding: bind, ctx: ctx, refs: 1}
	e.stop = context.AfterFunc(ctx, e.Release)
	return e
}

type bpsPinnedKey struct{}

func (e *BPSExit) Context(ctx context.Context) context.Context {
	return context.WithValue(ctx, bpsPinnedKey{}, e)
}

// BPSPinnedExit is used by authorized credential refresh within this request.
func BPSPinnedExit(ctx context.Context, accountID int64) (*BPSExit, bool) {
	e, _ := ctx.Value(bpsPinnedKey{}).(*BPSExit)
	if e == nil || e.accountID != accountID || ctx.Err() != nil || e.ctx.Err() != nil {
		return nil, false
	}
	e.pool.mu.Lock()
	defer e.pool.mu.Unlock()
	if e.rootReleased {
		return nil, false
	}
	return e, true
}

func (e *BPSExit) releaseRefLocked() {
	e.refs--
	if e.refs == 0 {
		e.pool.nodes[e.node].inflight--
		if e.binding != nil {
			e.binding.active--
		}
	}
}

// Release ends the logical request; outstanding uploads still own their holds.
func (e *BPSExit) Release() {
	e.pool.mu.Lock()
	defer e.pool.mu.Unlock()
	if e.rootReleased {
		return
	}
	e.rootReleased = true
	e.stop()
	e.releaseRefLocked()
}

// HoldAttachment must be called before dispatch and before handing the final
// response body to its consumer. The returned completion is idempotent.
func (e *BPSExit) HoldAttachment() func() {
	e.pool.mu.Lock()
	if e.rootReleased {
		e.pool.mu.Unlock()
		return func() {}
	}
	e.refs++
	e.pool.mu.Unlock()
	return sync.OnceFunc(func() {
		e.pool.mu.Lock()
		defer e.pool.mu.Unlock()
		e.releaseRefLocked()
	})
}

func (e *BPSExit) WrapBody(body io.ReadCloser) io.ReadCloser {
	return &bpsPinnedBody{ReadCloser: body, exit: e}
}

type bpsPinnedBody struct {
	io.ReadCloser
	exit   *BPSExit
	closed atomic.Bool
}

func (b *bpsPinnedBody) Read(dst []byte) (int, error) {
	n, err := b.ReadCloser.Read(dst)
	if err != nil {
		if !b.closed.Load() {
			b.exit.ReportTransportFailure(err)
		}
		b.exit.Release()
	}
	return n, err
}

func (b *bpsPinnedBody) Close() error {
	b.closed.Store(true)
	err := b.ReadCloser.Close()
	b.exit.Release()
	return err
}

// Call only for a network/read failure. HTTP provider responses are not node evidence.
func (e *BPSExit) ReportTransportFailure(err error) {
	if err == nil || errors.Is(err, io.EOF) || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) || e.ctx.Err() != nil {
		return
	}
	e.markFailed("transport")
}

func (e *BPSExit) ReportProxyAuth() { e.markFailed("proxy_auth") }

func (e *BPSExit) markFailed(reason string) {
	p := e.pool
	p.mu.Lock()
	defer p.mu.Unlock()
	if e.refs == 0 {
		return
	}
	state := p.nodes[e.node]
	// A warmup started before this observation must not erase the failure.
	state.version++
	state.checked = p.now()
	state.status = reason
}
