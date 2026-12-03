package repository

import (
	"context"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"sort"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/google/uuid"
)

const (
	oauth429WindowSize = 200
	oauth429DedupLimit = 8192
	oauth429Lifetime   = 10 * time.Minute
	oauth429LeaseTime  = 4 * time.Minute
)

type oauth429Sample struct {
	At      time.Time `json:"at"`
	RetryAt time.Time `json:"retry_at"`
	Status  int       `json:"status"`
}

// Retain request identities for the full retry horizon, independently of the
// 200-entry statistics window. At capacity, drop new samples without evicting
// a live identity. The account row lock serializes this across gateways.
func rememberOAuth429(ctx context.Context, tx *sql.Tx, o service.OAuth429Observation) (bool, error) {
	if _, err := tx.ExecContext(ctx, `DELETE FROM oauth_429_request_dedup WHERE account_id=$1 AND model=$2 AND expires_at<=clock_timestamp()`, o.AccountID, o.Model); err != nil {
		return false, err
	}
	result, err := tx.ExecContext(ctx, `INSERT INTO oauth_429_request_dedup(account_id,model,request_hash,expires_at)
		SELECT $1,$2,$3,clock_timestamp()+interval '1 hour' WHERE
		(SELECT count(*) FROM oauth_429_request_dedup WHERE account_id=$1 AND model=$2)<$4
		ON CONFLICT DO NOTHING`, o.AccountID, o.Model, o.Request, oauth429DedupLimit)
	if err != nil {
		return false, err
	}
	n, err := result.RowsAffected()
	return n == 1, err
}

func (s *oauth429Store) Observe(ctx context.Context, o service.OAuth429Observation) error {
	if o.AccountID <= 0 || len(o.Model) == 0 || len(o.Model) > 256 || len(o.RequestModel) == 0 || len(o.RequestModel) > 256 ||
		len(o.Request) != 64 || o.Status < 200 || o.Status > 599 || o.StartedAt.IsZero() || o.StartedAt.After(o.At) {
		return nil
	}
	if _, err := hex.DecodeString(o.Request); err != nil {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	f, err := lockOAuth429Fence(ctx, tx, o.AccountID)
	if err != nil {
		return err
	}
	if o.Revision != f.cfg.Revision || o.StartedAt.Before(f.since) || o.At.After(f.now) || o.At.Before(f.now.Add(-time.Hour)) ||
		!f.eligible(o.RequestModel, o.Model, o.Endpoint, o.RouteHash, o.CompactFallback) {
		return nil
	}
	if o.RetryAt.After(f.cooldown) && o.RetryAt.After(f.now) {
		if err := postponeOAuth429Account(ctx, tx, o.AccountID, o.RetryAt); err != nil {
			return err
		}
		f.cooldown = o.RetryAt
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO oauth_429_windows(account_id,model,revision,epoch) VALUES($1,$2,$3,$4) ON CONFLICT DO NOTHING`, o.AccountID, o.Model, o.Revision, f.epoch); err != nil {
		return err
	}
	fresh, err := rememberOAuth429(ctx, tx, o)
	if err != nil {
		return err
	}
	if !fresh {
		return tx.Commit()
	}
	var active []byte
	err = tx.QueryRowContext(ctx, `SELECT data FROM oauth_429_tasks WHERE account_id=$1 AND model=$2 AND due_at IS NOT NULL FOR UPDATE`, o.AccountID, o.Model).Scan(&active)
	switch {
	case err == nil:
		// A later physical response can push out dispatch even after a worker
		// claims the task. StartRun rechecks this under the same locks.
		if o.RetryAt.After(f.now) {
			var task service.OAuth429Task
			if err := json.Unmarshal(active, &task); err != nil {
				return err
			}
			if o.RetryAt.After(task.NextRunAt) {
				task.NextRunAt = o.RetryAt
				if err := saveOAuth429Task(ctx, tx, &task); err != nil {
					return err
				}
			}
		}
		return tx.Commit()
	case !errors.Is(err, sql.ErrNoRows):
		return err
	}
	var revision, epoch, generation int64
	var armed bool
	var raw []byte
	err = tx.QueryRowContext(ctx, `SELECT revision,epoch,generation,armed,samples FROM oauth_429_windows WHERE account_id=$1 AND model=$2 FOR UPDATE`, o.AccountID, o.Model).
		Scan(&revision, &epoch, &generation, &armed, &raw)
	if err != nil {
		return err
	}
	var samples []oauth429Sample
	if o.Revision == revision && epoch == f.epoch {
		if err := json.Unmarshal(raw, &samples); err != nil {
			return err
		}
		cutoff := f.now.Add(-time.Hour)
		first := sort.Search(len(samples), func(i int) bool { return !samples[i].At.Before(cutoff) })
		samples = samples[first:]
	} else {
		armed = true
	}
	at := sort.Search(len(samples), func(i int) bool { return samples[i].At.After(o.At) })
	samples = append(samples, oauth429Sample{})
	copy(samples[at+1:], samples[at:])
	samples[at] = oauth429Sample{At: o.At, RetryAt: o.RetryAt, Status: o.Status}
	if len(samples) > oauth429WindowSize {
		samples = samples[len(samples)-oauth429WindowSize:]
	}
	failures, limited := 0, 0
	next := f.now
	if f.cooldown.After(next) {
		next = f.cooldown
	}
	for _, sample := range samples {
		if sample.Status >= 400 {
			failures++
		}
		if sample.Status == 429 {
			limited++
		}
		if sample.RetryAt.After(next) {
			next = sample.RetryAt
		}
	}
	if len(samples) >= f.cfg.MinSamples {
		pressure := failures > 0 && failures*100 >= len(samples)*f.cfg.ErrorPercent && limited*100 >= failures*f.cfg.RateLimitPercent
		if pressure && armed {
			generation++
			t := service.OAuth429Task{AccountID: o.AccountID, AccountEpoch: f.epoch, Revision: f.cfg.Revision,
				TriggerID: uuid.NewString(), Generation: generation, Model: o.Model, RequestModel: o.RequestModel,
				Endpoint: o.Endpoint, RouteHash: o.RouteHash, CompactFallback: o.CompactFallback, State: "pending", TriggeredAt: f.now, ExpiresAt: f.now.Add(oauth429Lifetime),
				NextRunAt: next, WindowStart: samples[0].At, SampleCount: len(samples), ErrorCount: failures, LimitedCount: limited}
			if !next.Before(t.ExpiresAt) {
				cancelOAuth429Task(&t, "cooldown_past_expiry", f.now)
			}
			payload, err := json.Marshal(t)
			if err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO oauth_429_tasks(trigger_id,account_id,model,generation,triggered_at,due_at,data) VALUES($1,$2,$3,$4,$5,$6,$7)`,
				t.TriggerID, t.AccountID, t.Model, t.Generation, t.TriggeredAt, oauth429Due(&t), string(payload)); err != nil {
				return err
			}
		}
		armed = !pressure
	}
	raw, err = json.Marshal(samples)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE oauth_429_windows SET revision=$3, epoch=$4, generation=$5, armed=$6, samples=$7 WHERE account_id=$1 AND model=$2`,
		o.AccountID, o.Model, o.Revision, f.epoch, generation, armed, string(raw)); err != nil {
		return err
	}
	return tx.Commit()
}
