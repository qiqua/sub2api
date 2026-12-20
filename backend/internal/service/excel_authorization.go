package service

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"time"
)

var (
	ErrExcelConflict    = errors.New("authorization for Excel changed; reload the account")
	ErrExcelRejected    = errors.New("authorization for Excel was rejected; authorize this account again")
	ErrExcelUnavailable = errors.New("authorization for Excel is unavailable")
	ErrExcelConsent     = errors.New("authorization for Excel requires an eligible account, explicit consent and an approved deployment client")
)

const excelPolicyKey = "excel_bps_policy"

type ExcelGrantRow struct {
	Version                                     int64
	Ciphertext, State, AccountID, UserID, Fence string
	ExpiresAt                                   time.Time
}

type ExcelProbeClaim struct {
	AccountID, Version int64
	Model              string
}

type ExcelEvent struct {
	Event string    `json:"event"`
	At    time.Time `json:"at"`
}

type ExcelPolicy struct {
	Enabled         bool  `json:"enabled"`
	AutoDisable403  bool  `json:"auto_disable_403"`
	AutoMoveOn403   bool  `json:"auto_move_on_403"`
	RecoveryProbe   bool  `json:"recovery_probe"`
	RecoveryGroupID int64 `json:"recovery_group_id"`
}

type ExcelPolicyPatch struct {
	Enabled         *bool  `json:"enabled"`
	AutoDisable403  *bool  `json:"auto_disable_403"`
	AutoMoveOn403   *bool  `json:"auto_move_on_403"`
	RecoveryProbe   *bool  `json:"recovery_probe"`
	RecoveryGroupID *int64 `json:"recovery_group_id"`
}

type ExcelStore interface {
	Load(context.Context, int64) (*ExcelGrantRow, error)
	Save(context.Context, int64, int64, ExcelGrantRow, string) error
	History(context.Context, int64) ([]ExcelEvent, error)
	Preparation(context.Context, int64) (ExcelPreparation, error)
	PutPending(context.Context, int64, int64, string, string, time.Time) error
	TakePending(context.Context, int64, int64, string) (string, error)
	WithRefreshLock(context.Context, int64, func(context.Context) error) error
	Disable403(context.Context, int64, int64, string, string, bool) error
	ClaimProbes(context.Context, int) ([]ExcelProbeClaim, error)
	ClaimProbe(context.Context, int64) (ExcelProbeClaim, error)
	BeginProbe(context.Context, ExcelProbeClaim) error
	Recover(context.Context, int64, int64) error
	UpdatePolicy(context.Context, ExcelPolicyPatch) (ExcelPolicy, error)
}

type ExcelRouteGrant struct {
	AccessToken       string `json:"-"`
	SearchAccessToken string `json:"-"`
	AccountID         string `json:"-"`
	UserID            string `json:"-"`
	Version           int64  `json:"-"`
	Fence             string `json:"-"`
}

type ExcelProber interface {
	ProbeExcel(context.Context, *Account, ExcelRouteGrant, string) error
}

type ExcelAuthorizationService struct {
	store          ExcelStore
	accounts       AccountRepository
	settings       SettingRepository
	cipher         SecretEncryptor
	provider       *excelProvider
	probe          ExcelProber
	probeExit      func(context.Context, *Account, func(context.Context) error) error
	validateGroups func(context.Context, []int64) error
	workerMu       sync.Mutex
	cancel         context.CancelFunc
	done           chan struct{}
}

func NewExcelAuthorizationService(store ExcelStore, accounts AccountRepository, settings SettingRepository, encryptor SecretEncryptor) *ExcelAuthorizationService {
	return &ExcelAuthorizationService{store: store, accounts: accounts, settings: settings, cipher: encryptor, provider: newExcelProviderFromEnv()}
}

// SetProbe wires the already-constructed gateway before Start and before accepting requests.
func (s *ExcelAuthorizationService) SetProbe(p ExcelProber) { s.probe = p }

func (s *ExcelAuthorizationService) Policy(ctx context.Context) (p ExcelPolicy, err error) {
	raw, err := s.settings.GetValue(ctx, excelPolicyKey)
	if errors.Is(err, ErrSettingNotFound) {
		return p, nil
	}
	if err != nil || json.Unmarshal([]byte(raw), &p) != nil {
		return ExcelPolicy{}, ErrExcelUnavailable
	}
	return p, nil
}

func (s *ExcelAuthorizationService) UpdatePolicy(ctx context.Context, patch ExcelPolicyPatch) (ExcelPolicy, error) {
	if patch.RecoveryGroupID != nil && *patch.RecoveryGroupID < 0 {
		return ExcelPolicy{}, ErrExcelConsent
	}
	return s.store.UpdatePolicy(ctx, patch)
}

// The encrypted envelope binds ciphertext to its purpose and local record, independently of the OAuth identity claims.
type excelEnvelope[T any] struct {
	Purpose string
	LocalID int64
	Value   T
}

func sealExcel[T any](cipher SecretEncryptor, purpose string, id int64, value T) (string, error) {
	b, err := json.Marshal(excelEnvelope[T]{purpose, id, value})
	if err != nil || cipher == nil {
		return "", ErrExcelUnavailable
	}
	ct, err := cipher.Encrypt(string(b))
	if err != nil || ct == "" {
		return "", ErrExcelUnavailable
	}
	return ct, nil
}

func openExcel[T any](cipher SecretEncryptor, purpose string, id int64, ct string) (T, error) {
	var out excelEnvelope[T]
	if cipher == nil || ct == "" {
		return out.Value, ErrExcelUnavailable
	}
	b, err := cipher.Decrypt(ct)
	if err != nil || json.Unmarshal([]byte(b), &out) != nil || out.Purpose != purpose || out.LocalID != id {
		var zero T
		return zero, ErrExcelUnavailable
	}
	return out.Value, nil
}

func excelRandom() (string, error) {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", ErrExcelUnavailable
	}
	return base64.RawURLEncoding.EncodeToString(b[:]), nil
}

func excelStateDigest(state string) string {
	h := sha256.Sum256([]byte(state))
	return base64.RawURLEncoding.EncodeToString(h[:])
}

type excelPending struct {
	Actor, Version                           int64
	Digest, Verifier, Nonce, Workspace, User string
	Until                                    time.Time
}

func (s *ExcelAuthorizationService) mayAuthorize(ctx context.Context, id int64) (*Account, error) {
	if s.provider == nil || s.cipher == nil {
		return nil, ErrExcelConsent
	}
	policy, err := s.Policy(ctx)
	if err != nil {
		return nil, err
	}
	if !policy.Enabled {
		return nil, ErrExcelConsent
	}
	a, err := s.accounts.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if !ExcelEligible(a) || a.GetChatGPTAccountID() == "" || a.GetChatGPTUserID() == "" {
		return nil, ErrExcelConsent
	}
	return a, nil
}

func (s *ExcelAuthorizationService) Begin(ctx context.Context, id, actor int64, consent bool) (string, error) {
	if actor <= 0 || !consent {
		return "", ErrExcelConsent
	}
	a, err := s.mayAuthorize(ctx, id)
	if err != nil {
		return "", err
	}
	row, err := s.store.Load(ctx, id)
	if err != nil {
		return "", err
	}
	state, err := excelRandom()
	if err != nil {
		return "", err
	}
	verifier, err := excelRandom()
	if err != nil {
		return "", err
	}
	nonce, err := excelRandom()
	if err != nil {
		return "", err
	}
	p := excelPending{Actor: actor, Digest: excelStateDigest(state), Verifier: verifier, Nonce: nonce, Workspace: a.GetChatGPTAccountID(), User: a.GetChatGPTUserID(), Until: time.Now().Add(8 * time.Minute)}
	if row != nil {
		p.Version = row.Version
	}
	ct, err := sealExcel(s.cipher, "excel-pkce-v1", id, p)
	if err != nil {
		return "", err
	}
	if err = s.store.PutPending(ctx, id, actor, p.Digest, ct, p.Until); err != nil {
		return "", err
	}
	return s.provider.authorize(state, verifier, nonce), nil
}

func excelProviderContext(ctx context.Context, a *Account) (context.Context, error) {
	// A request-pinned BPS exit is authoritative even when the account's legacy
	// proxy relation is stale or absent.
	if _, ok := BPSPinnedExit(ctx, a.ID); ok {
		return excelProviderProxyContext(ctx, a.ID, ""), nil
	}
	var proxy string
	if a.ProxyID != nil && *a.ProxyID > 0 {
		if a.Proxy == nil || a.Proxy.ID != *a.ProxyID {
			return nil, ErrExcelUnavailable
		}
		proxy = a.Proxy.URL()
	}
	return excelProviderProxyContext(ctx, a.ID, proxy), nil
}

func (s *ExcelAuthorizationService) Complete(ctx context.Context, id, actor int64, state, code string) error {
	if actor <= 0 || len(state) != 43 || strings.TrimSpace(code) == "" || len(code) > 8192 {
		return ErrExcelConsent
	}
	digest := excelStateDigest(state)
	ct, err := s.store.TakePending(ctx, id, actor, digest)
	if err != nil {
		return err
	}
	p, err := openExcel[excelPending](s.cipher, "excel-pkce-v1", id, ct)
	if err != nil || p.Actor != actor || p.Digest != digest || !time.Now().Before(p.Until) {
		return ErrExcelConsent
	}
	a, err := s.mayAuthorize(ctx, id)
	if err != nil {
		return err
	}
	if a.GetChatGPTAccountID() != p.Workspace || a.GetChatGPTUserID() != p.User {
		return ErrExcelConflict
	}
	var t excelTokens
	exchange := func(runCtx context.Context) error {
		providerCtx, ctxErr := excelProviderContext(runCtx, a)
		if ctxErr != nil {
			return ctxErr
		}
		var exErr error
		t, exErr = s.provider.exchange(providerCtx, code, p.Verifier, p.Nonce)
		return exErr
	}
	if s.probeExit != nil {
		err = s.probeExit(ctx, a, exchange)
	} else {
		err = exchange(ctx)
	}
	if err == nil && (!s.provider.accepts(t) || t.AccountID != p.Workspace || t.UserID != p.User) {
		err = ErrExcelRejected
	}
	if err != nil {
		// A failed replacement must not discard an existing independent grant.
		if p.Version == 0 && (errors.Is(err, ErrExcelRejected) || errors.Is(err, errExcelGrant)) {
			if writeErr := s.store.Save(ctx, id, 0, ExcelGrantRow{State: "rejected", AccountID: p.Workspace, UserID: p.User}, "rejected"); writeErr != nil {
				return writeErr
			}
			return ErrExcelRejected
		}
		return err
	}
	return s.saveTokens(ctx, id, p.Version, "ready", t, "authorized")
}

func (s *ExcelAuthorizationService) saveTokens(ctx context.Context, id, version int64, state string, t excelTokens, event string) error {
	ct, err := sealExcel(s.cipher, "excel-grant-v1", id, t)
	if err != nil {
		return err
	}
	return s.store.Save(ctx, id, version, ExcelGrantRow{State: state, Ciphertext: ct, AccountID: t.AccountID, UserID: t.UserID, ExpiresAt: t.ExpiresAt}, event)
}

func (s *ExcelAuthorizationService) Revoke(ctx context.Context, id int64) error {
	a, err := s.accounts.GetByID(ctx, id)
	if err != nil {
		return err
	}
	r, err := s.store.Load(ctx, id)
	if err != nil {
		return err
	}
	var version int64
	if r != nil {
		version = r.Version
	}
	return s.store.Save(ctx, id, version, ExcelGrantRow{State: "revoked", AccountID: a.GetChatGPTAccountID(), UserID: a.GetChatGPTUserID()}, "revoked")
}

func (s *ExcelAuthorizationService) Reject(ctx context.Context, id, version int64) error {
	r, err := s.store.Load(ctx, id)
	if err != nil {
		return err
	}
	if r == nil || r.Version != version {
		return ErrExcelConflict
	}
	return s.store.Save(ctx, id, version, ExcelGrantRow{State: "rejected", AccountID: r.AccountID, UserID: r.UserID}, "rejected")
}

func (s *ExcelAuthorizationService) Forbidden(ctx context.Context, id, version int64, fence, model string) error {
	// Composite groups require the deployment's binding guard. The transaction
	// checks the destination against the dispatch fence before changing membership.
	allowComposite := false
	if s.validateGroups != nil {
		a, err := s.accounts.GetByID(ctx, id)
		if err == nil && ExcelEligible(a) && excelEnabled(a, "openai_excel_bps_auto_move_on_403") {
			target, ok := excelGroupID(a.Extra["openai_excel_bps_403_target_group_id"])
			allowComposite = ok && target > 0 && s.validateGroups(ctx, []int64{target}) == nil
		}
	}
	return s.store.Disable403(ctx, id, version, fence, model, allowComposite)
}

func excelIdentityMatches(a *Account, r *ExcelGrantRow) bool {
	return ExcelEligible(a) && r != nil && r.AccountID != "" && r.UserID != "" && r.AccountID == a.GetChatGPTAccountID() && r.UserID == a.GetChatGPTUserID()
}

func (s *ExcelAuthorizationService) readTokens(a *Account, r *ExcelGrantRow) (excelTokens, error) {
	t, err := openExcel[excelTokens](s.cipher, "excel-grant-v1", a.ID, r.Ciphertext)
	if err != nil {
		return excelTokens{}, err
	}
	if !excelIdentityMatches(a, r) || t.AccountID != r.AccountID || t.UserID != r.UserID || !s.provider.accepts(t) {
		return excelTokens{}, ErrExcelRejected
	}
	return t, nil
}

func (s *ExcelAuthorizationService) grant(t excelTokens, r *ExcelGrantRow) *ExcelRouteGrant {
	g := &ExcelRouteGrant{AccessToken: t.AccessToken, AccountID: t.AccountID, UserID: t.UserID, Version: r.Version, Fence: r.Fence}
	if s.provider.authorizesSearch(t) {
		g.SearchAccessToken = t.AccessToken
	}
	return g
}

// Resolve is called after ordinary scheduling and permissions. An unprepared account remains on its native path.
func (s *ExcelAuthorizationService) Resolve(ctx context.Context, a *Account, model, mode string) (*ExcelRouteGrant, error) {
	if s == nil || s.provider == nil || !ExcelModelCandidate(a, model, mode) {
		return nil, nil
	}
	p, err := s.Policy(ctx)
	if err != nil {
		return nil, err
	}
	if !p.Enabled {
		return nil, nil
	}
	fresh, err := s.accounts.GetByID(ctx, a.ID)
	if err != nil {
		return nil, err
	}
	if !ExcelModelCandidate(fresh, model, mode) || a.GetChatGPTAccountID() != fresh.GetChatGPTAccountID() || a.GetChatGPTUserID() != fresh.GetChatGPTUserID() {
		return nil, nil
	}
	r, err := s.store.Load(ctx, a.ID)
	if err != nil {
		return nil, err
	}
	if r == nil || r.State != "ready" || !excelIdentityMatches(fresh, r) {
		return nil, nil
	}
	return s.usableGrant(ctx, fresh, r)
}

func (s *ExcelAuthorizationService) usableGrant(ctx context.Context, a *Account, row *ExcelGrantRow) (*ExcelRouteGrant, error) {
	t, err := s.readTokens(a, row)
	if err != nil {
		return nil, err
	}
	if t.ExpiresAt.After(time.Now().Add(time.Minute)) {
		return s.grant(t, row), nil
	}
	var grant *ExcelRouteGrant
	err = s.store.WithRefreshLock(ctx, a.ID, func(locked context.Context) error {
		r, err := s.store.Load(locked, a.ID)
		if err != nil {
			return err
		}
		if r == nil || r.State != row.State || r.Fence != row.Fence || (r.State == "forbidden" && r.Version != row.Version) {
			return ErrExcelConflict
		}
		t, err := s.readTokens(a, r)
		if err != nil {
			return err
		}
		if t.ExpiresAt.After(time.Now().Add(time.Minute)) {
			grant = s.grant(t, r)
			return nil
		}
		providerCtx, err := excelProviderContext(locked, a)
		if err != nil {
			return err
		}
		next, err := s.provider.refresh(providerCtx, t)
		if err == nil && (!s.provider.accepts(next) || next.AccountID != t.AccountID || next.UserID != t.UserID) {
			err = ErrExcelRejected
		}
		if errors.Is(err, ErrExcelRejected) || errors.Is(err, errExcelGrant) {
			if writeErr := s.Reject(locked, a.ID, r.Version); writeErr != nil {
				return writeErr
			}
			return ErrExcelRejected
		}
		if err != nil {
			return err
		}
		if err = s.saveTokens(locked, a.ID, r.Version, r.State, next, "refreshed"); err != nil {
			return err
		}
		saved, err := s.store.Load(locked, a.ID)
		if err != nil {
			return err
		}
		if saved == nil || saved.Version != r.Version+1 || saved.State != r.State || saved.Fence != r.Fence {
			return ErrExcelConflict
		}
		grant = s.grant(next, saved)
		return nil
	})
	if errors.Is(err, ErrExcelConflict) {
		latest, loadErr := s.store.Load(ctx, a.ID)
		if loadErr == nil && latest != nil && latest.State == row.State && latest.Fence == row.Fence {
			current, tokenErr := s.readTokens(a, latest)
			if tokenErr == nil && current.ExpiresAt.After(time.Now()) {
				return s.grant(current, latest), nil
			}
		}
	}
	return grant, err
}
