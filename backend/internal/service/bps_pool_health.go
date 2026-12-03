package service

import (
	"context"
	"crypto/tls"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/proxyurl"
	"github.com/Wei-Shaw/sub2api/internal/pkg/proxyutil"
	"github.com/Wei-Shaw/sub2api/internal/util/urlvalidator"
)

const bpsProbeTimeout = 8 * time.Second

var errBPSProxyAuth = errors.New("BPS exit proxy rejected authentication")

// The operator supplies a dedicated 204 endpoint. Neither the admin request
// nor any account credentials are available to this transport.
func newBPSProbe(target string) func(context.Context, string) string {
	target = strings.TrimSpace(target)
	u, err := url.Parse(target)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || urlvalidator.IsBlockedHost(u.Hostname()) {
		return func(context.Context, string) string { return "unconfigured" }
	}
	return func(ctx context.Context, rawProxy string) string {
		if err := urlvalidator.ValidateResolvedIP(u.Hostname()); err != nil {
			return "transport"
		}
		_, proxy, err := proxyurl.Parse(rawProxy)
		if err != nil || proxy == nil {
			return "transport"
		}
		tr := &http.Transport{
			TLSClientConfig:   &tls.Config{MinVersion: tls.VersionTLS12},
			DisableKeepAlives: true,
			OnProxyConnectResponse: func(_ context.Context, _ *url.URL, _ *http.Request, r *http.Response) error {
				if r.StatusCode == http.StatusProxyAuthRequired {
					return errBPSProxyAuth
				}
				return nil
			},
		}
		if err := proxyutil.ConfigureTransportProxy(tr, proxy); err != nil {
			return "transport"
		}
		defer tr.CloseIdleConnections()
		return bpsCheck204(ctx, target, tr)
	}
}

func bpsCheck204(ctx context.Context, target string, rt http.RoundTripper) string {
	// A single RoundTrip never follows redirects, consults a cookie jar or
	// attaches headers inherited from the caller.
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil) //nolint:gosec // G704: fixed operator HTTPS endpoint, host and resolved IP checked in newBPSProbe; no request-supplied URL or redirects.
	if err != nil {
		return "unconfigured"
	}
	resp, err := rt.RoundTrip(req)
	if err != nil {
		if errors.Is(err, errBPSProxyAuth) {
			return "proxy_auth"
		}
		return "transport"
	}
	defer func() { _ = resp.Body.Close() }()
	switch resp.StatusCode {
	case http.StatusNoContent:
		return "healthy"
	case http.StatusProxyAuthRequired:
		return "proxy_auth"
	case http.StatusForbidden, http.StatusUnauthorized:
		return "denied"
	case http.StatusTooManyRequests:
		return "quota"
	default:
		return "unexpected_status"
	}
}

func (p *BPSExitPool) Probe(ctx context.Context, id, proxyID int64) error {
	cfg, members, deadline, err := p.snapshot(ctx, id)
	if err != nil {
		return err
	}
	if cfg == nil || !slices.Contains(cfg.ProxyIDs, proxyID) {
		return infraerrors.BadRequest("BPS_PROXY_NOT_SELECTED", "Select the local proxy before probing it")
	}
	c := members[proxyID]
	if !p.now().Before(deadline) {
		return ErrBPSPoolStale
	}
	if c.unavailable(p.now()) != "" {
		return infraerrors.BadRequest("BPS_PROXY_UNAVAILABLE", "BPS exit is unavailable")
	}
	return p.check(ctx, c, true)
}

func (p *BPSExitPool) check(ctx context.Context, c bpsCandidate, manual bool) error {
	p.mu.Lock()
	state := p.nodes[c.key]
	if state == nil {
		state = &bpsNodeState{}
		p.nodes[c.key] = state
	}
	if state.probing {
		p.mu.Unlock()
		if manual {
			return infraerrors.Conflict("BPS_PROBE_RUNNING", "A health check is already running for this exit")
		}
		return nil
	}
	if !manual && !state.checked.IsZero() && p.now().Before(state.checked.Add(bpsHealthTTL/2)) {
		p.mu.Unlock()
		return nil
	}
	state.probing = true
	version := state.version
	p.mu.Unlock()

	probeCtx, cancel := context.WithTimeout(ctx, bpsProbeTimeout)
	status := p.probe(probeCtx, c.url)
	cancel()
	p.mu.Lock()
	defer p.mu.Unlock()
	state.probing = false
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if state.version == version {
		state.status = status
		state.checked = p.now()
	}
	return nil
}

func (p *BPSExitPool) Start() {
	p.workerMu.Lock()
	defer p.workerMu.Unlock()
	if p.cancel != nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	p.cancel = cancel
	p.done = make(chan struct{})
	go func() {
		defer close(p.done)
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		for {
			p.warm(ctx)
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
}

func (p *BPSExitPool) Stop() {
	p.workerMu.Lock()
	defer p.workerMu.Unlock()
	if p.cancel == nil {
		return
	}
	p.cancel()
	<-p.done
	p.cancel = nil
}

// Only selected members of explicitly configured accounts enter the worker
// queue. Health is shared by full proxy definition on this gateway instance.
func (p *BPSExitPool) warm(ctx context.Context) {
	defer p.prune()
	const pageSize = 64
	var after int64
	var workers sync.WaitGroup
	jobs := make(chan bpsCandidate)
	for range 4 {
		workers.Add(1)
		go func() {
			defer workers.Done()
			for c := range jobs {
				if ctx.Err() == nil && c.unavailable(p.now()) == "" {
					_ = p.check(ctx, c, false)
				}
			}
		}()
	}
	defer func() { close(jobs); workers.Wait() }()
	for ctx.Err() == nil {
		ids, err := p.repo.ListAccountIDs(ctx, after, pageSize)
		if err != nil || len(ids) == 0 {
			return
		}
		for _, id := range ids {
			if id <= after {
				return
			}
			after = id
			cfg, members, deadline, err := p.snapshot(ctx, id)
			if err != nil || cfg == nil {
				continue
			}
			for _, pid := range cfg.ProxyIDs {
				c := members[pid]
				if !p.now().Before(deadline) {
					break
				}
				if c.unavailable(p.now()) != "" {
					continue
				}
				select {
				case jobs <- c:
				case <-ctx.Done():
					return
				}
			}
		}
		if len(ids) < pageSize {
			return
		}
	}
}

func (p *BPSExitPool) prune() {
	p.mu.Lock()
	defer p.mu.Unlock()
	now := p.now()
	for scope, b := range p.bindings {
		if b.active == 0 && !now.Before(b.until) {
			delete(p.bindings, scope)
		}
	}
	for key, state := range p.nodes {
		if state.inflight == 0 && !state.probing && !now.Before(state.checked.Add(2*bpsHealthTTL)) {
			delete(p.nodes, key)
		}
	}
}
