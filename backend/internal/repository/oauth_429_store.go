package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"github.com/Wei-Shaw/sub2api/internal/service"
)

type oauth429Store struct{ db *sql.DB }

func NewOAuth429Repository(db *sql.DB) service.OAuth429Repository {
	return &oauth429Store{db: db}
}

func scanOAuth429Config(row *sql.Row) (service.OAuth429Config, time.Time, string, error) {
	cfg := service.DefaultOAuth429Config()
	var raw []byte
	var revision int64
	var since time.Time
	var fallback string
	if err := row.Scan(&raw, &revision, &since, &fallback); err != nil {
		return cfg, since, fallback, err
	}
	err := json.Unmarshal(raw, &cfg)
	cfg.Revision = revision
	return cfg, since, fallback, err
}

const oauth429ConfigQuery = `SELECT config, revision, valid_since, compact_fallback FROM oauth_429_config WHERE singleton`

func (s *oauth429Store) Config(ctx context.Context) (service.OAuth429Config, error) {
	cfg, _, _, err := scanOAuth429Config(s.db.QueryRowContext(ctx, oauth429ConfigQuery))
	return cfg, err
}

func (s *oauth429Store) SetCompactRoute(ctx context.Context, fallback string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.ExecContext(ctx, `UPDATE oauth_429_config SET compact_fallback=$1, revision=revision+1,
		valid_since=GREATEST(clock_timestamp(), valid_since+interval '1 microsecond') WHERE singleton AND compact_fallback<>$1`, strings.TrimSpace(fallback))
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n > 0 {
		if _, err := tx.ExecContext(ctx, `UPDATE oauth_429_tasks SET data=oauth_429_cancel(data,'route_changed'),due_at=NULL WHERE due_at IS NOT NULL`); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *oauth429Store) SaveConfig(ctx context.Context, cfg service.OAuth429Config) (service.OAuth429Config, error) {
	if adminaccess.RestrictedFromContext(ctx) != nil {
		return service.OAuth429Config{}, errors.New("global OAuth 429 policy requires unrestricted administration")
	}
	if err := cfg.Validate(); err != nil {
		return service.OAuth429Config{}, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return service.OAuth429Config{}, err
	}
	defer func() { _ = tx.Rollback() }()
	current, _, _, err := scanOAuth429Config(tx.QueryRowContext(ctx, oauth429ConfigQuery+` FOR UPDATE`))
	if err != nil {
		return service.OAuth429Config{}, err
	}
	if current.Revision != cfg.Revision {
		return service.OAuth429Config{}, service.ErrOAuth429RevisionConflict
	}
	if err := validateOAuth429Groups(ctx, tx, cfg.GroupIDs); err != nil {
		return service.OAuth429Config{}, err
	}
	cfg.Revision++
	raw, err := json.Marshal(cfg)
	if err != nil {
		return service.OAuth429Config{}, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE oauth_429_config SET config=$1, revision=$2,
		valid_since=GREATEST(clock_timestamp(), valid_since+interval '1 microsecond') WHERE singleton`, string(raw), cfg.Revision); err != nil {
		return service.OAuth429Config{}, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE oauth_429_tasks SET data=oauth_429_cancel(data,'config_changed'),due_at=NULL WHERE due_at IS NOT NULL`); err != nil {
		return service.OAuth429Config{}, err
	}
	if err := tx.Commit(); err != nil {
		return service.OAuth429Config{}, err
	}
	return cfg, nil
}

func (s *oauth429Store) History(ctx context.Context, limit, offset int) ([]service.OAuth429Task, error) {
	if limit <= 0 {
		limit = 20
	}
	rows, err := s.db.QueryContext(ctx, `SELECT data FROM oauth_429_tasks ORDER BY triggered_at DESC, trigger_id DESC LIMIT $1 OFFSET $2`, min(limit, 200), max(offset, 0))
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	tasks := make([]service.OAuth429Task, 0)
	for rows.Next() {
		var raw []byte
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		var t service.OAuth429Task
		if err := json.Unmarshal(raw, &t); err != nil {
			return nil, err
		}
		t.Lease = ""
		tasks = append(tasks, t)
	}
	return tasks, rows.Err()
}

// All review transitions acquire config, account, proxy, epoch, then the
// episode row. Administrative changes hold the corresponding lock through
// commit, including change-and-change-back transitions between probe calls.
type oauth429Fence struct {
	cfg      service.OAuth429Config
	account  *service.Account
	epoch    int64
	since    time.Time
	now      time.Time
	cooldown time.Time
	fallback string
}

func lockOAuth429Fence(ctx context.Context, tx *sql.Tx, id int64) (oauth429Fence, error) {
	var f oauth429Fence
	var err error
	f.cfg, f.since, f.fallback, err = scanOAuth429Config(tx.QueryRowContext(ctx, oauth429ConfigQuery+` FOR SHARE`))
	if err != nil || !f.cfg.Enabled {
		return f, err
	}
	a := &service.Account{ID: id}
	var credentials, extra []byte
	err = tx.QueryRowContext(ctx, `SELECT name, platform, type, schedulable, status, concurrency,
		expires_at, auto_pause_on_expired, credentials, extra, proxy_id, rate_limit_reset_at, overload_until, temp_unschedulable_until
		FROM accounts WHERE id=$1 AND parent_account_id IS NULL AND deleted_at IS NULL FOR UPDATE`, id).
		Scan(&a.Name, &a.Platform, &a.Type, &a.Schedulable, &a.Status, &a.Concurrency, &a.ExpiresAt, &a.AutoPauseOnExpired,
			&credentials, &extra, &a.ProxyID, &a.RateLimitResetAt, &a.OverloadUntil, &a.TempUnschedulableUntil)
	if errors.Is(err, sql.ErrNoRows) {
		return f, nil
	}
	if err != nil {
		return f, err
	}
	if err := json.Unmarshal(credentials, &a.Credentials); err != nil {
		return f, err
	}
	if err := json.Unmarshal(extra, &a.Extra); err != nil {
		return f, err
	}
	if a.ProxyID != nil {
		p := &service.Proxy{ID: *a.ProxyID}
		err := tx.QueryRowContext(ctx, `SELECT protocol, host, port, COALESCE(username,''), COALESCE(password,''), status, expires_at
			FROM proxies WHERE id=$1 AND deleted_at IS NULL FOR SHARE`, p.ID).
			Scan(&p.Protocol, &p.Host, &p.Port, &p.Username, &p.Password, &p.Status, &p.ExpiresAt)
		if errors.Is(err, sql.ErrNoRows) {
			return f, nil
		}
		if err != nil {
			return f, err
		}
		a.Proxy = p
	}
	var epochSince time.Time
	var notBefore *time.Time
	if err := tx.QueryRowContext(ctx, `SELECT epoch,valid_since,clock_timestamp(),review_not_before FROM oauth_429_account_epochs WHERE account_id=$1 FOR UPDATE`, id).
		Scan(&f.epoch, &epochSince, &f.now, &notBefore); err != nil {
		return f, err
	}
	if epochSince.After(f.since) {
		f.since = epochSince
	}
	for _, deadline := range []*time.Time{notBefore, a.RateLimitResetAt, a.OverloadUntil, a.TempUnschedulableUntil} {
		if deadline != nil && deadline.After(f.cooldown) {
			f.cooldown = *deadline
		}
	}
	f.account = a
	return f, nil
}

func (f oauth429Fence) eligible(requestModel, model, endpoint, hash, fallback string) bool {
	a := f.account
	return a != nil && f.cfg.Enabled && a.Platform == service.PlatformOpenAI && a.Type == service.AccountTypeOAuth && a.Schedulable &&
		a.Status == service.StatusActive && a.Concurrency > 0 && (!a.AutoPauseOnExpired || a.ExpiresAt == nil || a.ExpiresAt.After(f.now)) &&
		(a.Proxy == nil || (a.Proxy.IsActive() && !a.Proxy.IsExpired(f.now))) && (!a.SupportsAccountQuota() || !a.IsQuotaExceeded()) &&
		(!strings.HasSuffix(endpoint, "/compact") || fallback == f.fallback) && hash != "" &&
		hash == service.OAuth429RouteHash(a) && service.OAuth429RouteMatches(a, requestModel, model, endpoint, f.fallback)
}
