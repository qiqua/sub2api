package repository

import (
	"context"
	"database/sql"
	"strconv"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

var _ service.AccountQualityHoldReader = (*accountRepository)(nil)
var _ service.AccountQualityProbeReader = (*accountRepository)(nil)

// Unknown model means the upstream can choose a default. In that case any model
// hold blocks the send. A shadow uses its parent's credentials, so either row
// can restrict its use. Every owner remains effective until its row is removed.
func (r *accountRepository) AccountQualityHeld(ctx context.Context, accountID, groupID int64, finalModel string) (bool, error) {
	allowed, err := r.qualityPermission(ctx, `SELECT EXISTS (
		SELECT 1 FROM accounts a WHERE a.id=$1 AND a.deleted_at IS NULL
		AND NOT EXISTS (SELECT 1 FROM account_quality_holds h
			WHERE h.account_id IN (a.id, a.parent_account_id)
			AND (h.kind='pause' OR (h.kind='group' AND h.target=$2)
				OR (h.kind='model' AND ($3='' OR h.target=$3))))
	)`, accountID, strconv.FormatInt(groupID, 10), finalModel)
	return !allowed, err
}

// Every physical pause must still be owned. A peer can probe after its model
// hold is released only if its isolation evidence actually predates the pause.
func (r *accountRepository) AccountQualityProbeAllowed(ctx context.Context, accountID, planID, runID int64, requestedModel, finalModel string) (bool, error) {
	return r.qualityPermission(ctx, `WITH claim AS (
		SELECT a.schedulable, a.quality_config_epoch AS epoch, p.id, p.account_id, p.quality_epoch,
			p.quality_evidence_model=$5 AND p.quality_evidence_account_epoch=a.quality_config_epoch AS contributed
		FROM account_quality_runs r JOIN scheduled_test_plans p ON p.id=r.plan_id AND p.account_id=r.account_id
		JOIN accounts a ON a.id=r.account_id
		WHERE a.id=$1 AND p.id=$2 AND r.id=$3 AND r.requested_model=$4 AND p.model_id=$4 AND $5<>''
		AND p.enabled AND p.quality_config->>'quiz_version'=r.quiz_version AND p.quality_epoch=r.plan_epoch
		AND a.quality_config_epoch=r.account_epoch AND r.verdict='running' AND r.finished_at IS NULL
		AND r.lease_until>clock_timestamp() AND (r.source='manual' OR EXISTS (
			SELECT 1 FROM settings WHERE key=$6 AND value='true' AND updated_at=r.scheduler_version))
		AND a.deleted_at IS NULL AND a.parent_account_id IS NULL AND a.status='active'
		AND (NOT a.auto_pause_on_expired OR a.expires_at IS NULL OR a.expires_at>clock_timestamp())
		AND coalesce(a.rate_limit_reset_at,'-infinity')<=clock_timestamp()
		AND coalesce(a.temp_unschedulable_until,'-infinity')<=clock_timestamp()
		AND coalesce(a.overload_until,'-infinity')<=clock_timestamp()
	), pauses AS (
		SELECT h.plan_id, h.resume_schedulable AND h.account_epoch=c.epoch AND owner.enabled
			AND h.plan_epoch=owner.quality_epoch AND owner.quality_config->>'action'='pause' AS current_owner,
			(h.plan_id=c.id AND h.model=$5) OR (c.contributed AND (owner.quality_config->'selected_models') ? $5 AND EXISTS (
				SELECT 1 FROM account_action_audit peer JOIN account_action_audit pause ON pause.id>=peer.id
				WHERE peer.source='quality' AND peer.account_id=c.account_id AND peer.owner_id=c.id
				AND peer.kind='model' AND peer.operation='apply' AND peer.target=$5
				AND peer.account_epoch=c.epoch AND peer.rule_epoch=c.quality_epoch
				AND pause.source='quality' AND pause.account_id=h.account_id AND pause.owner_id=h.plan_id
				AND pause.kind='pause' AND pause.operation='apply' AND pause.run_id=h.run_id)) AS needs_model
		FROM claim c JOIN account_quality_holds h ON h.account_id=c.account_id AND h.kind='pause'
		JOIN scheduled_test_plans owner ON owner.id=h.plan_id
	), model_holds AS (
		SELECT h.plan_id, h.plan_epoch, h.account_epoch FROM claim c JOIN account_quality_holds h
		ON h.account_id=c.account_id AND h.kind='model' AND h.target=$5
	)
	SELECT EXISTS(SELECT 1 FROM claim c WHERE
		(NOT EXISTS(SELECT 1 FROM model_holds WHERE plan_id<>c.id)
		 OR EXISTS(SELECT 1 FROM model_holds WHERE plan_id=c.id AND plan_epoch=c.quality_epoch AND account_epoch=c.epoch)) AND
		CASE WHEN c.schedulable THEN NOT EXISTS(SELECT 1 FROM pauses WHERE plan_id<>c.id)
		ELSE (SELECT bool_and(current_owner IS TRUE) AND bool_or(needs_model IS TRUE) FROM pauses) END
	)`, accountID, planID, runID, requestedModel, finalModel, service.SettingKeyScheduledAccountTestsEnabled)
}

func (r *accountRepository) qualityPermission(ctx context.Context, query string, args ...any) (bool, error) {
	rows, err := r.sql.QueryContext(ctx, query, args...)
	if err != nil {
		return false, err
	}
	defer func() { _ = rows.Close() }()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return false, err
		}
		return false, sql.ErrNoRows
	}
	var allowed bool
	if err := rows.Scan(&allowed); err != nil {
		return false, err
	}
	return allowed, rows.Err()
}
