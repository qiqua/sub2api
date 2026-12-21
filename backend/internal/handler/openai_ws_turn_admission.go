/**
 * [INPUT]: 依赖 ConcurrencyService 的 API Key 准入租约、APIKeyService 重入查询与 coder/websocket 关闭码
 * [OUTPUT]: 提供 openAIWSKeyAdmission 每轮连接准入守卫、超限二次复核与异常分支即时释放保护
 * [POS]: internal/handler 的 OpenAI Responses WebSocket 并发准入控制层，由 openai_gateway_handler.go 调用
 * [PROTOCOL]: Update this header on change, then check GEMINI.md
 */
package handler

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	coderws "github.com/coder/websocket"
)

// The proxy keeps one control context across turns. Cancel it on involuntary
// loss only: releasing a completed turn must leave the idle socket usable.
type openAIWSKeyAdmission struct {
	h         *OpenAIGatewayHandler
	primary   *service.APIKey
	cancel    context.CancelCauseFunc
	lease     *service.APIKeyAdmission
	stop      func() bool
	hard      atomic.Bool
	lastLimit int
}

func (a *openAIWSKeyAdmission) release() {
	if a.lease == nil {
		return
	}
	if a.stop != nil {
		a.stop()
		a.stop = nil
	}
	a.propagateLoss(a.lease)
	a.lease.Release()
	a.lease = nil
	a.hard.Store(false)
}

func (a *openAIWSKeyAdmission) propagateLoss(l *service.APIKeyAdmission) {
	if errors.Is(context.Cause(l.Context()), service.ErrAPIKeyAdmissionLeaseLost) {
		// Ingress readers and relay writers already send 1013 for capacity loss.
		a.cancel(errors.Join(service.ErrAPIKeyAdmissionLeaseLost, service.ErrOpenAIWSIngressLeaseLost))
	}
}

func wsCapacityError(err error) error {
	return service.NewOpenAIWSClientCloseError(coderws.StatusTryAgainLater, "API key capacity unavailable; please retry later", err)
}

func closeOpenAIWSAdmission(conn *coderws.Conn, err error) {
	var closeErr *service.OpenAIWSClientCloseError
	if errors.As(err, &closeErr) {
		closeOpenAIClientWS(conn, closeErr.StatusCode(), closeErr.Reason())
		return
	}
	closeOpenAIClientWS(conn, coderws.StatusTryAgainLater, "API key capacity unavailable; please retry later")
}

// enter is also used on replay. A logical turn retains ownership across
// upstream retries, but checks the current key and limit before resending.
func (a *openAIWSKeyAdmission) enter(ctx context.Context) (*service.APIKey, error) {
	if ctx.Err() != nil {
		return nil, wsCapacityError(context.Cause(ctx))
	}
	limit := a.lastLimit
	var fresh *service.APIKey
	var err error
	lookup := func() (*service.APIKey, error) {
		if a.h.apiKeyService == nil || a.primary.Key == "" {
			return nil, service.ErrAPIKeyNotFound
		}
		return a.h.apiKeyService.GetByKeyForReentry(ctx, a.primary.Key)
	}
	fresh, err = lookup()
	if err == nil && fresh != nil {
		limit = fresh.ConcurrencyLimit
	} else if limit > 0 || a.hard.Load() {
		return nil, service.NewOpenAIWSClientCloseError(coderws.StatusPolicyViolation, "API key access could not be verified; please reconnect", err)
	}
	// Preserve the legacy best-effort authority for an unrestricted fixed key.
	// A connection which has observed a positive limit needs a verified grant
	// even on the turn that transitions back to unlimited.
	strict := limit != 0 || a.lastLimit != 0 || a.hard.Load()
	if a.lease == nil {
		maxWaiting, timeout := 0, 30*time.Second
		if a.h.cfg != nil {
			q := a.h.cfg.Gateway.APIKeyQueue
			maxWaiting = q.MaxWaiting
			if q.TimeoutSeconds > 0 {
				timeout = time.Duration(q.TimeoutSeconds) * time.Second
			}
		}
		lease, acquireErr := a.h.concurrencyHelper.concurrencyService.AcquireAPIKeyAdmission(ctx, a.primary.ID, limit, maxWaiting, timeout)
		if acquireErr != nil {
			return nil, wsCapacityError(acquireErr)
		}
		a.lease = lease
		if limit > 0 {
			a.hard.Store(true)
			a.stop = context.AfterFunc(lease.Context(), func() { a.propagateLoss(lease) })
		}
		if lease.Waited() {
			fresh, err = lookup()
			if err != nil || fresh == nil {
				a.release()
				return nil, service.NewOpenAIWSClientCloseError(coderws.StatusPolicyViolation, "API key access could not be verified; please reconnect", err)
			}
			limit = fresh.ConcurrencyLimit
		}
	}
	if err := a.lease.RecheckLimit(ctx, limit); err != nil {
		a.release()
		return nil, wsCapacityError(err)
	}
	a.lastLimit = limit
	if strict {
		return fresh, nil
	}
	return nil, nil
}

// The passthrough relay has separate client and upstream readers. A pending
// read may finish after Proxy returns. Disarm its hooks before retry/disposal
// so the old reader cannot claim or release the next attempt's slots.
func scopedOpenAIWSAdmissionHooks(base *service.OpenAIWSIngressHooks) (*service.OpenAIWSIngressHooks, func()) {
	var mu sync.Mutex
	closed := false
	enter := func() bool {
		mu.Lock()
		if closed {
			mu.Unlock()
			return false
		}
		return true
	}
	h := *base
	h.BeforeRequest = func(turn int, payload []byte, model string) error {
		if !enter() {
			return context.Canceled
		}
		defer mu.Unlock()
		return base.BeforeRequest(turn, payload, model)
	}
	h.BeforeTurn = func(turn int) error {
		if !enter() {
			return context.Canceled
		}
		defer mu.Unlock()
		return base.BeforeTurn(turn)
	}
	h.BeforeRetry = func(turn int) error {
		if !enter() {
			return context.Canceled
		}
		defer mu.Unlock()
		return base.BeforeRetry(turn)
	}
	h.MapRequestModel = func(turn int, model string) (string, error) {
		if !enter() {
			return "", context.Canceled
		}
		defer mu.Unlock()
		return base.MapRequestModel(turn, model)
	}
	h.AfterTurn = func(turn int, result *service.OpenAIForwardResult, err error) {
		if !enter() {
			return
		}
		defer mu.Unlock()
		base.AfterTurn(turn, result, err)
	}
	return &h, func() {
		mu.Lock()
		closed = true
		mu.Unlock()
	}
}
