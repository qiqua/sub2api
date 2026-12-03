package service

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	coderws "github.com/coder/websocket"
	"github.com/stretchr/testify/require"
)

// Track the owner across scheduler failover, upstream creation, the HTTP
// handler's deferred release, and the observer's session.closed frame.
type liveAdmissionCache struct {
	schedulerTestConcurrencyCache
	mu             sync.Mutex
	regular        string
	live           string
	reserved       string
	failRefresh    bool
	regularRefresh int
	liveRefresh    int
}

func (c *liveAdmissionCache) TryAPIKeyAdmission(_ context.Context, _ int64, owner string, _, _ int, _ bool) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.regular != "" || c.live != "" {
		return 0, nil
	}
	c.regular = owner
	return 1, nil
}

func (c *liveAdmissionCache) RefreshAPIKeyAdmission(_ context.Context, _ int64, owner string, _ int) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.regularRefresh++
	if c.failRefresh || owner != c.regular {
		return -1, nil
	}
	return 1, nil
}

func (c *liveAdmissionCache) ReleaseAPIKeyAdmission(_ context.Context, _ int64, owner string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if owner == c.regular {
		c.regular = ""
	}
	return nil
}

func (c *liveAdmissionCache) AcquireLiveLease(_ context.Context, _ int64, _ int, _ int64, _ int, keyID int64, id string, _ bool) (bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if keyID != 0 || c.reserved != "" || c.regular == "" {
		return false, nil
	}
	c.reserved = id
	return true, nil
}

func (c *liveAdmissionCache) TransferLiveLease(_ context.Context, _, _, keyID int64, id, owner string, limited bool) (bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if keyID != 22 || !limited || c.reserved != id || owner != c.regular || c.live != "" {
		return false, nil
	}
	c.regular, c.live = "", id
	return true, nil
}

func (c *liveAdmissionCache) RefreshLiveLease(_ context.Context, _, _, keyID int64, id string) (bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.liveRefresh++
	return !c.failRefresh && id == c.reserved && (keyID == 0 || id == c.live), nil
}

func (c *liveAdmissionCache) ReleaseLiveLease(_ context.Context, _, _, _ int64, id string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.reserved == id {
		c.reserved = ""
	}
	if c.live == id {
		c.live = ""
	}
	return nil
}

type liveAdmissionUpstream struct {
	liveHTTPUpstreamStub
	attempts []int64
}

func (s *liveAdmissionUpstream) Do(req *http.Request, proxy string, accountID int64, concurrency int) (*http.Response, error) {
	s.attempts = append(s.attempts, accountID)
	if len(s.attempts) == 1 {
		return nil, errors.New("account proxy unavailable")
	}
	return s.liveHTTPUpstreamStub.Do(req, proxy, accountID, concurrency)
}

func TestLiveCreateTransfersOneKeyAdmissionAcrossFailover(t *testing.T) {
	resetOpenAIAdvancedSchedulerSettingCacheForTest()
	groupID := int64(44)
	account := Account{ID: 10, Platform: PlatformOpenAI, Type: AccountTypeOAuth, Status: StatusActive, Schedulable: true, Concurrency: 2,
		Credentials: map[string]any{"access_token": "test-token", "chatgpt_account_id": "acct_test"}, GroupIDs: []int64{groupID}}
	other := account
	other.ID++
	store := &liveTestStore{GatewayCache: &schedulerTestGatewayCache{}}
	cache := &liveAdmissionCache{}
	upstream := &liveAdmissionUpstream{}
	conn := newLiveTestFrameConn()
	cfg := &config.Config{JWT: config.JWTConfig{Secret: "live-admission-test"}}
	gateway := &OpenAIGatewayService{
		cfg: cfg, cache: store, accountRepo: schedulerTestOpenAIAccountRepo{accounts: []Account{account, other}},
		httpUpstream: upstream, openaiWSPassthroughDialer: &liveTestDialer{conn: conn},
		concurrencyService: NewConcurrencyService(cache), liveAttestation: liveAttestationStub{header: "test"},
		liveAttestationCipher: newLiveAttestationCipher(cfg),
	}
	ctx := context.Background()
	l, err := gateway.concurrencyService.AcquireAPIKeyAdmission(ctx, 22, 1, 0, time.Second)
	require.NoError(t, err)
	defer l.Release()
	request := &LiveCallRequest{SDP: "v=0\r\n", Session: []byte(`{"model":"gpt-live"}`)}
	identity := LiveCallIdentity{UserID: 33, APIKeyID: 22, GroupID: &groupID}
	created, err := gateway.CreateLiveCall(l.Context(), request, identity, 2)
	require.NoError(t, err)
	require.Equal(t, "call_test", created.CallID)
	require.ElementsMatch(t, []int64{10, 11}, upstream.attempts)
	_, err = gateway.CreateLiveCall(l.Context(), request, identity, 2)
	require.ErrorIs(t, err, ErrAPIKeyAdmissionLeaseLost)
	require.Len(t, upstream.attempts, 2)
	l.Release()
	_, err = gateway.concurrencyService.AcquireAPIKeyAdmission(ctx, 22, 1, 0, time.Second)
	require.ErrorIs(t, err, ErrAPIKeyConcurrencyLimit)
	conn.reads <- liveTestFrame{messageType: coderws.MessageText, payload: []byte(`{"type":"session.closed"}`)}
	require.Eventually(t, func() bool {
		cache.mu.Lock()
		defer cache.mu.Unlock()
		return cache.live == "" && cache.reserved == "" && cache.regular == ""
	}, 2*time.Second, time.Millisecond)
}

func TestAPIKeyAdmissionRenewsThenCancelsOnLeaseLoss(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		cache := &liveAdmissionCache{}
		svc := NewConcurrencyService(cache)
		parent := context.Background()
		l, err := svc.AcquireAPIKeyAdmission(parent, 22, 1, 0, time.Second)
		require.NoError(t, err)
		defer l.Release()
		synctest.Wait()
		time.Sleep(2*apiKeyLeaseRefreshInterval + time.Second)
		synctest.Wait()
		require.NoError(t, l.Context().Err())
		require.Equal(t, 2, cache.regularRefresh)
		cache.failRefresh = true
		<-l.Context().Done()
		require.ErrorIs(t, context.Cause(l.Context()), ErrAPIKeyAdmissionLeaseLost)
		require.NoError(t, parent.Err())
	})
}

func TestLiveLeaseLossCancelsWhileWaitingForUpstream(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		cache := &liveAdmissionCache{reserved: "create"}
		gateway := &OpenAIGatewayService{concurrencyService: NewConcurrencyService(cache)}
		ctx, stop := gateway.maintainLiveLease(context.Background(), &LiveCallRecord{LeaseID: "create"})
		defer stop()
		synctest.Wait()
		time.Sleep(liveLeaseRefreshInterval + time.Second)
		synctest.Wait()
		require.Equal(t, 1, cache.liveRefresh)
		require.NoError(t, ctx.Err())
		cache.failRefresh = true
		<-ctx.Done()
		require.ErrorIs(t, context.Cause(ctx), ErrLiveUnavailable)
	})
}
