//go:build integration

package repository

import (
	"context"
	"fmt"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/Wei-Shaw/sub2api/migrations"
	"github.com/lib/pq"
	"github.com/stretchr/testify/require"
)

const recoveryTestModel = "gpt-5.4"

func excelRecoveryExec(t *testing.T, query string, args ...any) {
	t.Helper()
	_, err := integrationDB.Exec(query, args...)
	require.NoError(t, err)
}

func excelRecoveryAccount(t *testing.T) (service.ExcelStore, int64) {
	t.Helper()
	setBPSFixtureSetting(t, "excel_bps_policy", `{"enabled":true,"auto_disable_403":true,"recovery_probe":true,"auto_move_on_403":true}`)
	id := excelTestAccount(t)
	excelRecoveryExec(t, `UPDATE accounts SET extra=extra || '{"openai_excel_bps_models":["gpt-5.2","gpt-5.4"]}' WHERE id=$1`, id)
	store := NewExcelAuthorizationRepository(integrationDB)
	require.NoError(t, store.Save(context.Background(), id, 0, excelTestGrant(), "authorized"))
	t.Cleanup(func() { excelRecoveryExec(t, `DELETE FROM scheduler_outbox WHERE account_id=$1`, id) })
	return store, id
}

func excelDeny(t *testing.T, store service.ExcelStore, id int64) {
	t.Helper()
	ctx := context.Background()
	row, err := store.Load(ctx, id)
	require.NoError(t, err)
	require.NoError(t, store.Disable403(ctx, id, row.Version, row.Fence, recoveryTestModel, false))
}

func TestExcelRecoveryClaimOnce(t *testing.T) {
	ctx := context.Background()
	store, id := excelRecoveryAccount(t)
	excelDeny(t, store, id)
	_, err := store.ClaimProbe(ctx, id)
	require.ErrorIs(t, err, service.ErrExcelConflict)
	excelRecoveryExec(t, `UPDATE excel_bps_grants SET next_probe_at=now() WHERE account_id=$1`, id)
	claims, err := store.ClaimProbes(ctx, 1)
	require.NoError(t, err)
	require.Len(t, claims, 1)
	claim := claims[0]
	require.Equal(t, id, claim.AccountID)
	require.Equal(t, recoveryTestModel, claim.Model)
	require.ErrorIs(t, store.Recover(ctx, id, claim.Version), service.ErrExcelConflict)
	wrong := claim
	wrong.Model = "gpt-5.2"
	require.ErrorIs(t, store.BeginProbe(ctx, wrong), service.ErrExcelConflict)
	results := make(chan error, 2)
	for range 2 {
		go func() { results <- store.BeginProbe(ctx, claim) }()
	}
	first, second := <-results, <-results
	if first != nil {
		first, second = second, first
	}
	require.NoError(t, first)
	require.ErrorIs(t, second, service.ErrExcelConflict)
	_, err = store.ClaimProbe(ctx, id)
	require.ErrorIs(t, err, service.ErrExcelConflict)
	require.NoError(t, store.Recover(ctx, id, claim.Version))
	require.ErrorIs(t, store.Recover(ctx, id, claim.Version), service.ErrExcelConflict)
	row, err := store.Load(ctx, id)
	require.NoError(t, err)
	require.Equal(t, "ready", row.State)
}

func excelRecoveryGroup(t *testing.T, platform, suffix string) int64 {
	t.Helper()
	g := mustCreateGroup(t, integrationEntClient, &service.Group{Name: t.Name() + suffix, Platform: platform})
	t.Cleanup(func() { excelRecoveryExec(t, `DELETE FROM groups WHERE id=$1`, g.ID) })
	return g.ID
}

func excelGroupIDs(t *testing.T, id int64) []int64 {
	t.Helper()
	var ids []int64
	require.NoError(t, integrationDB.QueryRow(`SELECT ARRAY(SELECT group_id FROM account_groups WHERE account_id=$1 ORDER BY group_id)`, id).Scan(pq.Array(&ids)))
	return ids
}

func TestExcelRecovery403IndependentActions(t *testing.T) {
	for _, tc := range []struct {
		name                 string
		disable, move, clear bool
	}{
		{"neither", false, false, false}, {"disable only", true, false, false}, {"move only", false, true, false},
		{"both", true, true, false}, {"leave all", false, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			source := excelRecoveryGroup(t, "openai", "-src")
			dest := excelRecoveryGroup(t, "openai", "-dest")
			store, id := excelRecoveryAccount(t)
			excelRecoveryExec(t, `INSERT INTO account_groups(account_id,group_id,priority) VALUES($1,$2,4),($1,$3,19)`, id, source, dest)
			target := dest
			if tc.clear {
				target = 0
			}
			excelRecoveryExec(t, `UPDATE accounts SET extra=extra || jsonb_build_object('openai_excel_bps_auto_disable_403',$2::boolean,
				'openai_excel_bps_auto_move_on_403',$3::boolean,'openai_excel_bps_403_target_group_id',$4::bigint,'openai_excel_bps_recovery_probe',false) WHERE id=$1`, id, tc.disable, tc.move, target)
			excelDeny(t, store, id)
			row, err := store.Load(context.Background(), id)
			require.NoError(t, err)
			var enabled bool
			require.NoError(t, integrationDB.QueryRow(`SELECT extra @> '{"openai_excel_bps":true}' FROM accounts WHERE id=$1`, id).Scan(&enabled))
			require.Equal(t, !tc.disable, enabled)
			wantEvents := []string{"authorized"}
			if tc.disable {
				require.Equal(t, "forbidden", row.State)
				wantEvents = append(wantEvents, "disabled_403")
			} else {
				require.Equal(t, "ready", row.State)
			}
			ids := excelGroupIDs(t, id)
			if tc.move {
				wantEvents = append(wantEvents, "moved_403")
				if tc.clear {
					require.Empty(t, ids)
				} else {
					require.Equal(t, []int64{dest}, ids)
					var p int
					require.NoError(t, integrationDB.QueryRow(`SELECT priority FROM account_groups WHERE account_id=$1 AND group_id=$2`, id, dest).Scan(&p))
					require.Equal(t, 19, p)
				}
				var affected []int64
				require.NoError(t, integrationDB.QueryRow(`SELECT ARRAY(SELECT jsonb_array_elements_text(payload->'group_ids')::bigint) FROM scheduler_outbox WHERE account_id=$1 AND event_type=$2`, id, service.SchedulerOutboxEventAccountGroupsChanged).Scan(pq.Array(&affected)))
				require.ElementsMatch(t, []int64{source, dest}, affected)
			} else {
				require.ElementsMatch(t, []int64{source, dest}, ids)
			}
			history, err := store.History(context.Background(), id)
			require.NoError(t, err)
			var events []string
			for _, e := range history {
				events = append(events, e.Event)
			}
			require.ElementsMatch(t, wantEvents, events)
		})
	}
}

func TestExcelRecovery403DestinationValidation(t *testing.T) {
	for _, tc := range []struct {
		name, platform, raw           string
		privacy, allowComposite, move bool
	}{
		{"missing", "openai", "", false, false, false}, {"null", "openai", "null", false, false, false},
		{"string zero", "openai", `"0"`, false, false, false}, {"out of range", "openai", "9223372036854775808", false, false, false},
		{"framework permission", "composite", "id", false, false, false}, {"permitted composite", "composite", "id", false, true, true},
		{"wrong platform", "anthropic", "id", false, true, false}, {"privacy required", "openai", "id", true, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			source := excelRecoveryGroup(t, "openai", "-src")
			dest := excelRecoveryGroup(t, tc.platform, "-dest")
			store, id := excelRecoveryAccount(t)
			excelRecoveryExec(t, `INSERT INTO account_groups(account_id,group_id) VALUES($1,$2)`, id, source)
			excelRecoveryExec(t, `UPDATE groups SET require_privacy_set=$2 WHERE id=$1`, dest, tc.privacy)
			excelRecoveryExec(t, `UPDATE accounts SET extra=extra || '{"openai_excel_bps_auto_move_on_403":true}' WHERE id=$1`, id)
			raw := tc.raw
			if raw == "id" {
				raw = fmt.Sprint(dest)
			}
			if raw != "" {
				excelRecoveryExec(t, `UPDATE accounts SET extra=jsonb_set(extra,'{openai_excel_bps_403_target_group_id}',$2::jsonb) WHERE id=$1`, id, raw)
			}
			row, err := store.Load(ctx, id)
			require.NoError(t, err)
			require.NoError(t, store.Disable403(ctx, id, row.Version, row.Fence, recoveryTestModel, tc.allowComposite))
			row, err = store.Load(ctx, id)
			require.NoError(t, err)
			require.Equal(t, "forbidden", row.State)
			if tc.move {
				require.Equal(t, []int64{dest}, excelGroupIDs(t, id))
			} else {
				require.Equal(t, []int64{source}, excelGroupIDs(t, id))
			}
		})
	}
}

func TestExcelRecoveryDispatchFences(t *testing.T) {
	for _, name := range []string{"grant version", "opt-outs and stale fence", "membership edit revert", "destination edit revert", "credentials edit revert", "policy edit revert"} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			src := excelRecoveryGroup(t, "openai", "-src")
			dest := excelRecoveryGroup(t, "openai", "-dest")
			store, id := excelRecoveryAccount(t)
			excelRecoveryExec(t, `INSERT INTO account_groups(account_id,group_id,priority) VALUES($1,$2,10)`, id, src)
			excelRecoveryExec(t, `UPDATE accounts SET extra=extra||jsonb_build_object('openai_excel_bps_auto_move_on_403',true,'openai_excel_bps_403_target_group_id',$2::bigint) WHERE id=$1`, id, dest)
			row, err := store.Load(ctx, id)
			require.NoError(t, err)
			switch name {
			case "grant version":
				row.Version++
			case "opt-outs and stale fence":
				excelRecoveryExec(t, `UPDATE accounts SET extra=extra-'{openai_excel_bps_auto_move_on_403}'::text[]-'{openai_excel_bps_auto_disable_403}'::text[] WHERE id=$1`, id)
			case "membership edit revert":
				for _, p := range []int{11, 10} {
					excelRecoveryExec(t, `UPDATE account_groups SET priority=$2 WHERE account_id=$1`, id, p)
				}
			case "destination edit revert":
				for _, s := range []bool{true, false} {
					excelRecoveryExec(t, `UPDATE groups SET require_privacy_set=$2 WHERE id=$1`, dest, s)
				}
			case "credentials edit revert":
				excelRecoveryExec(t, `UPDATE accounts SET credentials=credentials||'{"access_token":"fixture"}' WHERE id=$1`, id)
				excelRecoveryExec(t, `UPDATE accounts SET credentials=credentials-'access_token' WHERE id=$1`, id)
			case "policy edit revert":
				excelRecoveryExec(t, `UPDATE settings SET value=(value::jsonb||'{"enabled":false}')::text WHERE key='excel_bps_policy'`)
				excelRecoveryExec(t, `UPDATE settings SET value=(value::jsonb||'{"enabled":true}')::text WHERE key='excel_bps_policy'`)
			}
			require.ErrorIs(t, store.Disable403(ctx, id, row.Version, row.Fence, recoveryTestModel, false), service.ErrExcelConflict)
			require.Equal(t, []int64{src}, excelGroupIDs(t, id))
			history, err := store.History(ctx, id)
			require.NoError(t, err)
			require.Len(t, history, 1)
		})
	}
}

func TestExcelRecoveryUnclaimableDenials(t *testing.T) {
	for _, tc := range []struct{ name, mutation string }{
		{"legacy", `UPDATE excel_bps_grants SET denied_model=NULL WHERE account_id=$1`},
		{"empty model", `UPDATE excel_bps_grants SET denied_model='' WHERE account_id=$1`},
		{"expired grant", `UPDATE excel_bps_grants SET expires_at=clock_timestamp() WHERE account_id=$1`},
		{"unsupported", `UPDATE excel_bps_grants SET denied_model='out-of-scope' WHERE account_id=$1`},
		{"retired model", `UPDATE excel_bps_grants SET denied_model='gpt-5.5' WHERE account_id=$1`},
		{"account cooldown", `UPDATE accounts SET rate_limit_reset_at=clock_timestamp()+interval '1 hour' WHERE id=$1`},
		{"BPS model cooldown", `UPDATE accounts SET extra=extra || '{"model_rate_limits":{"bps:gpt-5.4":{"rate_limit_reset_at":"2099-01-01T00:00:00Z"}}}' WHERE id=$1`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			store, id := excelRecoveryAccount(t)
			if tc.name == "retired model" {
				excelRecoveryExec(t, `UPDATE accounts SET extra=extra||'{"openai_excel_bps_all_models":true}' WHERE id=$1`, id)
			}
			excelDeny(t, store, id)
			excelRecoveryExec(t, `UPDATE excel_bps_grants SET next_probe_at=now() WHERE account_id=$1`, id)
			excelRecoveryExec(t, tc.mutation, id)
			_, err := store.ClaimProbe(ctx, id)
			require.ErrorIs(t, err, service.ErrExcelConflict)
			claims, err := store.ClaimProbes(ctx, 1)
			require.NoError(t, err)
			require.Empty(t, claims)
			history, err := store.History(ctx, id)
			require.NoError(t, err)
			require.Equal(t, "disabled_403", history[0].Event)
		})
	}
}

func TestExcelRecoveryStaleLease(t *testing.T) {
	for _, phase := range []string{"begin", "recover"} {
		for _, mutation := range []string{"lease expired", "grant revoked", "consent withdrawn", "target changed and reverted", "quality hold added", "grant expired"} {
			t.Run(phase+"/"+mutation, func(t *testing.T) {
				ctx := context.Background()
				dest := excelRecoveryGroup(t, "openai", "-dest")
				store, id := excelRecoveryAccount(t)
				excelRecoveryExec(t, `UPDATE accounts SET extra=extra||jsonb_build_object('openai_excel_bps_recovery_group_id',$2::bigint) WHERE id=$1`, id, dest)
				excelRecoveryExec(t, `UPDATE settings SET value=(value::jsonb||jsonb_build_object('recovery_group_id',$1::bigint))::text WHERE key='excel_bps_policy'`, dest)
				excelDeny(t, store, id)
				excelRecoveryExec(t, `UPDATE excel_bps_grants SET next_probe_at=now() WHERE account_id=$1`, id)
				claim, err := store.ClaimProbe(ctx, id)
				require.NoError(t, err)
				if phase == "recover" {
					require.NoError(t, store.BeginProbe(ctx, claim))
				}
				switch mutation {
				case "lease expired":
					excelRecoveryExec(t, `UPDATE excel_bps_grants SET claim_until=now() WHERE account_id=$1`, id)
				case "grant expired":
					excelRecoveryExec(t, `UPDATE excel_bps_grants SET expires_at=now() WHERE account_id=$1`, id)
				case "grant revoked":
					require.NoError(t, store.Save(ctx, id, claim.Version, service.ExcelGrantRow{State: "revoked"}, "revoked"))
				case "consent withdrawn":
					excelRecoveryExec(t, `UPDATE accounts SET extra=extra||'{"openai_excel_bps_recovery_probe":false}' WHERE id=$1`, id)
				case "target changed and reverted":
					for _, s := range []string{"inactive", "active"} {
						excelRecoveryExec(t, `UPDATE groups SET status=$2 WHERE id=$1`, dest, s)
					}
				case "quality hold added":
					excelRecoveryExec(t, `WITH p AS (INSERT INTO scheduled_test_plans(account_id) VALUES($1) RETURNING id)
					INSERT INTO account_quality_holds(account_id,plan_id,kind,target,plan_epoch,account_epoch,run_id,model,path)
					SELECT $1,id,'model',$2,1,1,1,$2,'openai_responses' FROM p`, id, recoveryTestModel)
					t.Cleanup(func() { excelRecoveryExec(t, `DELETE FROM account_quality_holds WHERE account_id=$1`, id) })
				}
				if phase == "begin" {
					require.ErrorIs(t, store.BeginProbe(ctx, claim), service.ErrExcelConflict)
				} else {
					require.ErrorIs(t, store.Recover(ctx, id, claim.Version), service.ErrExcelConflict)
				}
				require.Empty(t, excelGroupIDs(t, id))
				_, err = store.ClaimProbe(ctx, id)
				require.ErrorIs(t, err, service.ErrExcelConflict)
			})
		}
	}
}

func TestExcelRecoveryIntervalAndAdditiveGroup(t *testing.T) {
	for _, tc := range []struct {
		value   string
		minutes int
	}{{`5`, 5}, {`10080`, 10080}, {`0`, 60}, {`"7"`, 60}} {
		t.Run(tc.value, func(t *testing.T) {
			ctx := context.Background()
			src := excelRecoveryGroup(t, "openai", "-src")
			dest := excelRecoveryGroup(t, "openai", "-dest")
			store, id := excelRecoveryAccount(t)
			excelRecoveryExec(t, `INSERT INTO account_groups(account_id,group_id) VALUES($1,$2)`, id, src)
			excelRecoveryExec(t, `UPDATE accounts SET extra=extra||jsonb_build_object('openai_excel_bps_recovery_group_id',$2::bigint,'openai_excel_bps_403_recovery_interval_minutes',$3::jsonb) WHERE id=$1`, id, dest, tc.value)
			excelRecoveryExec(t, `UPDATE settings SET value=(value::jsonb||jsonb_build_object('recovery_group_id',$1::bigint))::text WHERE key='excel_bps_policy'`, dest)
			excelDeny(t, store, id)
			checkInterval := func() {
				t.Helper()
				var secs float64
				require.NoError(t, integrationDB.QueryRow(`SELECT extract(epoch from (next_probe_at-clock_timestamp())) FROM excel_bps_grants WHERE account_id=$1`, id).Scan(&secs))
				require.InDelta(t, tc.minutes*60, secs, 3)
			}
			checkInterval()
			excelRecoveryExec(t, `UPDATE excel_bps_grants SET next_probe_at=now() WHERE account_id=$1`, id)
			claim, err := store.ClaimProbe(ctx, id)
			require.NoError(t, err)
			checkInterval()
			require.NoError(t, store.BeginProbe(ctx, claim))
			require.NoError(t, store.Recover(ctx, id, claim.Version))
			require.ElementsMatch(t, []int64{src, dest}, excelGroupIDs(t, id))
		})
	}
}

// Simulate an upgrade with real pre-263 consent and forbidden rows. Everything in the
// fixture schema, including both migrations' triggers and views, rolls back with tx.
func TestExcelRecoveryUpgradeRequiresNewConsent(t *testing.T) {
	tx, err := integrationDB.Begin()
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()
	_, err = tx.Exec(`CREATE SCHEMA excel_recovery_upgrade; SET LOCAL search_path TO excel_recovery_upgrade;
		CREATE TABLE accounts (id bigint PRIMARY KEY, credentials jsonb, extra jsonb, platform text, type text,
		parent_account_id bigint, proxy_id bigint, status text, schedulable boolean, expires_at timestamptz,
		auto_pause_on_expired boolean, deleted_at timestamptz, updated_at timestamptz);
		CREATE TABLE groups (id bigint PRIMARY KEY);
		CREATE TABLE settings (key text PRIMARY KEY, value text, updated_at timestamptz);
		CREATE TABLE account_groups (account_id bigint,group_id bigint);
		CREATE TABLE account_quality_holds (account_id bigint);`)
	require.NoError(t, err)
	apply := func(name string) {
		t.Helper()
		script, err := migrations.FS.ReadFile(name)
		require.NoError(t, err)
		_, err = tx.Exec(string(script))
		require.NoError(t, err)
	}
	apply("256_excel_authorization.sql")
	_, err = tx.Exec(`UPDATE settings SET value='{"enabled":true,"recovery_probe":true,"extra":123}' WHERE key='excel_bps_policy';
		INSERT INTO settings(key,value) VALUES('unrelated','plain text');
		INSERT INTO accounts(id,extra) VALUES (1,'{"openai_excel_bps_recovery_probe":true,"extra":123}'),(2,'{}');
		INSERT INTO excel_bps_grants(account_id,state,workspace_id,user_id,ciphertext,expires_at,next_probe_at)
		VALUES(1,'forbidden','workspace','user','sealed',now()+interval '1 hour',now());`)
	require.NoError(t, err)
	apply("263_excel_recovery_policy.sql")
	var preserved bool
	require.NoError(t, tx.QueryRow(`SELECT (SELECT extra='{"openai_excel_bps_recovery_probe":false,"extra":123}' FROM accounts WHERE id=1)
		AND (SELECT extra='{}' FROM accounts WHERE id=2)
		AND (SELECT value::jsonb='{"enabled":true,"recovery_probe":false,"extra":123}' FROM settings WHERE key='excel_bps_policy')
		AND (SELECT value='plain text' FROM settings WHERE key='unrelated')
		AND (SELECT state='forbidden' AND denied_model IS NULL AND NOT probe_started FROM excel_bps_grants WHERE account_id=1)`).Scan(&preserved))
	require.True(t, preserved)
}

func TestExcelRecoverySchedulerFailureRollsBack403(t *testing.T) {
	ctx := context.Background()
	src := excelRecoveryGroup(t, "openai", "-src")
	dest := excelRecoveryGroup(t, "openai", "-dest")
	store, id := excelRecoveryAccount(t)
	excelRecoveryExec(t, `INSERT INTO account_groups(account_id,group_id) VALUES($1,$2)`, id, src)
	excelRecoveryExec(t, `UPDATE accounts SET extra=extra||jsonb_build_object('openai_excel_bps_auto_move_on_403',true,'openai_excel_bps_403_target_group_id',$2::bigint) WHERE id=$1`, id, dest)
	row, err := store.Load(ctx, id)
	require.NoError(t, err)
	// Shadow the outbox only on this connection. Fail the final write, after the move,
	// disable and history inserts have all succeeded inside the transaction.
	conn, err := integrationDB.Conn(ctx)
	require.NoError(t, err)
	defer func() { _ = conn.Close() }()
	_, err = conn.ExecContext(ctx, `CREATE TEMPORARY TABLE scheduler_outbox (LIKE scheduler_outbox INCLUDING ALL, CHECK (event_type <> 'account_changed'))`)
	require.NoError(t, err)
	defer func() {
		_, err := conn.ExecContext(ctx, `DROP TABLE pg_temp.scheduler_outbox`)
		require.NoError(t, err)
	}()
	err = store.Disable403(context.WithValue(ctx, excelConnectionKey{}, conn), id, row.Version, row.Fence, recoveryTestModel, false)
	var dbErr *pq.Error
	require.ErrorAs(t, err, &dbErr)
	require.Equal(t, pq.ErrorCode("23514"), dbErr.Code)
	after, err := store.Load(ctx, id)
	require.NoError(t, err)
	require.Equal(t, *row, *after)
	require.Equal(t, []int64{src}, excelGroupIDs(t, id))
	history, err := store.History(ctx, id)
	require.NoError(t, err)
	require.Len(t, history, 1)
	var count int
	require.NoError(t, conn.QueryRowContext(ctx, `SELECT count(*) FROM scheduler_outbox`).Scan(&count))
	require.Zero(t, count)
}
