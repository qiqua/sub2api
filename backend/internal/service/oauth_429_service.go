package service

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
)

type OAuth429Service struct {
	repo            OAuth429Repository
	accounts        AccountRepository
	slots           *ConcurrencyService
	probe           *AccountTestService
	compactFallback string
	samples         chan OAuth429Observation
	enabledRevision atomic.Int64
	dropped         atomic.Uint64
	mu              sync.Mutex
	cancel          context.CancelFunc
	wg              sync.WaitGroup
}

func NewOAuth429Service(repo OAuth429Repository, accounts AccountRepository, slots *ConcurrencyService, probe *AccountTestService) *OAuth429Service {
	s := &OAuth429Service{repo: repo, accounts: accounts, slots: slots, probe: probe, samples: make(chan OAuth429Observation, 256)}
	if probe != nil && probe.cfg != nil {
		s.compactFallback = strings.TrimSpace(probe.cfg.Gateway.OpenAICompactModel)
	}
	return s
}

func (g *OpenAIGatewayService) SetOAuth429Service(s *OAuth429Service) { g.oauth429 = s }

func (s *OAuth429Service) Config(ctx context.Context) (OAuth429Config, error) {
	return s.repo.Config(ctx)
}

func (s *OAuth429Service) SaveConfig(ctx context.Context, cfg OAuth429Config) (OAuth429Config, error) {
	if err := cfg.Validate(); err != nil {
		return OAuth429Config{}, err
	}
	return s.repo.SaveConfig(ctx, cfg)
}

func (s *OAuth429Service) History(ctx context.Context, limit, offset int) ([]OAuth429Task, error) {
	if limit < 1 || limit > 100 || offset < 0 {
		return nil, errors.New("invalid review history page")
	}
	rows, err := s.repo.History(ctx, limit, offset)
	for i := range rows {
		rows[i].Lease, rows[i].RouteHash = "", ""
		rows[i].LeaseUntil = time.Time{}
	}
	return rows, err
}

func (s *OAuth429Service) Start() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cancel != nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	s.wg.Add(2)
	go s.collect(ctx)
	go s.work(ctx)
}

func (s *OAuth429Service) Stop() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cancel == nil {
		return
	}
	s.cancel()
	s.wg.Wait()
	s.cancel = nil
	s.enabledRevision.Store(0)
}

func (s *OAuth429Service) collect(ctx context.Context) {
	defer s.wg.Done()
	for {
		select {
		case <-ctx.Done():
			return
		case sample := <-s.samples:
			if sample.Revision != s.enabledRevision.Load() {
				continue
			}
			query, cancel := context.WithTimeout(ctx, 3*time.Second)
			err := s.repo.Observe(query, sample)
			cancel()
			if err != nil {
				s.dropped.Add(1)
			}
		}
	}
}

func (s *OAuth429Service) work(ctx context.Context) {
	defer s.wg.Done()
	tick := time.NewTicker(2 * time.Second)
	defer tick.Stop()
	routeRegistered := false
	for ctx.Err() == nil {
		query, cancel := context.WithTimeout(ctx, 5*time.Second)
		var err error
		if !routeRegistered {
			err = s.repo.SetCompactRoute(query, s.compactFallback)
			routeRegistered = err == nil
		}
		var cfg OAuth429Config
		if err == nil {
			cfg, err = s.repo.Config(query)
		}
		cancel()
		if err != nil || !cfg.Enabled || cfg.Validate() != nil {
			s.enabledRevision.Store(0)
		} else {
			s.enabledRevision.Store(cfg.Revision)
			err = s.processNext(ctx)
		}
		if err != nil && ctx.Err() == nil {
			slog.Warn("oauth429 review worker", "error", err)
		}
		if n := s.dropped.Swap(0); n > 0 {
			slog.Warn("oauth429 samples dropped", "count", n)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

func (s *OAuth429Service) processNext(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	t, err := s.repo.Claim(ctx)
	if err != nil || t == nil {
		return err
	}
	if !t.NeedsAnotherRun() {
		return s.repo.Complete(ctx, *t)
	}
	if t.Revision != s.enabledRevision.Load() || t.Endpoint == oauth429Compact && t.CompactFallback != s.compactFallback {
		return deferOAuth429Claim(s.repo, *t)
	}
	if s.accounts == nil {
		return deferOAuth429Claim(s.repo, *t)
	}
	a, err := s.accounts.GetByID(ctx, t.AccountID)
	if err != nil {
		return deferOAuth429Claim(s.repo, *t)
	}
	if a == nil || a.ID != t.AccountID || !OAuth429RouteMatches(a, t.RequestModel, t.Model, t.Endpoint, t.CompactFallback) || t.RouteHash == "" || OAuth429RouteHash(a) != t.RouteHash {
		return deferOAuth429Claim(s.repo, *t)
	}
	if s.probe == nil || s.slots == nil {
		return deferOAuth429Claim(s.repo, *t)
	}
	if s.probe.openaiGatewayService != nil {
		ctx = s.probe.openaiGatewayService.withOpenAIQuotaAutoPauseContext(ctx)
	}
	if !OAuth429ProbeAllowed(ctx, a, t.RequestModel, t.Model) {
		return deferOAuth429Claim(s.repo, *t)
	}
	if err := authorizeQualityProbe(ctx, s.accounts, a, t.Model, nil); err != nil {
		return deferOAuth429Claim(s.repo, *t)
	}
	slot, err := s.slots.AcquireAccountSlot(ctx, a.ID, a.Concurrency)
	if err != nil {
		return deferOAuth429Claim(s.repo, *t)
	}
	if slot == nil || !slot.Acquired {
		return deferOAuth429Claim(s.repo, *t)
	}
	defer slot.ReleaseFunc()
	r, err := s.repo.StartRun(ctx, *t)
	if err != nil || r == nil {
		return err
	}
	// Reservation is durable before dispatch. Any later outcome is finalized as
	// unknown rather than making a second dispatch.
	if !time.Now().Before(t.ExpiresAt) || !time.Now().Before(t.LeaseUntil) {
		r.Verdict = "unknown"
	} else {
		deadline := t.ExpiresAt
		if t.LeaseUntil.Before(deadline) {
			deadline = t.LeaseUntil
		}
		probeCtx, stop := context.WithDeadline(ctx, deadline)
		r.HTTPStatus, r.RetryAt, r.Verdict = s.probe.ProbeOAuth429Native(probeCtx, a, t.Model, t.Endpoint)
		if probeCtx.Err() != nil {
			r.Verdict = "unknown"
		}
		stop()
	}
	r.ResultID = uuid.NewString()
	r.FinishedAt = time.Now().UTC()
	if err := s.repo.FinishRun(ctx, *t, *r); err != nil {
		return err
	}
	t.Runs = append(t.Runs, *r)
	if t.NeedsAnotherRun() {
		return nil
	}
	return s.repo.Complete(ctx, *t)
}

func deferOAuth429Claim(repo OAuth429Repository, task OAuth429Task) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return repo.DeferClaim(ctx, task)
}

func OAuth429ProbeAllowed(ctx context.Context, a *Account, requested, model string) bool {
	if a.Concurrency <= 0 || !a.IsSchedulableForModelWithContext(ctx, requested) || !a.IsSchedulableForModelWithContext(ctx, model) {
		return false
	}
	if paused, _ := shouldAutoPauseOpenAIAccountByQuota(ctx, a); paused {
		return false
	}
	w5, w7 := openAICanonicalQuotaWindows(a.Extra, time.Now())
	return !(w5.hasUsed && !w5.reset && w5.usedPercent >= 100) && !(w7.hasUsed && !w7.reset && w7.usedPercent >= 100)
}
