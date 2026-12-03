package repository

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"reflect"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/lib/pq"
)

const bpsSwitch = "openai_excel_bps"
const bpsAllModels = "openai_excel_bps_all_models"
const bpsModels = "openai_excel_bps_models"

var bpsFields = [...]string{bpsSwitch, bpsAllModels, bpsModels}

type bpsSnapshot map[string]any

func snapshotBPS(extra map[string]any) bpsSnapshot {
	fields := make(bpsSnapshot, len(bpsFields))
	for _, key := range bpsFields {
		if v, exists := extra[key]; exists {
			fields[key] = v
		}
	}
	return fields
}

type bpsPolicyState struct {
	ruleEpoch, accountEpoch int64
	model                   string
	failures, passes        int
	before, after           bpsSnapshot
	conflicts               []string
	requested               bool
}

func loadBPSState(ctx context.Context, tx *sql.Tx, planID int64) (bpsPolicyState, error) {
	var s bpsPolicyState
	var before, after []byte
	err := tx.QueryRowContext(ctx, `SELECT rule_epoch, account_epoch, evidence_model, failures, passes,
		before_state, after_state, conflict_fields, authorization_requested FROM quality_bps_policy_state WHERE plan_id=$1 FOR UPDATE`, planID).
		Scan(&s.ruleEpoch, &s.accountEpoch, &s.model, &s.failures, &s.passes, &before, &after, pq.Array(&s.conflicts), &s.requested)
	if errors.Is(err, sql.ErrNoRows) {
		return bpsPolicyState{before: bpsSnapshot{}, after: bpsSnapshot{}, conflicts: []string{}}, nil
	}
	if err != nil {
		return s, err
	}
	if err = decodeBPSFields(before, &s.before); err != nil {
		return s, err
	}
	return s, decodeBPSFields(after, &s.after)
}

func decodeBPSFields(raw []byte, dst any) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	return dec.Decode(dst)
}

func (s *bpsPolicyState) save(ctx context.Context, tx *sql.Tx, p *service.ScheduledTestPlan) error {
	before, err := json.Marshal(s.before)
	if err != nil {
		return err
	}
	after, err := json.Marshal(s.after)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO quality_bps_policy_state
		(plan_id,account_id,rule_epoch,account_epoch,evidence_model,failures,passes,before_state,after_state,conflict_fields,authorization_requested)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)
		ON CONFLICT (plan_id) DO UPDATE SET rule_epoch=excluded.rule_epoch, account_epoch=excluded.account_epoch,
		evidence_model=excluded.evidence_model, failures=excluded.failures, passes=excluded.passes,
		before_state=excluded.before_state, after_state=excluded.after_state, conflict_fields=excluded.conflict_fields,
		authorization_requested=excluded.authorization_requested`, p.ID, p.AccountID, s.ruleEpoch, s.accountEpoch, s.model,
		s.failures, s.passes, before, after, pq.Array(s.conflicts), s.requested)
	return err
}

// Caller owns the plan and account locks. Quarantine streaks passed by the quality
// completion hook have different reset semantics and cannot contribute BPS evidence.
func applyQualityBPSTx(ctx context.Context, tx *sql.Tx, plan *service.ScheduledTestPlan, runID int64, round service.AccountQualityRound, accountEpoch int64, _, _ int) error {
	if plan.Quality == nil || plan.Quality.Action != service.QualityActionEnableBPS {
		return nil
	}
	policy := plan.Quality.BPS
	if err := policy.Validate(); err != nil {
		return err
	}
	if round.Path != "openai_responses" || round.ResolvedModel == "" {
		return nil
	}
	s, err := loadBPSState(ctx, tx, plan.ID)
	if err != nil {
		return err
	}
	if s.ruleEpoch != plan.QualityEpoch || s.accountEpoch != accountEpoch || s.model != round.ResolvedModel {
		s.ruleEpoch, s.accountEpoch, s.model = plan.QualityEpoch, accountEpoch, round.ResolvedModel
		s.failures, s.passes = 0, 0
		s.requested = false
	}
	switch round.Verdict {
	case "pass":
		s.failures, s.passes = 0, min(100, s.passes+1)
	case "fail":
		s.failures, s.passes = min(100, s.failures+1), 0
	}
	if err := decideQualityBPSTx(ctx, tx, plan, runID, round, &s); err != nil {
		return err
	}
	return s.save(ctx, tx, plan)
}

func decideQualityBPSTx(ctx context.Context, tx *sql.Tx, plan *service.ScheduledTestPlan, runID int64, round service.AccountQualityRound, s *bpsPolicyState) error {
	wasRequested := s.requested
	s.requested = false
	policy := plan.Quality.BPS
	// A denied probe must never initiate a switch, even with independent usage evidence.
	if round.Verdict != "pass" && round.Verdict != "fail" && round.Verdict != "unknown" {
		return nil
	}
	if len(s.conflicts) > 0 {
		return nil // A prior partial restore left manual fields in place until explicit release.
	}
	owned := len(s.after) > 0
	if owned && (!policy.AutoRestore || round.Verdict != "pass" || s.passes < policy.PassThreshold) {
		return nil
	}
	a, err := loadBPSAccount(ctx, tx, plan.AccountID)
	if err != nil {
		return err
	}
	usage, hasUsage := service.QualityBPSCurrentUsage(a, time.Now())
	audit := bpsAudit(plan, runID, 0, s.accountEpoch)
	audit.Before = snapshotBPS(a.Extra)
	audit.After = audit.Before
	details := map[string]any{"failures": s.failures, "passes": s.passes, "model": s.model}
	if hasUsage {
		details["usage_percent"] = usage
	}
	audit.Details = details
	if owned {
		if policy.HoldForUsage(usage, hasUsage) {
			return nil
		}
		return restoreBPS(ctx, tx, s, a, audit, "native_recovery")
	}
	trigger := policy.Trigger(s.failures, usage, hasUsage)
	if trigger == "" {
		return nil
	}
	reason, err := bpsSwitchBlocker(ctx, tx, a, plan, usage, hasUsage)
	if err != nil {
		return err
	}
	if reason != "" {
		audit.Operation, audit.Reason = "blocked", reason
		details["trigger"] = trigger
		if reason == "grant_required" || reason == "grant_expired" {
			// Only a full administrator can start the actor-bound PKCE exchange.
			s.requested = true
			if wasRequested {
				return nil
			}
			audit.Operation = "request_consent"
		}
		return RecordAccountActionTx(ctx, tx, audit, false)
	}
	s.before = snapshotBPS(a.Extra)
	s.after = bpsSnapshot{bpsSwitch: true, bpsAllModels: policy.AllModels}
	if !policy.AllModels {
		s.after[bpsModels] = policy.Models
	}
	if err = writeBPSFields(ctx, tx, a.ID, s.after); err != nil {
		return err
	}
	s.failures, s.passes = 0, 0
	audit.Operation, audit.Reason, audit.After = "apply", trigger, s.after
	return RecordAccountActionTx(ctx, tx, audit, true)
}

func bpsAudit(p *service.ScheduledTestPlan, runID, actorID, epoch int64) AccountActionRecord {
	return AccountActionRecord{Source: "bps", Kind: service.QualityActionEnableBPS, Target: bpsSwitch,
		OwnerID: p.ID, AccountID: p.AccountID, RuleEpoch: p.QualityEpoch, AccountEpoch: epoch, RunID: runID, ActorID: actorID}
}

func loadBPSAccount(ctx context.Context, tx *sql.Tx, id int64) (*service.Account, error) {
	a := &service.Account{ID: id}
	var extra, credentials []byte
	err := tx.QueryRowContext(ctx, `SELECT platform,type,parent_account_id,COALESCE(credentials,'{}'),COALESCE(extra,'{}'),
		status,schedulable,expires_at,auto_pause_on_expired,rate_limit_reset_at,temp_unschedulable_until,overload_until
		FROM accounts WHERE id=$1 AND deleted_at IS NULL FOR UPDATE`, id).Scan(&a.Platform, &a.Type, &a.ParentAccountID,
		&credentials, &extra, &a.Status, &a.Schedulable, &a.ExpiresAt, &a.AutoPauseOnExpired, &a.RateLimitResetAt, &a.TempUnschedulableUntil, &a.OverloadUntil)
	if err != nil {
		return nil, err
	}
	if err = json.Unmarshal(credentials, &a.Credentials); err != nil {
		return nil, err
	}
	return a, decodeBPSFields(extra, &a.Extra)
}

func bpsSwitchBlocker(ctx context.Context, tx *sql.Tx, a *service.Account, plan *service.ScheduledTestPlan, usage float64, hasUsage bool) (string, error) {
	switch {
	case !service.ExcelEligible(a):
		return "ineligible_account", nil
	case a.GetChatGPTAccountID() == "" || a.GetChatGPTUserID() == "":
		return "identity_missing", nil
	case a.Extra["openai_excel_bps_403_disabled_at"] != nil:
		return "bps_forbidden", nil
	case a.Extra[bpsSwitch] == true:
		return "already_enabled", nil
	case !a.IsSchedulable():
		return "account_restricted", nil
	case hasUsage && usage >= 100:
		return "quota_exhausted", nil
	}
	if !a.IsModelSupported(plan.ModelID) || a.GetModelRateLimitRemainingTime(plan.ModelID) > 0 {
		return "model_restricted", nil
	}
	for _, model := range plan.Quality.BPS.Models {
		if !a.IsModelSupported(model) || a.GetModelRateLimitRemainingTime(model) > 0 {
			return "model_restricted", nil
		}
	}
	var otherOwner bool
	err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM quality_bps_policy_state WHERE account_id=$1 AND plan_id<>$2
		AND (after_state<>'{}' OR cardinality(conflict_fields)>0))`, a.ID, plan.ID).Scan(&otherOwner)
	if err != nil || otherOwner {
		return "another_rule_owns_fields", err
	}
	// Use the same lock order as grant administration. Policy and identity must both
	// still authorize the intent at commit. Gateway admission rechecks on every use.
	var enabled bool
	err = tx.QueryRowContext(ctx, `SELECT (value::jsonb @> '{"enabled":true}') FROM settings WHERE key='excel_bps_policy' FOR SHARE`).Scan(&enabled)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && !enabled) {
		return "bps_disabled", nil
	}
	if err != nil {
		return "", err
	}
	var state string
	var expires sql.NullTime
	var workspace, user sql.NullString
	err = tx.QueryRowContext(ctx, `SELECT state,expires_at,workspace_id,user_id FROM excel_bps_grants WHERE account_id=$1 FOR SHARE`, a.ID).
		Scan(&state, &expires, &workspace, &user)
	if errors.Is(err, sql.ErrNoRows) {
		return "grant_required", nil
	}
	if err != nil {
		return "", err
	}
	switch {
	case state == "forbidden" || state == "rejected":
		return "bps_forbidden", nil
	case state != "ready":
		return "grant_revoked", nil
	case workspace.String == "" || user.String == "" || workspace.String != a.GetCredential("chatgpt_account_id") || user.String != a.GetCredential("chatgpt_user_id"):
		return "grant_identity_changed", nil
	case !expires.Valid || !expires.Time.After(time.Now()):
		return "grant_expired", nil
	}
	return "", nil
}

// Replace only the three policy fields; missing and JSON null retain distinct meanings.
func writeBPSFields(ctx context.Context, tx *sql.Tx, accountID int64, fields bpsSnapshot) error {
	raw, err := json.Marshal(fields)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `UPDATE accounts SET extra=(COALESCE(extra,'{}') - $2::text[]) || $3::jsonb,
		updated_at=clock_timestamp() WHERE id=$1`, accountID, pq.Array(bpsFields[:]), raw)
	return err
}

func restoreBPS(ctx context.Context, tx *sql.Tx, s *bpsPolicyState, a *service.Account, audit AccountActionRecord, reason string) error {
	current, restored := snapshotBPS(a.Extra), snapshotBPS(a.Extra)
	for _, field := range bpsFields {
		value, exists := current[field]
		applied, wrote := s.after[field]
		if exists != wrote || !reflect.DeepEqual(value, applied) {
			s.conflicts = append(s.conflicts, field)
			continue
		}
		if previous, present := s.before[field]; present {
			restored[field] = previous
		} else {
			delete(restored, field)
		}
	}
	changed := !reflect.DeepEqual(current, restored)
	if changed {
		if err := writeBPSFields(ctx, tx, a.ID, restored); err != nil {
			return err
		}
	}
	audit.Operation, audit.Reason, audit.Before, audit.After = "restore", reason, current, restored
	if len(s.conflicts) > 0 {
		audit.Operation, audit.Reason = "restore_conflict", "bps_fields_changed"
	}
	audit.Details = map[string]any{"conflict_fields": s.conflicts, "applied": s.after, "previous": s.before, "release_reason": reason}
	s.before, s.after, s.failures, s.passes = bpsSnapshot{}, bpsSnapshot{}, 0, 0
	return RecordAccountActionTx(ctx, tx, audit, changed)
}

func releaseQualityBPSTx(ctx context.Context, tx *sql.Tx, plan *service.ScheduledTestPlan, actorID, accountEpoch int64) error {
	s, err := loadBPSState(ctx, tx, plan.ID)
	if err != nil {
		return err
	}
	if len(s.after) > 0 {
		a, err := loadBPSAccount(ctx, tx, plan.AccountID)
		if err != nil {
			return err
		}
		if err := restoreBPS(ctx, tx, &s, a, bpsAudit(plan, 0, actorID, accountEpoch), "manual_release"); err != nil {
			return err
		}
	} else if actorID > 0 && (s.requested || len(s.conflicts) > 0 || s.passes > 0 || s.failures > 0) {
		audit := bpsAudit(plan, 0, actorID, accountEpoch)
		audit.Operation, audit.Reason = "manual_release", "reset_policy_state"
		audit.Details = map[string]any{"authorization_requested": s.requested, "conflict_fields": s.conflicts}
		if err := RecordAccountActionTx(ctx, tx, audit, false); err != nil {
			return err
		}
	}
	_, err = tx.ExecContext(ctx, `DELETE FROM quality_bps_policy_state WHERE plan_id=$1`, plan.ID)
	return err
}
