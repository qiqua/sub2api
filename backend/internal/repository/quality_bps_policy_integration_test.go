//go:build integration

package repository

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/lib/pq"
	"github.com/stretchr/testify/require"
)

const (
	bpsTestModel  = "gpt-5.4"
	bpsNativePath = "openai_responses"
)

// The scheduler fences a claim with the setting's timestamp. Restore both the value
// and the timestamp when a test changes a deployment-wide setting.
func setBPSFixtureSetting(t *testing.T, key, value string) {
	t.Helper()
	var old string
	var updated time.Time
	err := integrationDB.QueryRow(`SELECT value,updated_at FROM settings WHERE key=$1`, key).Scan(&old, &updated)
	missing := errors.Is(err, sql.ErrNoRows)
	if !missing {
		require.NoError(t, err)
	}
	_, err = integrationDB.Exec(`INSERT INTO settings (key,value) VALUES ($1,$2)
		ON CONFLICT(key) DO UPDATE SET value=EXCLUDED.value, updated_at=clock_timestamp()`, key, value)
	require.NoError(t, err)
	t.Cleanup(func() {
		var err error
		if missing {
			_, err = integrationDB.Exec(`DELETE FROM settings WHERE key=$1`, key)
		} else {
			_, err = integrationDB.Exec(`UPDATE settings SET value=$2,updated_at=$3 WHERE key=$1`, key, old, updated)
		}
		require.NoError(t, err)
	})
}

type bpsRoundFixture struct {
	repo *scheduledTestPlanRepository
	plan *service.ScheduledTestPlan
}

func newBPSRoundFixture(t *testing.T, cfg service.AccountQualityBPSConfig) bpsRoundFixture {
	t.Helper()
	ctx := context.Background()
	setBPSFixtureSetting(t, "excel_bps_policy", `{"enabled":true}`)
	account, err := testEntClient(t).Account.Create().SetName(t.Name()).
		SetPlatform(service.PlatformOpenAI).SetType(service.AccountTypeOAuth).
		SetCredentials(map[string]any{"plan_type": "plus", "chatgpt_account_id": "workspace", "chatgpt_user_id": "user"}).
		SetExtra(map[string]any{"unrelated_option": "keep"}).Save(ctx)
	require.NoError(t, err)
	t.Cleanup(func() {
		for _, query := range []string{
			`DELETE FROM account_quality_holds WHERE account_id=$1`,
			`DELETE FROM account_action_audit WHERE account_id=$1`,
			`DELETE FROM scheduler_outbox WHERE account_id=$1`,
			`DELETE FROM accounts WHERE id=$1`,
		} {
			_, err := integrationDB.Exec(query, account.ID)
			require.NoError(t, err)
		}
	})
	_, err = integrationDB.Exec(`INSERT INTO excel_bps_grants(account_id,workspace_id,user_id,ciphertext,state,expires_at)
		VALUES ($1,'workspace','user','fixture-ciphertext','ready',now()+interval '1 hour')`, account.ID)
	require.NoError(t, err)
	repo := &scheduledTestPlanRepository{db: integrationDB}
	due := time.Now().Add(-time.Minute)
	plan, err := repo.Create(ctx, &service.ScheduledTestPlan{
		AccountID: account.ID, ModelID: bpsTestModel, CronExpression: "* * * * *", NextRunAt: &due, Enabled: true, MaxResults: 30,
		Quality: &service.AccountQualityConfig{QuizVersion: "quiz-v1", Action: service.QualityActionEnableBPS,
			FailureThreshold: 20, PassThreshold: 20, BPS: &cfg},
	})
	require.NoError(t, err)
	return bpsRoundFixture{repo: repo, plan: plan}
}

func (f bpsRoundFixture) finish(t *testing.T, verdict, path string) *service.AccountQualityRun {
	t.Helper()
	ctx := context.Background()
	run, err := f.repo.ClaimQuality(ctx, f.plan, "manual", time.Now().Add(time.Minute))
	require.NoError(t, err)
	err = f.repo.FinishQuality(ctx, run, service.AccountQualityRound{ResolvedModel: f.plan.ModelID, Path: path, Verdict: verdict})
	require.NoError(t, err)
	return run
}

func (f bpsRoundFixture) accountExtra(t *testing.T) map[string]any {
	t.Helper()
	var raw []byte
	require.NoError(t, integrationDB.QueryRow(`SELECT extra FROM accounts WHERE id=$1`, f.plan.AccountID).Scan(&raw))
	var extra map[string]any
	require.NoError(t, json.Unmarshal(raw, &extra))
	return extra
}

func (f bpsRoundFixture) assertAudit(t *testing.T, run *service.AccountQualityRun, operation string) {
	t.Helper()
	var count int
	err := integrationDB.QueryRow(`SELECT count(*) FROM account_action_audit WHERE source='bps' AND account_id=$1
		AND owner_id=$2 AND run_id=$3 AND operation=$4 AND rule_epoch=$5 AND account_epoch=$6 AND reason<>''`,
		f.plan.AccountID, f.plan.ID, run.ID, operation, run.PlanEpoch, run.AccountEpoch).Scan(&count)
	require.NoError(t, err)
	require.Equal(t, 1, count, "%s audit for run %d", operation, run.ID)
}

func TestQualityBPSIndependentNativeEvidence(t *testing.T) {
	f := newBPSRoundFixture(t, service.AccountQualityBPSConfig{FailureThreshold: 2, PassThreshold: 2, AutoRestore: true, AllModels: true})
	original := f.accountExtra(t)
	f.finish(t, "fail", bpsNativePath)
	f.finish(t, "unknown", bpsNativePath)
	var bpsFailures, ordinaryFailures int
	err := integrationDB.QueryRow(`SELECT s.failures,p.quality_failures FROM quality_bps_policy_state s
		JOIN scheduled_test_plans p ON p.id=s.plan_id WHERE p.id=$1`, f.plan.ID).Scan(&bpsFailures, &ordinaryFailures)
	require.NoError(t, err)
	require.Equal(t, 1, bpsFailures)
	require.Zero(t, ordinaryFailures)
	require.Equal(t, original, f.accountExtra(t))

	setBPSFixtureSetting(t, service.SettingKeyScheduledAccountTestsEnabled, "true")
	ctx := context.Background()
	run, err := f.repo.ClaimQuality(ctx, f.plan, "scheduled", time.Now().Add(time.Minute))
	require.NoError(t, err)
	require.NoError(t, f.repo.FinishQuality(ctx, run, service.AccountQualityRound{ResolvedModel: bpsTestModel, Path: bpsNativePath, Verdict: "fail"}))
	f.assertAudit(t, run, "apply")
	require.Equal(t, true, f.accountExtra(t)["openai_excel_bps_all_models"])

	f.finish(t, "pass", "excel_bps")
	f.finish(t, "pass", bpsNativePath)
	f.finish(t, "unknown", bpsNativePath)
	require.Equal(t, true, f.accountExtra(t)["openai_excel_bps"])
	f.assertAudit(t, f.finish(t, "pass", bpsNativePath), "restore")
	require.Equal(t, original, f.accountExtra(t))
}

func TestQualityBPSTriggerBlockersDoNotAcquireOwnership(t *testing.T) {
	for _, tc := range []struct{ name, change string }{
		{"manual", `UPDATE accounts SET extra=extra || '{"openai_excel_bps":true,"openai_excel_bps_models":["manual"]}' WHERE id=$1`},
		{"403 marker with ready grant", `UPDATE accounts SET extra=extra || jsonb_build_object('openai_excel_bps',false,'openai_excel_bps_403_disabled_at',now()) WHERE id=$1`},
		{"forbidden grant without marker", `UPDATE excel_bps_grants SET state='forbidden' WHERE account_id=$1`},
		{"revoked grant", `UPDATE excel_bps_grants SET state='revoked', ciphertext='', expires_at=NULL WHERE account_id=$1`},
		{"rejected grant", `UPDATE excel_bps_grants SET state='rejected', ciphertext='', expires_at=NULL WHERE account_id=$1`},
		{"wrong workspace", `UPDATE excel_bps_grants SET workspace_id='other' WHERE account_id=$1`},
		{"wrong user", `UPDATE excel_bps_grants SET user_id='other' WHERE account_id=$1`},
		{"free account", `UPDATE accounts SET credentials=credentials || '{"plan_type":"free"}' WHERE id=$1`},
		{"active rate limit", `UPDATE accounts SET rate_limited_at=now(),rate_limit_reset_at=now()+interval '1 hour' WHERE id=$1`},
		{"exhausted quota", `UPDATE accounts SET extra=extra || jsonb_build_object('codex_5h_used_percent',100,'codex_5h_reset_at',now()+interval '1 hour') WHERE id=$1`},
		{"deployment disabled", `UPDATE settings SET value='{"enabled":false}' WHERE key='excel_bps_policy' AND $1::bigint>0`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newBPSRoundFixture(t, service.AccountQualityBPSConfig{FailureThreshold: 1, PassThreshold: 1, AutoRestore: true, AllModels: true})
			res, err := integrationDB.Exec(tc.change, f.plan.AccountID)
			require.NoError(t, err)
			n, err := res.RowsAffected()
			require.NoError(t, err)
			require.EqualValues(t, 1, n)
			original := f.accountExtra(t)
			f.assertAudit(t, f.finish(t, "fail", bpsNativePath), "blocked")
			require.Equal(t, original, f.accountExtra(t))
			var owned bool
			err = integrationDB.QueryRow(`SELECT EXISTS(SELECT 1 FROM quality_bps_policy_state WHERE plan_id=$1 AND after_state<>'{}'::jsonb)`, f.plan.ID).Scan(&owned)
			require.NoError(t, err)
			require.False(t, owned)
			preparation, err := NewExcelAuthorizationRepository(integrationDB).Preparation(context.Background(), f.plan.AccountID)
			require.NoError(t, err)
			require.Zero(t, preparation.PlanID)
			f.finish(t, "pass", bpsNativePath)
			require.Equal(t, original, f.accountExtra(t))
		})
	}
}

func TestQualityBPSRequestsConsentBeforeSwitching(t *testing.T) {
	ctx := context.Background()
	for _, state := range []string{"missing", "expired"} {
		t.Run(state, func(t *testing.T) {
			f := newBPSRoundFixture(t, service.AccountQualityBPSConfig{FailureThreshold: 1, PassThreshold: 1, AllModels: true})
			var version int64
			query := `DELETE FROM excel_bps_grants WHERE account_id=$1`
			if state == "expired" {
				version = 1
				query = `UPDATE excel_bps_grants SET expires_at=now()-interval '1 minute' WHERE account_id=$1`
			}
			_, err := integrationDB.Exec(query, f.plan.AccountID)
			require.NoError(t, err)
			store := NewExcelAuthorizationRepository(integrationDB)
			for key, value := range map[string]string{"CLIENT_ID": "fixture-registration", "CLIENT_SECRET": "fixture-secret", "REDIRECT_URI": "https://fixture.invalid/callback", "AUDIENCE": "https://bps.openai.com", "BPS_SCOPE": "bps.test"} {
				t.Setenv("OPENAI_EXCEL_OAUTH_"+key, value)
			}
			t.Setenv("OPENAI_EXCEL_OAUTH_SEARCH_SCOPE", "")
			secret := make([]byte, 32)
			_, err = rand.Read(secret)
			require.NoError(t, err)
			auth := service.NewExcelAuthorizationService(store, NewAccountRepository(integrationEntClient, integrationDB, nil), NewSettingRepository(integrationEntClient), &AESEncryptor{key: secret})
			original := f.accountExtra(t)
			f.assertAudit(t, f.finish(t, "fail", bpsNativePath), "request_consent")
			p, err := store.Preparation(ctx, f.plan.AccountID)
			require.NoError(t, err)
			require.Equal(t, f.plan.ID, p.PlanID)
			require.False(t, p.AwaitingCallback)
			status, err := auth.Status(ctx, f.plan.AccountID)
			require.NoError(t, err)
			require.False(t, status.Ready)
			require.True(t, status.AuthorizeAllowed)
			require.Equal(t, "authorization_required", status.Reason)
			require.Equal(t, f.plan.ID, status.Preparation.PlanID)
			f.finish(t, "fail", bpsNativePath)
			var requests int
			require.NoError(t, integrationDB.QueryRow(`SELECT count(*) FROM account_action_audit WHERE owner_id=$1 AND source='bps' AND operation='request_consent'`, f.plan.ID).Scan(&requests))
			require.Equal(t, 1, requests)
			require.Equal(t, original, f.accountExtra(t))
			f.finish(t, "pass", bpsNativePath)
			p, err = store.Preparation(ctx, f.plan.AccountID)
			require.NoError(t, err)
			require.Zero(t, p.PlanID)
			f.assertAudit(t, f.finish(t, "fail", bpsNativePath), "request_consent")
			_, err = auth.Begin(ctx, f.plan.AccountID, 123, false)
			require.ErrorIs(t, err, service.ErrExcelConsent)
			link, err := auth.Begin(ctx, f.plan.AccountID, 123, true)
			require.NoError(t, err)
			consentURL, err := url.Parse(link)
			require.NoError(t, err)
			require.Equal(t, "S256", consentURL.Query().Get("code_challenge_method"))
			p, err = store.Preparation(ctx, f.plan.AccountID)
			require.NoError(t, err)
			require.True(t, p.AwaitingCallback)
			err = auth.Complete(ctx, f.plan.AccountID, 124, consentURL.Query().Get("state"), "unexchanged-fixture")
			require.ErrorIs(t, err, service.ErrExcelConflict)
			require.NoError(t, store.Save(ctx, f.plan.AccountID, version, excelTestGrant(), "authorized"))
			p, err = store.Preparation(ctx, f.plan.AccountID)
			require.NoError(t, err)
			require.Equal(t, service.ExcelPreparation{}, p)
			require.Equal(t, original, f.accountExtra(t))
			f.assertAudit(t, f.finish(t, "fail", bpsNativePath), "apply")
			require.Equal(t, true, f.accountExtra(t)[bpsSwitch])
		})
	}
}

func TestQualityBPSPartialRestorePreservesManualModelEdit(t *testing.T) {
	f := newBPSRoundFixture(t, service.AccountQualityBPSConfig{FailureThreshold: 1, PassThreshold: 1, AutoRestore: true, Models: []string{bpsTestModel}})
	_, err := integrationDB.Exec(`UPDATE accounts SET extra=extra || '{"openai_excel_bps_all_models":true,"openai_excel_bps_models":["original"]}' WHERE id=$1`, f.plan.AccountID)
	require.NoError(t, err)
	wantAfterRestore := f.accountExtra(t)
	wantAfterRestore["openai_excel_bps_models"] = []any{"operator"}
	apply := f.finish(t, "fail", bpsNativePath)
	f.assertAudit(t, apply, "apply")
	var before, after []byte
	err = integrationDB.QueryRow(`SELECT before_state,after_state FROM quality_bps_policy_state
		WHERE plan_id=$1 AND account_id=$2 AND rule_epoch=$3 AND account_epoch=$4`, f.plan.ID, f.plan.AccountID, apply.PlanEpoch, apply.AccountEpoch).Scan(&before, &after)
	require.NoError(t, err)
	require.JSONEq(t, `{"openai_excel_bps_all_models":true,"openai_excel_bps_models":["original"]}`, string(before))
	require.JSONEq(t, `{"openai_excel_bps":true,"openai_excel_bps_all_models":false,"openai_excel_bps_models":["gpt-5.4"]}`, string(after))
	require.Equal(t, []any{bpsTestModel}, f.accountExtra(t)["openai_excel_bps_models"])
	_, err = integrationDB.Exec(`UPDATE accounts SET extra=jsonb_set(extra,'{openai_excel_bps_models}','["operator"]') WHERE id=$1`, f.plan.AccountID)
	require.NoError(t, err)
	restore := f.finish(t, "pass", bpsNativePath)
	f.assertAudit(t, restore, "restore_conflict")
	require.Equal(t, wantAfterRestore, f.accountExtra(t))
	var fields pq.StringArray
	var audited []byte
	err = integrationDB.QueryRow(`SELECT s.conflict_fields,a.details->'conflict_fields' FROM quality_bps_policy_state s
		JOIN account_action_audit a ON a.owner_id=s.plan_id WHERE s.plan_id=$1 AND a.run_id=$2 AND a.source='bps' AND a.operation='restore_conflict'`, f.plan.ID, restore.ID).Scan(&fields, &audited)
	require.NoError(t, err)
	require.Equal(t, pq.StringArray{"openai_excel_bps_models"}, fields)
	require.JSONEq(t, `["openai_excel_bps_models"]`, string(audited))
}

func TestQualityBPSAuditFailureRollsBackRoundAndSwitch(t *testing.T) {
	f := newBPSRoundFixture(t, service.AccountQualityBPSConfig{FailureThreshold: 2, PassThreshold: 1, AllModels: true})
	original := f.accountExtra(t)
	f.finish(t, "fail", bpsNativePath)
	ctx := context.Background()
	run, err := f.repo.ClaimQuality(ctx, f.plan, "manual", time.Now().Add(time.Minute))
	require.NoError(t, err)
	name := fmt.Sprintf("reject_bps_audit_%d", run.ID)
	_, err = integrationDB.Exec(fmt.Sprintf(`ALTER TABLE account_action_audit ADD CONSTRAINT %s CHECK (source<>'bps' OR run_id<>%d) NOT VALID`, name, run.ID))
	require.NoError(t, err)
	drop := `ALTER TABLE account_action_audit DROP CONSTRAINT IF EXISTS ` + name
	t.Cleanup(func() { _, err := integrationDB.Exec(drop); require.NoError(t, err) })
	round := service.AccountQualityRound{ResolvedModel: bpsTestModel, Path: bpsNativePath, Verdict: "fail"}
	err = f.repo.FinishQuality(ctx, run, round)
	require.ErrorContains(t, err, name)
	require.Equal(t, original, f.accountExtra(t))
	var pending bool
	var bpsFailures, planFailures, audits, outbox int
	err = integrationDB.QueryRow(`SELECT r.finished_at IS NULL AND r.verdict='running',s.failures,p.quality_failures,
		(SELECT count(*) FROM account_action_audit WHERE account_id=p.account_id),
		(SELECT count(*) FROM scheduler_outbox WHERE account_id=p.account_id)
		FROM scheduled_test_plans p JOIN quality_bps_policy_state s ON s.plan_id=p.id JOIN account_quality_runs r ON r.plan_id=p.id
		WHERE r.id=$1 AND s.after_state='{}'::jsonb`, run.ID).Scan(&pending, &bpsFailures, &planFailures, &audits, &outbox)
	require.NoError(t, err)
	require.True(t, pending)
	require.Equal(t, 1, bpsFailures)
	require.Equal(t, 1, planFailures)
	require.Zero(t, audits)
	require.Zero(t, outbox)
	_, err = integrationDB.Exec(drop)
	require.NoError(t, err)
	require.NoError(t, f.repo.FinishQuality(ctx, run, round))
	f.assertAudit(t, run, "apply")
	require.Equal(t, true, f.accountExtra(t)["openai_excel_bps"])
}

func TestQualityBPSLeavesGroupRuleHoldsInPlace(t *testing.T) {
	f := newBPSRoundFixture(t, service.AccountQualityBPSConfig{FailureThreshold: 1, PassThreshold: 1, AutoRestore: true, AllModels: true})
	ctx := context.Background()
	group, err := testEntClient(t).Group.Create().SetName(fmt.Sprintf("bps-group-%d", f.plan.ID)).SetPlatform(service.PlatformOpenAI).Save(ctx)
	require.NoError(t, err)
	t.Cleanup(func() {
		_, err := integrationDB.Exec(`DELETE FROM groups WHERE id=$1`, group.ID)
		require.NoError(t, err)
	})
	_, err = integrationDB.Exec(`INSERT INTO account_groups(account_id,group_id,priority) VALUES ($1,$2,37)`, f.plan.AccountID, group.ID)
	require.NoError(t, err)
	groupPlan, err := f.repo.Create(ctx, &service.ScheduledTestPlan{
		AccountID: f.plan.AccountID, ModelID: bpsTestModel, Enabled: true, CronExpression: "* * * * *", MaxResults: 10,
		Quality: &service.AccountQualityConfig{QuizVersion: "quiz-v1", Action: "group", FailureThreshold: 1, PassThreshold: 1,
			GroupIDs: []int64{group.ID}, SelectedModels: []string{bpsTestModel}},
	})
	require.NoError(t, err)
	groupRun := (bpsRoundFixture{repo: f.repo, plan: groupPlan}).finish(t, "fail", bpsNativePath)
	holds, err := f.repo.ListQualityHolds(ctx, groupPlan.ID)
	require.NoError(t, err)
	require.Len(t, holds, 2)
	kinds := []string{holds[0].Kind, holds[1].Kind}
	require.ElementsMatch(t, []string{"group", "model"}, kinds)
	for _, hold := range holds {
		require.Equal(t, groupRun.ID, hold.RunID)
	}
	for _, step := range []struct{ verdict, operation string }{{"fail", "apply"}, {"pass", "restore"}} {
		f.assertAudit(t, f.finish(t, step.verdict, bpsNativePath), step.operation)
		current, err := f.repo.ListQualityHolds(ctx, groupPlan.ID)
		require.NoError(t, err)
		require.Equal(t, holds, current)
		var bound bool
		err = integrationDB.QueryRow(`SELECT EXISTS(SELECT 1 FROM account_groups WHERE account_id=$1 AND group_id=$2)`, f.plan.AccountID, group.ID).Scan(&bound)
		require.NoError(t, err)
		require.False(t, bound)
	}
}
