package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

var _ service.AccountQualityStore = (*scheduledTestPlanRepository)(nil)

func qualityPlanJSON(plan *service.ScheduledTestPlan) (any, error) {
	if plan.Quality == nil {
		return nil, nil
	}
	data, err := json.Marshal(plan.Quality)
	return string(data), err
}

// CreateScheduledQualityPlanTx keeps an imported account, memberships and its rule atomic.
func CreateScheduledQualityPlanTx(ctx context.Context, tx *sql.Tx, plan *service.ScheduledTestPlan) (*service.ScheduledTestPlan, error) {
	if err := service.PrepareScheduledQualityPlan(plan, time.Now()); err != nil {
		return nil, err
	}
	return insertScheduledPlan(ctx, tx, plan)
}

// All action writers serialize on the account, including different rules for the same model.
func lockQualityPlan(ctx context.Context, tx *sql.Tx, id int64) (*service.ScheduledTestPlan, int64, error) {
	var epoch int64
	err := tx.QueryRowContext(ctx, `SELECT quality_config_epoch FROM accounts WHERE deleted_at IS NULL
		AND id=(SELECT account_id FROM scheduled_test_plans WHERE id=$1) FOR UPDATE`, id).Scan(&epoch)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, 0, service.ErrQualityConflict
	}
	if err != nil {
		return nil, 0, err
	}
	p, err := scanPlan(tx.QueryRowContext(ctx, `SELECT `+qualityPlanColumns+` FROM scheduled_test_plans WHERE id=$1 FOR UPDATE`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, 0, service.ErrQualityConflict
	}
	return p, epoch, err
}

func qualityScheduleVersion(ctx context.Context, tx *sql.Tx) (*time.Time, error) {
	var version time.Time
	err := tx.QueryRowContext(ctx, `SELECT updated_at FROM settings WHERE key=$1 AND value='true' FOR SHARE`, service.SettingKeyScheduledAccountTestsEnabled).Scan(&version)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, service.ErrQualityConflict
	}
	if err != nil {
		return nil, err
	}
	return &version, nil
}

func (r *scheduledTestPlanRepository) ClaimQuality(ctx context.Context, expected *service.ScheduledTestPlan, source string, next time.Time) (*service.AccountQualityRun, error) {
	if expected == nil || (source != "scheduled" && source != "manual") {
		return nil, service.ErrQualityConfig
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	p, epoch, err := lockQualityPlan(ctx, tx, expected.ID)
	if err != nil {
		return nil, err
	}
	if !p.Enabled || p.Quality == nil || p.QualityEpoch != expected.QualityEpoch || p.AccountID != expected.AccountID {
		return nil, service.ErrQualityConflict
	}
	var version, scheduledFor *time.Time
	if source == "scheduled" {
		if p.NextRunAt == nil || expected.NextRunAt == nil || !p.NextRunAt.Equal(*expected.NextRunAt) || !next.After(*p.NextRunAt) {
			return nil, service.ErrQualityConflict
		}
		version, err = qualityScheduleVersion(ctx, tx)
		if err != nil {
			return nil, err
		}
		scheduledFor = p.NextRunAt
	}
	// A worker that vanished may already have spent the upstream request. Interrupt its evidence
	// and advance to a distinct scheduled slot; never replay the abandoned round.
	expired, err := tx.ExecContext(ctx, `UPDATE account_quality_runs SET finished_at=clock_timestamp(),verdict='unknown',
		terminal_reason=CASE WHEN account_epoch<>$2 THEN 'configuration_changed' ELSE 'lease_expired' END
		WHERE plan_id=$1 AND finished_at IS NULL AND (lease_until<=clock_timestamp() OR account_epoch<>$2)`, p.ID, epoch)
	if err != nil {
		return nil, err
	}
	n, err := expired.RowsAffected()
	if err != nil {
		return nil, err
	}
	if n != 0 {
		if _, err := tx.ExecContext(ctx, `UPDATE scheduled_test_plans SET quality_failures=0,quality_passes=0,quality_evidence_model='' WHERE id=$1`, p.ID); err != nil {
			return nil, err
		}
	}
	var busy bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM account_quality_runs WHERE plan_id=$1 AND finished_at IS NULL)`, p.ID).Scan(&busy); err != nil {
		return nil, err
	}
	if busy {
		return nil, service.ErrQualityBusy
	}
	if scheduledFor != nil {
		res, err := tx.ExecContext(ctx, `UPDATE scheduled_test_plans SET next_run_at=$2 WHERE id=$1 AND next_run_at<=clock_timestamp()`, p.ID, next)
		if err != nil {
			return nil, err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return nil, err
		}
		if n != 1 {
			return nil, service.ErrQualityConflict
		}
	}
	run := &service.AccountQualityRun{PlanID: p.ID, AccountID: p.AccountID, PlanEpoch: p.QualityEpoch, AccountEpoch: epoch, Source: source, RequestedModel: p.ModelID, QuizVersion: p.Quality.QuizVersion}
	err = tx.QueryRowContext(ctx, `INSERT INTO account_quality_runs(plan_id,account_id,plan_epoch,account_epoch,source,scheduled_for,scheduler_version,lease_until,requested_model,quiz_version)
		VALUES($1,$2,$3,$4,$5,$6,$7,clock_timestamp()+interval '2 minutes',$8,$9) RETURNING id,started_at`, p.ID, p.AccountID, p.QualityEpoch, epoch, source, scheduledFor, version, p.ModelID, p.Quality.QuizVersion).Scan(&run.ID, &run.StartedAt)
	if err != nil {
		return nil, err
	}
	run.Verdict = "running"
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return run, nil
}

func (r *scheduledTestPlanRepository) FinishQuality(ctx context.Context, run *service.AccountQualityRun, round service.AccountQualityRound) error {
	if run == nil {
		return service.ErrQualityConflict
	}
	switch round.Verdict {
	case "pass", "fail":
		if round.ResolvedModel == "" || round.Path == "" {
			round.Verdict = "unknown"
		}
	case "unknown", "auth_error", "rate_limited":
	default:
		return service.ErrQualityConfig
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	p, epoch, err := lockQualityPlan(ctx, tx, run.PlanID)
	if err != nil {
		return err
	}
	var version *time.Time
	var source string
	var validLease bool
	err = tx.QueryRowContext(ctx, `SELECT scheduler_version,source,lease_until>clock_timestamp() FROM account_quality_runs
		WHERE id=$1 AND plan_id=$2 AND account_id=$3 AND plan_epoch=$4 AND account_epoch=$5 AND finished_at IS NULL FOR UPDATE`, run.ID, p.ID, p.AccountID, run.PlanEpoch, run.AccountEpoch).Scan(&version, &source, &validLease)
	if errors.Is(err, sql.ErrNoRows) {
		return service.ErrQualityConflict
	}
	if err != nil {
		return err
	}
	reason := ""
	switch {
	case run.AccountEpoch != epoch || p.Quality == nil || !p.Enabled || run.PlanEpoch != p.QualityEpoch:
		reason = "configuration_changed"
	case !validLease:
		reason = "lease_expired"
	case source == "scheduled":
		current, err := qualityScheduleVersion(ctx, tx)
		if err != nil && !errors.Is(err, service.ErrQualityConflict) {
			return err
		}
		if current == nil || version == nil || !version.Equal(*current) {
			reason = "scheduling_stopped"
		}
	}
	if reason != "" {
		if _, err := tx.ExecContext(ctx, `UPDATE account_quality_runs SET verdict='unknown',terminal_reason=$2,finished_at=clock_timestamp() WHERE id=$1`, run.ID, reason); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE scheduled_test_plans SET quality_failures=0,quality_passes=0,quality_evidence_model='' WHERE id=$1`, p.ID); err != nil {
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
		return service.ErrQualityConflict
	}
	var fails, passes int
	err = tx.QueryRowContext(ctx, `UPDATE scheduled_test_plans SET last_run_at=clock_timestamp(),
		quality_failures=CASE WHEN $2='fail' THEN 1+CASE WHEN quality_evidence_account_epoch=$3 AND quality_evidence_model=$4 THEN LEAST(quality_failures,999999) ELSE 0 END ELSE 0 END,
		quality_passes=CASE WHEN $2='pass' THEN 1+CASE WHEN quality_evidence_account_epoch=$3 AND quality_evidence_model=$4 THEN LEAST(quality_passes,999999) ELSE 0 END ELSE 0 END,
		quality_evidence_account_epoch=$3, quality_evidence_model=$4 WHERE id=$1 RETURNING quality_failures,quality_passes`, p.ID, round.Verdict, epoch, round.ResolvedModel).Scan(&fails, &passes)
	if err != nil {
		return err
	}
	if p.Quality.Action == service.QualityActionEnableBPS {
		err = applyQualityBPSTx(ctx, tx, p, run.ID, round, epoch, fails, passes)
	} else {
		err = applyQualityRoundTx(ctx, tx, p, run.ID, round, epoch, fails, passes)
	}
	if err != nil {
		return err
	}
	questions, err := json.Marshal(round.Questions)
	if err != nil {
		return err
	}
	if len(questions) > 1024*1024 {
		return service.ErrQualityConfig
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM account_quality_runs WHERE plan_id=$1 AND id IN
		(SELECT id FROM account_quality_runs WHERE plan_id=$1 ORDER BY id DESC OFFSET $2)`, p.ID, p.MaxResults); err != nil {
		return err
	}
	// Check wall time again after all action, audit and outbox writes, under the same locks.
	var finished time.Time
	err = tx.QueryRowContext(ctx, `UPDATE account_quality_runs SET finished_at=clock_timestamp(),verdict=$2,resolved_model=$3,path=$4,questions=$5::jsonb
		WHERE id=$1 AND lease_until>clock_timestamp() AND finished_at IS NULL RETURNING finished_at`, run.ID, round.Verdict, round.ResolvedModel, round.Path, string(questions)).Scan(&finished)
	if errors.Is(err, sql.ErrNoRows) {
		return service.ErrQualityConflict
	}
	if err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	run.FinishedAt = &finished
	run.AccountQualityRound = round
	return nil
}

func (r *scheduledTestPlanRepository) ReleaseQuality(ctx context.Context, planID, actorID int64) error {
	if actorID <= 0 {
		return service.ErrQualityConfig
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	p, epoch, err := lockQualityPlan(ctx, tx, planID)
	if err != nil {
		return err
	}
	if p.Quality != nil && p.Quality.Action == service.QualityActionEnableBPS {
		if err := releaseQualityBPSTx(ctx, tx, p, actorID, epoch); err != nil {
			return err
		}
	}
	if err := releaseQualityTx(ctx, tx, p, actorID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE account_quality_runs SET verdict='unknown',terminal_reason='manual_release',finished_at=clock_timestamp() WHERE plan_id=$1 AND finished_at IS NULL`, planID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE scheduled_test_plans SET quality_epoch=quality_epoch+1 WHERE id=$1`, planID); err != nil {
		return err
	}
	return tx.Commit()
}

func (r *scheduledTestPlanRepository) ListQualityHolds(ctx context.Context, planID int64) ([]service.AccountQualityHold, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT h.kind,h.target,h.plan_epoch,h.account_epoch,h.run_id,
		CASE WHEN h.plan_epoch<>p.quality_epoch THEN 'plan_epoch_changed'
		     WHEN h.account_epoch<>a.quality_config_epoch THEN 'account_epoch_changed' ELSE '' END
		FROM account_quality_holds h JOIN scheduled_test_plans p ON p.id=h.plan_id JOIN accounts a ON a.id=h.account_id
		WHERE h.plan_id=$1 ORDER BY h.kind,h.target`, planID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []service.AccountQualityHold{}
	for rows.Next() {
		var h service.AccountQualityHold
		if err := rows.Scan(&h.Kind, &h.Target, &h.PlanEpoch, &h.AccountEpoch, &h.RunID, &h.ConflictReason); err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

func (r *scheduledTestPlanRepository) ListQualityRuns(ctx context.Context, planID int64, limit int) ([]service.AccountQualityRun, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT r.id,r.plan_id,r.account_id,r.plan_epoch,r.account_epoch,r.source,r.requested_model,r.quiz_version,r.started_at,
		CASE WHEN r.finished_at IS NULL AND r.lease_until<=clock_timestamp() THEN r.lease_until ELSE r.finished_at END,
		r.resolved_model,r.path,CASE WHEN r.finished_at IS NULL AND r.lease_until<=clock_timestamp() THEN 'unknown' ELSE r.verdict END,
		CASE WHEN r.finished_at IS NULL AND r.lease_until<=clock_timestamp() THEN 'lease_expired' ELSE r.terminal_reason END,r.questions
		FROM account_quality_runs r WHERE r.plan_id=$1 ORDER BY r.id DESC LIMIT $2`, planID, limit)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []service.AccountQualityRun{}
	for rows.Next() {
		var v service.AccountQualityRun
		var questions []byte
		if err := rows.Scan(&v.ID, &v.PlanID, &v.AccountID, &v.PlanEpoch, &v.AccountEpoch, &v.Source, &v.RequestedModel, &v.QuizVersion, &v.StartedAt, &v.FinishedAt, &v.ResolvedModel, &v.Path, &v.Verdict, &v.TerminalReason, &questions); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(questions, &v.Questions); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}
