package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/google/uuid"
)

func oauth429Due(t *service.OAuth429Task) any {
	var due time.Time
	switch t.State {
	case "pending":
		due = t.NextRunAt
	case "running":
		due = t.LeaseUntil
	default:
		return nil
	}
	if t.ExpiresAt.Before(due) {
		return t.ExpiresAt
	}
	return due
}

func saveOAuth429Task(ctx context.Context, tx *sql.Tx, t *service.OAuth429Task) error {
	raw, err := json.Marshal(t)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `UPDATE oauth_429_tasks SET data=$2, due_at=$3 WHERE trigger_id=$1`, t.TriggerID, string(raw), oauth429Due(t))
	return err
}

func cancelOAuth429Task(t *service.OAuth429Task, reason string, now time.Time) {
	if n := len(t.Runs); n > 0 && t.Runs[n-1].Verdict == "started" {
		t.Runs[n-1].Verdict = "unknown"
		t.Runs[n-1].FinishedAt = now
	}
	t.State, t.Reason, t.Lease, t.LeaseUntil = "cancelled", reason, "", time.Time{}
}

func (s *oauth429Store) Claim(ctx context.Context) (*service.OAuth429Task, error) {
	var key service.OAuth429Task
	err := s.db.QueryRowContext(ctx, `SELECT trigger_id, account_id FROM oauth_429_tasks WHERE due_at<=clock_timestamp() ORDER BY due_at,trigger_id LIMIT 1`).Scan(&key.TriggerID, &key.AccountID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var claimed *service.OAuth429Task
	err = s.transition(ctx, key, true, func(_ *sql.Tx, f oauth429Fence, t *service.OAuth429Task) error {
		if t.State == "running" {
			if f.now.Before(t.LeaseUntil) {
				return nil
			}
			if n := len(t.Runs); n > 0 && t.Runs[n-1].Verdict == "started" {
				cancelOAuth429Task(t, "unconfirmed_dispatch", f.now)
				return nil
			}
		}
		if t.NeedsAnotherRun() {
			if f.cooldown.After(t.NextRunAt) {
				t.NextRunAt = f.cooldown
			}
			if f.now.Before(t.NextRunAt) {
				t.State, t.Lease, t.LeaseUntil = "pending", "", time.Time{}
				return nil
			}
		}
		t.State, t.Lease, t.LeaseUntil = "running", uuid.NewString(), f.now.Add(oauth429LeaseTime)
		claimed = t
		return nil
	})
	if err != nil {
		return nil, err
	}
	return claimed, nil
}

// Always load proof from the locked episode. The caller carries only a claim
// token; its runs, configuration and chosen actions cannot authorize writes.
func (s *oauth429Store) transition(ctx context.Context, key service.OAuth429Task, claim bool, fn func(*sql.Tx, oauth429Fence, *service.OAuth429Task) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	f, err := lockOAuth429Fence(ctx, tx, key.AccountID)
	if err != nil {
		return err
	}
	var raw []byte
	err = tx.QueryRowContext(ctx, `SELECT data FROM oauth_429_tasks WHERE trigger_id=$1 AND account_id=$2 AND due_at IS NOT NULL FOR UPDATE`, key.TriggerID, key.AccountID).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	var t service.OAuth429Task
	if err = json.Unmarshal(raw, &t); err != nil {
		return err
	}
	if err = tx.QueryRowContext(ctx, `SELECT clock_timestamp()`).Scan(&f.now); err != nil {
		return err
	}
	if !claim && (key.Lease == "" || t.State != "running" || key.Lease != t.Lease || !f.now.Before(t.LeaseUntil) || key.AccountEpoch != t.AccountEpoch || key.Revision != t.Revision || key.Generation != t.Generation || key.Model != t.Model || key.RequestModel != t.RequestModel || key.Endpoint != t.Endpoint || key.RouteHash != t.RouteHash) {
		return nil
	}
	switch {
	case f.cfg.Revision != t.Revision || f.epoch != t.AccountEpoch || !f.eligible(t.RequestModel, t.Model, t.Endpoint, t.RouteHash, t.CompactFallback):
		cancelOAuth429Task(&t, "stale_target", f.now)
	case !f.now.Before(t.ExpiresAt):
		cancelOAuth429Task(&t, "expired", f.now)
	default:
		if err = fn(tx, f, &t); err != nil {
			return err
		}
	}
	if err = saveOAuth429Task(ctx, tx, &t); err != nil {
		return err
	}
	if !claim && t.State == "complete" {
		var valid bool
		if err := tx.QueryRowContext(ctx, `SELECT clock_timestamp() < LEAST($1::timestamptz,$2::timestamptz)`, key.LeaseUntil, t.ExpiresAt).Scan(&valid); err != nil {
			return err
		}
		if !valid {
			return errors.New("review lease expired during completion")
		}
	}
	return tx.Commit()
}

func postponeOAuth429Account(ctx context.Context, tx *sql.Tx, accountID int64, at time.Time) error {
	_, err := tx.ExecContext(ctx, `UPDATE oauth_429_account_epochs SET review_not_before=GREATEST(review_not_before,$2) WHERE account_id=$1`, accountID, at)
	return err
}

func (s *oauth429Store) StartRun(ctx context.Context, key service.OAuth429Task) (*service.OAuth429Run, error) {
	var reserved *service.OAuth429Run
	err := s.transition(ctx, key, false, func(_ *sql.Tx, f oauth429Fence, t *service.OAuth429Task) error {
		if !t.NeedsAnotherRun() {
			return nil
		}
		if !service.OAuth429ProbeAllowed(ctx, f.account, t.RequestModel, t.Model) {
			cancelOAuth429Task(t, "local_admission_denied", f.now)
			return nil
		}
		if f.cooldown.After(t.NextRunAt) {
			t.NextRunAt = f.cooldown
		}
		if t.NextRunAt.After(f.now) {
			t.State, t.Lease, t.LeaseUntil = "pending", "", time.Time{}
			return nil
		}
		reserved = &service.OAuth429Run{ID: uuid.NewString(), TriggerID: t.TriggerID, StartedAt: f.now, Verdict: "started"}
		t.Runs = append(t.Runs, *reserved)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return reserved, nil
}

// DeferClaim releases only an unreserved claim. The fenced transition prevents
// stale workers from requeueing a task after another worker has taken it.
func (s *oauth429Store) DeferClaim(ctx context.Context, key service.OAuth429Task) error {
	return s.transition(ctx, key, false, func(_ *sql.Tx, f oauth429Fence, t *service.OAuth429Task) error {
		if len(t.Runs) > 0 && t.Runs[len(t.Runs)-1].Verdict == "started" {
			return nil
		}
		if f.cooldown.After(t.NextRunAt) {
			t.NextRunAt = f.cooldown
		}
		t.State, t.Lease, t.LeaseUntil = "pending", "", time.Time{}
		return nil
	})
}

func (s *oauth429Store) FinishRun(ctx context.Context, key service.OAuth429Task, result service.OAuth429Run) error {
	return s.transition(ctx, key, false, func(tx *sql.Tx, f oauth429Fence, t *service.OAuth429Task) error {
		n := len(t.Runs)
		if n == 0 {
			return nil
		}
		reserved := t.Runs[n-1]
		if reserved.Verdict != "started" || result.ID != reserved.ID || result.TriggerID != t.TriggerID || result.ResultID == "" || !result.StartedAt.Equal(reserved.StartedAt) || (!result.FinishedAt.IsZero() && result.FinishedAt.Before(reserved.StartedAt)) {
			return nil
		}
		result.FinishedAt = f.now
		for _, r := range t.Runs {
			if result.ResultID == r.ID || result.ResultID == r.ResultID {
				return nil
			}
		}
		switch result.Verdict {
		case "rate_limited":
			if result.HTTPStatus != 429 {
				return nil
			}
		case "success":
			if result.HTTPStatus < 200 || result.HTTPStatus >= 300 {
				return nil
			}
		case "auth_error", "quota", "unknown":
		default:
			return nil
		}
		t.Runs[n-1] = result
		if result.RetryAt.After(f.now) {
			if err := postponeOAuth429Account(ctx, tx, t.AccountID, result.RetryAt); err != nil {
				return err
			}
		}
		if result.Verdict != "success" && result.Verdict != "rate_limited" {
			cancelOAuth429Task(t, result.Verdict, f.now)
		} else if t.NeedsAnotherRun() {
			if result.RetryAt.After(t.NextRunAt) {
				t.NextRunAt = result.RetryAt
			}
			t.State, t.Lease, t.LeaseUntil = "pending", "", time.Time{}
		}
		return nil
	})
}

func (s *oauth429Store) Complete(ctx context.Context, key service.OAuth429Task) error {
	return s.transition(ctx, key, false, func(tx *sql.Tx, f oauth429Fence, t *service.OAuth429Task) error {
		if t.NeedsAnotherRun() || len(t.Runs) == 0 || t.Runs[len(t.Runs)-1].Verdict == "started" {
			return nil
		}
		t.Reason = t.DecisionReason()
		if t.Reason != "" {
			if err := applyOAuth429Actions(ctx, tx, t, f.cfg); err != nil {
				return err
			}
		} else {
			t.Reason = "unconfirmed_rate_limit"
		}
		t.State, t.Lease, t.LeaseUntil = "complete", "", time.Time{}
		return nil
	})
}
