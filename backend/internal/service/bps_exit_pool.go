/**
 * [INPUT]: 依赖 BPSPoolRepository、ProxyRepository 与会话作用域上下文哈希
 * [OUTPUT]: 对外提供 BPSExitPool、WithBPSExitSession 及出口节点健康探测、粘性租约与无状态瞬态防泄漏调度能力
 * [POS]: internal/service 的 BasisPoints 多出口代理池负载均衡与会话隔离核心引擎
 * [PROTOCOL]: Update this header on change, then check GEMINI.md
 */
package service

import (
	"context"
	"crypto/sha256"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/proxyurl"
)

// Load and session bindings are local to this gateway process. Membership is
// read from storage for each reservation, never from a last-known-good cache.
const (
	bpsMembershipTTL = 30 * time.Second
	bpsHealthTTL     = 5 * time.Minute
	bpsMaxMembers    = 64
)

var (
	ErrBPSPoolDisabled   = infraerrors.ServiceUnavailable("BPS_POOL_DISABLED", "No BPS exit pool is configured for this account")
	ErrBPSPoolStale      = infraerrors.ServiceUnavailable("BPS_POOL_STALE", "Current BPS exit membership is unavailable")
	ErrBPSNoHealthyExit  = infraerrors.ServiceUnavailable("BPS_NO_HEALTHY_EXIT", "No selected BPS exit has a current successful health check")
	ErrBPSExitDraining   = infraerrors.ServiceUnavailable("BPS_EXIT_DRAINING", "The previous session exit still has active requests")
	ErrBPSSessionMissing = infraerrors.BadRequest("BPS_SESSION_REQUIRED", "Session mode requires an authenticated API key and a thread identifier")
)

type BPSPoolConfig struct {
	Mode         string  `json:"mode"`
	ProxyIDs     []int64 `json:"proxy_ids"`
	LeaseSeconds int     `json:"lease_seconds"`
}

func (c BPSPoolConfig) Validate() error {
	valid := len(c.ProxyIDs) > 0 && len(c.ProxyIDs) <= bpsMaxMembers
	switch c.Mode {
	case "fixed":
		valid = valid && len(c.ProxyIDs) == 1 && c.LeaseSeconds == 0
	case "lease":
		valid = valid && c.LeaseSeconds >= 1 && c.LeaseSeconds <= 86400
	case "per_request":
		valid = valid && c.LeaseSeconds == 0
	default:
		valid = false
	}
	seen := make(map[int64]bool, len(c.ProxyIDs))
	for _, id := range c.ProxyIDs {
		if id <= 0 || seen[id] {
			valid = false
			break
		}
		seen[id] = true
	}
	if !valid {
		return infraerrors.BadRequest("BPS_POOL_INVALID", "Invalid BPS selection, mode or lease duration")
	}
	return nil
}

type BPSPoolMember struct {
	ProxyID   int64      `json:"proxy_id"`
	Name      string     `json:"name"`
	Status    string     `json:"status"`
	Inflight  int        `json:"inflight"`
	CheckedAt *time.Time `json:"checked_at,omitempty"`
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
}

type BPSPoolView struct {
	Config  *BPSPoolConfig  `json:"config"`
	Members []BPSPoolMember `json:"members"`
}

type bpsNodeKey struct {
	id         int64
	definition [sha256.Size]byte
}

type bpsCandidate struct {
	proxy Proxy
	url   string
	key   bpsNodeKey
}

func bpsNode(p Proxy) bpsCandidate {
	c := bpsCandidate{proxy: p}
	if p.Host == "" || p.Port < 1 || p.Port > 65535 || (p.Username == "") != (p.Password == "") {
		return c
	}
	raw, parsed, err := proxyurl.Parse(p.URL())
	if err != nil || parsed == nil || parsed.Hostname() != p.Host {
		return c
	}
	c.url = raw
	c.key = bpsNodeKey{id: p.ID, definition: sha256.Sum256([]byte(raw))}
	return c
}

func (c bpsCandidate) unavailable(now time.Time) string {
	switch {
	case c.proxy.ID == 0:
		return "missing"
	case c.proxy.IsExpired(now):
		return "expired"
	case !c.proxy.IsActive():
		return "inactive"
	case c.url == "":
		return "invalid"
	default:
		return ""
	}
}

type bpsNodeState struct {
	status   string
	checked  time.Time
	probing  bool
	version  uint64
	inflight int
	lastUsed uint64
}

func (s *bpsNodeState) health(now time.Time) string {
	if s == nil || s.checked.IsZero() {
		if s != nil && s.probing {
			return "probing"
		}
		return "unprobed"
	}
	if !now.Before(s.checked.Add(bpsHealthTTL)) {
		return "stale"
	}
	return s.status
}

type bpsSession struct {
	keyID     int64
	thread    [sha256.Size]byte
	ephemeral bool
}
type bpsSessionContextKey struct{}
type bpsScope struct {
	accountID int64
	session   bpsSession
}
type bpsBinding struct {
	node   bpsNodeKey
	until  time.Time
	active int
}

func WithBPSExitSession(ctx context.Context, keyID int64, thread string) context.Context {
	var session bpsSession
	trimmed := strings.TrimSpace(thread)
	if keyID > 0 && trimmed != "" {
		if strings.HasPrefix(trimmed, "transient:") {
			session = bpsSession{keyID: keyID, ephemeral: true}
		} else {
			session = bpsSession{keyID: keyID, thread: sha256.Sum256([]byte(trimmed))}
		}
	}
	return context.WithValue(ctx, bpsSessionContextKey{}, session)
}

// WithAccountCheckExit gives the admin account test its own session namespace.
func (p *BPSExitPool) WithAccountCheckExit(ctx context.Context, account *Account, fn func(context.Context) error) error {
	ctx = context.WithValue(ctx, bpsSessionContextKey{}, bpsSession{keyID: -1})
	exit, err := p.Acquire(ctx, account)
	if err != nil {
		return err
	}
	defer exit.Release()
	return fn(exit.Context(ctx))
}

type BPSExitPool struct {
	repo    BPSPoolRepository
	proxies ProxyRepository
	now     func() time.Time
	probe   func(context.Context, string) string
	// Serialize local config edits with reservation snapshots for that account.
	accountLocks [64]sync.RWMutex
	mu           sync.Mutex
	nodes        map[bpsNodeKey]*bpsNodeState
	bindings     map[bpsScope]*bpsBinding
	sequence     uint64
	workerMu     sync.Mutex
	cancel       context.CancelFunc
	done         chan struct{}
}

func NewBPSExitPool(repo BPSPoolRepository, proxies ProxyRepository) *BPSExitPool {
	return &BPSExitPool{repo: repo, proxies: proxies, now: time.Now, probe: newBPSProbe(os.Getenv("SUB2API_BPS_HEALTH_URL")), nodes: make(map[bpsNodeKey]*bpsNodeState), bindings: make(map[bpsScope]*bpsBinding)}
}

func (p *BPSExitPool) lock(id int64) *sync.RWMutex {
	return &p.accountLocks[uint64(id)%uint64(len(p.accountLocks))]
}

func (p *BPSExitPool) members(ctx context.Context, ids []int64) (map[int64]bpsCandidate, error) {
	rows, err := p.proxies.ListByIDs(ctx, ids)
	if err != nil {
		return nil, ErrBPSPoolStale
	}
	members := make(map[int64]bpsCandidate, len(rows))
	for _, row := range rows {
		members[row.ID] = bpsNode(row)
	}
	return members, nil
}

func (p *BPSExitPool) snapshot(ctx context.Context, id int64) (*BPSPoolConfig, map[int64]bpsCandidate, time.Time, error) {
	deadline := p.now().Add(bpsMembershipTTL)
	cfg, err := p.repo.Get(ctx, id)
	if err != nil {
		return nil, nil, deadline, err
	}
	if cfg == nil {
		return nil, nil, deadline, nil
	}
	if err := cfg.Validate(); err != nil {
		return nil, nil, deadline, ErrBPSPoolStale
	}
	members, err := p.members(ctx, cfg.ProxyIDs)
	return cfg, members, deadline, err
}

func (p *BPSExitPool) Configure(ctx context.Context, id int64, cfg BPSPoolConfig) error {
	if err := cfg.Validate(); err != nil {
		return err
	}
	lock := p.lock(id)
	lock.Lock()
	defer lock.Unlock()
	members, err := p.members(ctx, cfg.ProxyIDs)
	if err != nil {
		return err
	}
	now := p.now()
	for _, id := range cfg.ProxyIDs {
		if members[id].unavailable(now) != "" {
			return infraerrors.BadRequest("BPS_PROXY_UNAVAILABLE", "Select active, unexpired local proxy records")
		}
	}
	return p.repo.Put(ctx, id, cfg)
}

func (p *BPSExitPool) Remove(ctx context.Context, id int64) error {
	lock := p.lock(id)
	lock.Lock()
	defer lock.Unlock()
	return p.repo.Delete(ctx, id)
}

func (p *BPSExitPool) View(ctx context.Context, id int64) (*BPSPoolView, error) {
	lock := p.lock(id)
	lock.RLock()
	defer lock.RUnlock()
	cfg, members, deadline, err := p.snapshot(ctx, id)
	if err != nil {
		return nil, err
	}
	v := &BPSPoolView{Config: cfg, Members: []BPSPoolMember{}}
	if cfg == nil {
		return v, nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	now := p.now()
	if !now.Before(deadline) {
		return nil, ErrBPSPoolStale
	}
	for _, id := range cfg.ProxyIDs {
		c := members[id]
		state := p.nodes[c.key]
		m := BPSPoolMember{ProxyID: id, Name: c.proxy.Name, ExpiresAt: c.proxy.ExpiresAt, Status: c.unavailable(now)}
		if m.Status == "" {
			m.Status = state.health(now)
		}
		if state != nil {
			m.Inflight = state.inflight
			if !state.checked.IsZero() {
				checked := state.checked
				m.CheckedAt = &checked
			}
		}
		v.Members = append(v.Members, m)
	}
	return v, nil
}

func (p *BPSExitPool) Acquire(ctx context.Context, account *Account) (*BPSExit, error) {
	if account == nil || account.ID <= 0 {
		return nil, ErrBPSPoolDisabled
	}
	lock := p.lock(account.ID)
	lock.RLock()
	defer lock.RUnlock()
	cfg, members, deadline, err := p.snapshot(ctx, account.ID)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, ErrBPSPoolStale
	}
	var chosen bpsCandidate
	if cfg == nil && account.ProxyID != nil {
		// An assigned but unavailable account proxy must not become a direct route.
		rows, readErr := p.members(ctx, []int64{*account.ProxyID})
		if readErr != nil {
			return nil, readErr
		}
		chosen = rows[*account.ProxyID]
		if chosen.unavailable(p.now()) != "" {
			return nil, ErrBPSNoHealthyExit
		}
	}
	session, _ := ctx.Value(bpsSessionContextKey{}).(bpsSession)
	if cfg != nil && cfg.Mode == "lease" && session.keyID == 0 {
		return nil, ErrBPSSessionMissing
	}
	scope := bpsScope{account.ID, session}
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	now := p.now()
	if !now.Before(deadline) {
		return nil, ErrBPSPoolStale
	}
	var bind *bpsBinding
	if !session.ephemeral {
		if prev := p.bindings[scope]; prev != nil {
			c := members[prev.node.id]
			if cfg != nil && cfg.Mode == "lease" && slices.Contains(cfg.ProxyIDs, prev.node.id) && c.key == prev.node && c.unavailable(now) == "" && p.nodes[c.key].health(now) == "healthy" && now.Before(prev.until) {
				chosen, bind = c, prev
			} else if prev.active > 0 {
				return nil, ErrBPSExitDraining
			} else {
				delete(p.bindings, scope)
			}
		}
	}
	if cfg != nil && chosen.url == "" {
		var best *bpsNodeState
		for _, id := range cfg.ProxyIDs {
			c := members[id]
			state := p.nodes[c.key]
			if c.unavailable(now) != "" || state.health(now) != "healthy" {
				continue
			}
			if best == nil || state.inflight < best.inflight || (state.inflight == best.inflight && state.lastUsed < best.lastUsed) {
				chosen, best = c, state
			}
		}
		if best == nil {
			return nil, ErrBPSNoHealthyExit
		}
		if cfg.Mode == "lease" && !session.ephemeral {
			if len(p.bindings) >= 2048 {
				for k, v := range p.bindings {
					if v == nil || (v.active == 0 && !now.Before(v.until)) {
						delete(p.bindings, k)
					}
				}
			}
			bind = &bpsBinding{node: chosen.key, until: now.Add(time.Duration(cfg.LeaseSeconds) * time.Second)}
			p.bindings[scope] = bind
		}
	}
	state := p.nodes[chosen.key]
	if state == nil {
		state = &bpsNodeState{}
		p.nodes[chosen.key] = state
	}
	state.inflight++
	p.sequence++
	state.lastUsed = p.sequence
	if bind != nil {
		bind.active++
	}
	return newBPSExit(ctx, p, account.ID, chosen, bind), nil
}
