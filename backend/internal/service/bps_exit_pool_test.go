package service

import (
	"context"
	"errors"
	"github.com/stretchr/testify/require"
	"io"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

type bpsPoolTestStore struct {
	configs map[int64]BPSPoolConfig
	err     error
}

func (s *bpsPoolTestStore) Get(_ context.Context, id int64) (*BPSPoolConfig, error) {
	c, ok := s.configs[id]
	if !ok {
		return nil, s.err
	}
	return &c, s.err
}
func (s *bpsPoolTestStore) Put(_ context.Context, id int64, c BPSPoolConfig) error {
	s.configs[id] = c
	return nil
}
func (s *bpsPoolTestStore) Delete(_ context.Context, id int64) error {
	delete(s.configs, id)
	return nil
}
func (s *bpsPoolTestStore) ListAccountIDs(_ context.Context, after int64, limit int) ([]int64, error) {
	var ids []int64
	for id := range s.configs {
		if id > after {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	return ids[:min(limit, len(ids))], s.err
}

type bpsTestProxies struct {
	ProxyRepository
	rows       []Proxy
	beforeRead func()
}

func (r *bpsTestProxies) ListByIDs(_ context.Context, ids []int64) ([]Proxy, error) {
	if r.beforeRead != nil {
		r.beforeRead()
	}
	var rows []Proxy
	for _, row := range r.rows {
		if slices.Contains(ids, row.ID) {
			rows = append(rows, row)
		}
	}
	return rows, nil
}

type bpsPoolFixture struct {
	pool    *BPSExitPool
	store   *bpsPoolTestStore
	proxies *bpsTestProxies
	now     time.Time
	account *Account
}

func bpsTestPool(t *testing.T, mode string, ids ...int64) *bpsPoolFixture {
	t.Helper()
	ctx := context.Background()
	f := &bpsPoolFixture{store: &bpsPoolTestStore{configs: make(map[int64]BPSPoolConfig)}, proxies: &bpsTestProxies{}, now: time.Unix(12000, 0), account: &Account{ID: 24}}
	for _, id := range []int64{7, 8, 9} {
		f.proxies.rows = append(f.proxies.rows, Proxy{ID: id, Name: "shared label", Status: StatusActive, Protocol: "https", Host: "exit.example", Port: 10000 + int(id), Username: "local-user", Password: "local-pass"})
	}
	f.pool = NewBPSExitPool(f.store, f.proxies)
	f.pool.now = func() time.Time { return f.now }
	f.pool.probe = func(context.Context, string) string { return "healthy" }
	cfg := BPSPoolConfig{Mode: mode, ProxyIDs: ids}
	if mode == "lease" {
		cfg.LeaseSeconds = 30
	}
	require.NoError(t, f.pool.Configure(ctx, 24, cfg))
	for _, id := range ids {
		require.NoError(t, f.pool.Probe(ctx, 24, id))
	}
	return f
}
func (f *bpsPoolFixture) acquire(t *testing.T, ctx context.Context) *BPSExit {
	t.Helper()
	exit, err := f.pool.Acquire(ctx, f.account)
	require.NoError(t, err)
	t.Cleanup(exit.Release)
	return exit
}
func (f *bpsPoolFixture) active(t *testing.T) int {
	t.Helper()
	view, err := f.pool.View(context.Background(), f.account.ID)
	require.NoError(t, err)
	var active int
	for _, m := range view.Members {
		active += m.Inflight
	}
	return active
}

type closeUnblocksReader struct {
	closed chan struct{}
	once   sync.Once
}

func (r *closeUnblocksReader) Read([]byte) (int, error) {
	<-r.closed
	return 0, errors.New("closed locally")
}

func (r *closeUnblocksReader) Close() error {
	r.once.Do(func() { close(r.closed) })
	return nil
}

func TestBPSExitLocalBodyCloseDoesNotReportTransportFailure(t *testing.T) {
	f := bpsTestPool(t, "fixed", 7)
	e := f.acquire(t, context.Background())
	reader := &closeUnblocksReader{closed: make(chan struct{})}
	body := e.WrapBody(reader)
	readDone := make(chan error, 1)
	go func() {
		_, err := body.Read(make([]byte, 1))
		readDone <- err
	}()
	require.NoError(t, body.Close())
	require.EqualError(t, <-readDone, "closed locally")
	view, err := f.pool.View(context.Background(), f.account.ID)
	require.NoError(t, err)
	require.Equal(t, "healthy", view.Members[0].Status)
}

func TestExcelBPSLocalBodyCloseDoesNotReportTransportFailure(t *testing.T) {
	f := bpsTestPool(t, "fixed", 7)
	e := f.acquire(t, context.Background())
	reader := &closeUnblocksReader{closed: make(chan struct{})}
	body := &excelBPSHeldBody{ReadCloser: reader, release: e.HoldAttachment(), exit: e}
	readDone := make(chan error, 1)
	go func() {
		_, err := body.Read(make([]byte, 1))
		readDone <- err
	}()
	require.NoError(t, body.Close())
	require.EqualError(t, <-readDone, "closed locally")
	view, err := f.pool.View(context.Background(), f.account.ID)
	require.NoError(t, err)
	require.Equal(t, "healthy", view.Members[0].Status)
}

func TestBPSExitBodyReadReportsNetworkFailure(t *testing.T) {
	f := bpsTestPool(t, "fixed", 7)
	e := f.acquire(t, context.Background())
	body := e.WrapBody(errorReadCloser{err: io.ErrUnexpectedEOF})
	_, err := body.Read(make([]byte, 1))
	require.ErrorIs(t, err, io.ErrUnexpectedEOF)
	view, viewErr := f.pool.View(context.Background(), f.account.ID)
	require.NoError(t, viewErr)
	require.Equal(t, "transport", view.Members[0].Status)
}

type errorReadCloser struct{ err error }

func (r errorReadCloser) Read([]byte) (int, error) { return 0, r.err }
func (r errorReadCloser) Close() error             { return nil }

func TestBPSExitReleaseOnEOFAndCloseAfterAttachments(t *testing.T) {
	for _, finish := range []string{"eof", "close", "cancel"} {
		t.Run(finish, func(t *testing.T) {
			f := bpsTestPool(t, "fixed", 7)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			e := f.acquire(t, ctx)
			done1, done2 := e.HoldAttachment(), e.HoldAttachment()
			body := e.WrapBody(io.NopCloser(strings.NewReader("response")))
			switch finish {
			case "eof":
				_, err := io.ReadAll(body)
				require.NoError(t, err)
			case "close":
				require.NoError(t, body.Close())
			case "cancel":
				cancel()
			}
			done2()
			done2()
			require.Equal(t, 1, f.active(t))
			done1()
			require.Eventually(t, func() bool { return f.active(t) == 0 }, time.Second, time.Millisecond)
			require.NoError(t, body.Close())
			e.Release()
			require.Zero(t, f.active(t))
		})
	}
}

func TestBPSExitSelectedLeastInflightAndFairTies(t *testing.T) {
	f := bpsTestPool(t, "per_request", 7, 9)
	ctx := context.Background()
	a := f.acquire(t, ctx)
	b := f.acquire(t, ctx)
	require.EqualValues(t, 7, a.ProxyID)
	require.EqualValues(t, 9, b.ProxyID)
	b.Release()
	c := f.acquire(t, ctx)
	require.EqualValues(t, 9, c.ProxyID)
	a.Release()
	c.Release()
	d := f.acquire(t, ctx)
	require.EqualValues(t, 7, d.ProxyID)
	require.Error(t, f.pool.Probe(ctx, 24, 8))
}

func TestBPSExitLeaseIsolatedAndDrains(t *testing.T) {
	f := bpsTestPool(t, "lease", 7, 8, 9)
	ctx := context.Background()
	_, err := f.pool.Acquire(ctx, f.account)
	require.ErrorIs(t, err, ErrBPSSessionMissing)
	one := WithBPSExitSession(ctx, 21, "thread")
	a := f.acquire(t, one)
	same := f.acquire(t, one)
	require.Equal(t, a.ProxyURL, same.ProxyURL)
	otherKey := f.acquire(t, WithBPSExitSession(ctx, 22, "thread"))
	require.NotEqual(t, a.ProxyID, otherKey.ProxyID)
	otherThread := f.acquire(t, WithBPSExitSession(ctx, 21, "thread-2"))
	require.NotEqual(t, a.ProxyID, otherThread.ProxyID)
	done := a.HoldAttachment()
	a.Release()
	same.Release()
	f.now = f.now.Add(31 * time.Second)
	require.NoError(t, f.pool.Configure(ctx, 24, BPSPoolConfig{Mode: "lease", ProxyIDs: []int64{8, 9}, LeaseSeconds: 30}))
	_, err = f.pool.Acquire(one, f.account)
	require.ErrorIs(t, err, ErrBPSExitDraining)
	done()
	next := f.acquire(t, one)
	require.NotEqual(t, next.ProxyID, a.ProxyID)
}

func TestBPSExitNeverAdmitsStaleMembershipOrReusedIdentity(t *testing.T) {
	f := bpsTestPool(t, "fixed", 7)
	ctx := context.Background()
	e := f.acquire(t, ctx)
	f.proxies.rows[0].Password = "new-local-pass"
	_, err := f.pool.Acquire(ctx, f.account)
	require.ErrorIs(t, err, ErrBPSNoHealthyExit)
	require.NoError(t, f.pool.Probe(ctx, 24, 7))
	next := f.acquire(t, ctx)
	require.NotEqual(t, e.ProxyURL, next.ProxyURL)
	f.now = f.now.Add(bpsHealthTTL)
	_, err = f.pool.Acquire(ctx, f.account)
	require.ErrorIs(t, err, ErrBPSNoHealthyExit)
	require.NoError(t, f.pool.Probe(ctx, 24, 7))
	expired := f.now
	f.proxies.rows[0].ExpiresAt = &expired
	_, err = f.pool.Acquire(ctx, f.account)
	require.ErrorIs(t, err, ErrBPSNoHealthyExit)
	f.proxies.rows[0].ExpiresAt = nil
	f.proxies.beforeRead = func() { f.now = f.now.Add(bpsMembershipTTL) }
	_, err = f.pool.Acquire(ctx, f.account)
	require.ErrorIs(t, err, ErrBPSPoolStale)
	f.store.err = errors.New("database unavailable")
	_, err = f.pool.Acquire(ctx, f.account)
	require.ErrorIs(t, err, ErrBPSPoolStale)
}

func TestBPSExitTransportFailureRequiresFreshProbe(t *testing.T) {
	f := bpsTestPool(t, "fixed", 7)
	ctx := context.Background()
	e := f.acquire(t, ctx)
	e.ReportTransportFailure(context.Canceled)
	e.ReportTransportFailure(io.EOF)
	e2 := f.acquire(t, ctx)
	e2.Release()
	e.ReportTransportFailure(io.ErrUnexpectedEOF)
	_, err := f.pool.Acquire(ctx, f.account)
	require.ErrorIs(t, err, ErrBPSNoHealthyExit)
	v, err := f.pool.View(ctx, 24)
	require.NoError(t, err)
	require.Equal(t, "transport", v.Members[0].Status)
	f.pool.warm(ctx)
	_, err = f.pool.Acquire(ctx, f.account)
	require.ErrorIs(t, err, ErrBPSNoHealthyExit)
	f.now = f.now.Add(bpsHealthTTL / 2)
	f.pool.warm(ctx)
	checked := f.acquire(t, ctx)
	checked.ReportProxyAuth()
	v, err = f.pool.View(ctx, 24)
	require.NoError(t, err)
	require.Equal(t, "proxy_auth", v.Members[0].Status)
}

func TestBPSExitAccountCheckPinsOnlyRequestedAccount(t *testing.T) {
	f := bpsTestPool(t, "lease", 7, 8)
	var captured context.Context
	err := f.pool.WithAccountCheckExit(context.Background(), f.account, func(ctx context.Context) error {
		captured = ctx
		e, ok := BPSPinnedExit(ctx, f.account.ID)
		require.True(t, ok)
		require.EqualValues(t, 7, e.ProxyID)
		_, ok = BPSPinnedExit(ctx, f.account.ID+1)
		require.False(t, ok)
		return nil
	})
	require.NoError(t, err)
	_, ok := BPSPinnedExit(captured, f.account.ID)
	require.False(t, ok)
	require.Zero(t, f.active(t))
}

func TestBPSAccountExitWithoutPool(t *testing.T) {
	f := bpsTestPool(t, "fixed", 7)
	ctx := context.Background()
	f.account.ProxyID = &f.proxies.rows[1].ID
	require.NoError(t, f.pool.Remove(ctx, f.account.ID))
	fixed := f.acquire(t, ctx)
	require.EqualValues(t, 8, fixed.ProxyID)
	pinned, ok := BPSPinnedExit(fixed.Context(ctx), f.account.ID)
	require.True(t, ok)
	require.Equal(t, f.proxies.rows[1].URL(), pinned.ProxyURL)
	fixed.Release()
	f.proxies.rows[1].Status = StatusDisabled
	_, err := f.pool.Acquire(ctx, f.account)
	require.ErrorIs(t, err, ErrBPSNoHealthyExit)
	f.account.ProxyID = nil
	direct := f.acquire(t, ctx)
	require.Empty(t, direct.ProxyURL)
	direct.Release()
	f.store.err = errors.New("unavailable")
	_, err = f.pool.Acquire(ctx, f.account)
	require.ErrorIs(t, err, ErrBPSPoolStale)
}

func TestBPSConfiguredPoolRemovalDrainsSession(t *testing.T) {
	f := bpsTestPool(t, "lease", 7)
	ctx := WithBPSExitSession(context.Background(), 3, "conversation")
	active := f.acquire(t, ctx)
	done := active.HoldAttachment()
	active.Release()
	require.NoError(t, f.pool.Remove(ctx, f.account.ID))
	_, err := f.pool.Acquire(ctx, f.account)
	require.ErrorIs(t, err, ErrBPSExitDraining)
	done()
	require.Empty(t, f.acquire(t, ctx).ProxyURL)
}

func TestBPSTransientSessionDoesNotLeakLeaseBindings(t *testing.T) {
	f := bpsTestPool(t, "lease", 7, 8)
	for i := 0; i < 16; i++ {
		ctx := WithBPSExitSession(context.Background(), 5, "transient:req-"+string(rune('a'+i)))
		exit := f.acquire(t, ctx)
		require.NotZero(t, exit.ProxyID)
		exit.Release()
	}
	f.pool.mu.Lock()
	bindingCount := len(f.pool.bindings)
	f.pool.mu.Unlock()
	require.Zero(t, bindingCount)
}
