//go:build integration

package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func oauth429ConfirmedTask(accountID, revision int64) service.OAuth429Task {
	start := time.Now().Add(-time.Minute).UTC()
	task := service.OAuth429Task{
		AccountID: accountID, AccountEpoch: 1, Revision: revision, Generation: 1,
		Model: "gpt-6-sol", RequestModel: "gpt-6-sol", Endpoint: "/v1/responses",
		State: "running", TriggerID: "3654df60-9491-4e5f-9cf9-f0c19b0504a7", TriggeredAt: start,
		WindowStart: start.Add(-time.Hour), ExpiresAt: start.Add(time.Hour), SampleCount: 20, ErrorCount: 19, LimitedCount: 18,
	}
	for i := range service.OAuth429ConsecutiveLimit {
		at := start.Add(time.Duration(i+1) * time.Second)
		task.Runs = append(task.Runs, service.OAuth429Run{
			ID: fmt.Sprintf("run-%d", i), ResultID: fmt.Sprintf("result-%d", i), TriggerID: task.TriggerID,
			StartedAt: at, FinishedAt: at.Add(time.Millisecond), Verdict: "rate_limited", HTTPStatus: 429,
		})
	}
	return task
}

func oauth429ActionAccount(t *testing.T, db *sql.DB) int64 {
	t.Helper()
	var id int64
	err := db.QueryRow(`INSERT INTO accounts (name,platform,type,concurrency,schedulable,credentials,extra)
		VALUES ('test','openai','oauth',3,true,
		'{"access_token":"do-not-record","model_mapping":{"my-*":"ordinary","other":"other"},"compact_model_mapping":{"ordinary":"compact"}}',
		'{"custom_setting":1234567890123456789}') RETURNING id`).Scan(&id)
	require.NoError(t, err)
	return id
}

func oauth429ActionGroup(t *testing.T, db *sql.DB, name, platform, status string) int64 {
	t.Helper()
	var id int64
	err := db.QueryRow(`INSERT INTO groups (name,platform,status) VALUES ($1,$2,$3) RETURNING id`, name, platform, status).Scan(&id)
	require.NoError(t, err)
	return id
}

func oauth429ApplyInTx(t *testing.T, db *sql.DB, task *service.OAuth429Task, cfg service.OAuth429Config) error {
	t.Helper()
	ctx := context.Background()
	tx, err := db.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()
	if err := applyOAuth429Actions(ctx, tx, task, cfg); err != nil {
		return err
	}
	return tx.Commit()
}

func TestOAuth429ActionsCommitSelectedControlsAndEvidence(t *testing.T) {
	db := oauth429TestDB(t)
	id := oauth429ActionAccount(t, db)
	selected := oauth429ActionGroup(t, db, "selected", "openai", "active")
	keep := oauth429ActionGroup(t, db, "keep", "openai", "active")
	unbound := oauth429ActionGroup(t, db, "unbound", "openai", "active")
	_, err := db.Exec(`INSERT INTO account_groups (account_id,group_id,priority) VALUES ($1,$2,8),($1,$3,9)`, id, selected, keep)
	require.NoError(t, err)
	cfg := service.DefaultOAuth429Config()
	cfg.Enabled, cfg.LimitConcurrency, cfg.LimitModels, cfg.RemoveGroups = true, true, true, true
	cfg.TargetConcurrency = 9
	cfg.AllowedModels = []string{"my-good", "ordinary", "compact", "ungranted"}
	cfg.GroupIDs = []int64{selected, unbound}
	task := oauth429ConfirmedTask(id, cfg.Revision)
	require.NoError(t, oauth429ApplyInTx(t, db, &task, cfg))

	var concurrency, priority, count int
	var token, other, ordinary, compact string
	require.NoError(t, db.QueryRow(`SELECT concurrency, credentials->>'access_token', extra->>'custom_setting',
		credentials->'model_mapping', credentials->'compact_model_mapping' FROM accounts WHERE id=$1`, id).
		Scan(&concurrency, &token, &other, &ordinary, &compact))
	require.Equal(t, 3, concurrency)
	require.Equal(t, "do-not-record", token)
	require.Equal(t, "1234567890123456789", other)
	require.JSONEq(t, `{"my-good":"ordinary"}`, ordinary)
	require.JSONEq(t, `{"my-good":"compact"}`, compact)
	var groupID int64
	require.NoError(t, db.QueryRow(`SELECT group_id,priority FROM account_groups WHERE account_id=$1`, id).Scan(&groupID, &priority))
	require.Equal(t, keep, groupID)
	require.Equal(t, 9, priority)
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM account_groups WHERE account_id=$1`, id).Scan(&count))
	require.Equal(t, 1, count)

	var result struct {
		Before struct {
			GroupIDs []int64 `json:"group_ids"`
		} `json:"before"`
		After struct {
			GroupIDs []int64 `json:"group_ids"`
		} `json:"after"`
		Selected []int64 `json:"selected_group_ids"`
	}
	require.NoError(t, json.Unmarshal(task.ActualActions, &result))
	require.Equal(t, []int64{selected}, result.Before.GroupIDs)
	require.Equal(t, []int64{}, result.After.GroupIDs)
	require.Equal(t, []int64{selected, unbound}, result.Selected)
	require.NotContains(t, string(task.ActualActions), "do-not-record")
	var trigger, reason, before, after string
	var runs int
	require.NoError(t, db.QueryRow(`SELECT details->>'trigger_id',reason,jsonb_array_length(details->'runs'),before_state,after_state
		FROM account_action_audit WHERE account_id=$1 AND source='oauth_429'`, id).Scan(&trigger, &reason, &runs, &before, &after))
	require.Equal(t, task.TriggerID, trigger)
	require.Equal(t, "five_consecutive_429", reason)
	require.Equal(t, 5, runs)
	require.NotContains(t, before+after, "do-not-record")
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM scheduler_outbox WHERE account_id=$1 AND event_type='account_groups_changed'
		AND payload->'group_ids' = jsonb_build_array($2::bigint)`, id, selected).Scan(&count))
	require.Equal(t, 1, count)
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM scheduler_outbox WHERE account_id=$1 AND event_type='account_changed'`, id).Scan(&count))
	require.Equal(t, 1, count)
}

func TestOAuth429ActionsEmptyIntersectionPauses(t *testing.T) {
	db := oauth429TestDB(t)
	id := oauth429ActionAccount(t, db)
	cfg := service.DefaultOAuth429Config()
	cfg.Enabled, cfg.LimitModels = true, true
	cfg.AllowedModels = []string{"my-bad", "ordinary"} // compact destination is outside this whitelist.
	task := oauth429ConfirmedTask(id, cfg.Revision)
	require.NoError(t, oauth429ApplyInTx(t, db, &task, cfg))
	var schedulable bool
	var concurrency int
	var ordinary, compact string
	require.NoError(t, db.QueryRow(`SELECT schedulable,concurrency,credentials->'model_mapping',credentials->'compact_model_mapping' FROM accounts WHERE id=$1`, id).
		Scan(&schedulable, &concurrency, &ordinary, &compact))
	require.False(t, schedulable)
	require.Equal(t, 3, concurrency)
	require.JSONEq(t, `{"my-*":"ordinary","other":"other"}`, ordinary)
	require.JSONEq(t, `{"ordinary":"compact"}`, compact)
	require.NotContains(t, string(task.ActualActions), "concurrency")
	require.NotContains(t, string(task.ActualActions), "group_ids")
}

func TestOAuth429ActionsRequireAuthorizedGroupsAtSaveAndApply(t *testing.T) {
	db := oauth429TestDB(t)
	ctx := context.Background()
	repo := NewOAuth429Repository(db)
	id := oauth429ActionAccount(t, db)
	selected := oauth429ActionGroup(t, db, "authorized", "openai", "active")
	wrongPlatform := oauth429ActionGroup(t, db, "wrong", "anthropic", "active")
	disabled := oauth429ActionGroup(t, db, "unused", "openai", "disabled")
	deleted := oauth429ActionGroup(t, db, "deleted", "openai", "active")
	_, err := db.Exec(`UPDATE groups SET deleted_at=now() WHERE id=$1`, deleted)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO account_groups(account_id,group_id) VALUES ($1,$2)`, id, selected)
	require.NoError(t, err)
	initial, err := repo.Config(ctx)
	require.NoError(t, err)
	cfg := initial
	cfg.Enabled, cfg.RemoveGroups, cfg.LimitConcurrency = true, true, true
	for _, invalid := range []int64{wrongPlatform, disabled, deleted, deleted + 1000000} {
		cfg.GroupIDs = []int64{selected, invalid}
		_, err := repo.SaveConfig(ctx, cfg)
		require.True(t, infraerrors.IsBadRequest(err))
	}
	cfg.GroupIDs = []int64{selected}
	_, err = repo.SaveConfig(adminaccess.WithPrincipal(ctx, &adminaccess.Principal{}), cfg)
	require.Error(t, err)
	got, err := repo.Config(ctx)
	require.NoError(t, err)
	require.Equal(t, initial, got)
	cfg, err = repo.SaveConfig(ctx, cfg)
	require.NoError(t, err)
	_, err = db.Exec(`UPDATE groups SET platform='gemini' WHERE id=$1`, selected)
	require.NoError(t, err)
	task := oauth429ConfirmedTask(id, cfg.Revision)
	require.True(t, infraerrors.IsBadRequest(oauth429ApplyInTx(t, db, &task, cfg)))
	var concurrency, bindings int
	require.NoError(t, db.QueryRow(`SELECT concurrency,(SELECT COUNT(*) FROM account_groups WHERE account_id=$1) FROM accounts WHERE id=$1`, id).
		Scan(&concurrency, &bindings))
	require.Equal(t, 3, concurrency)
	require.Equal(t, 1, bindings)
	require.Empty(t, task.ActualActions)
}

func TestOAuth429ActionsOutboxFailureRollsBack(t *testing.T) {
	db := oauth429TestDB(t)
	id := oauth429ActionAccount(t, db)
	selected := oauth429ActionGroup(t, db, "remove", "openai", "active")
	_, err := db.Exec(`INSERT INTO account_groups(account_id,group_id) VALUES ($1,$2)`, id, selected)
	require.NoError(t, err)
	_, err = db.Exec(`ALTER TABLE scheduler_outbox ADD CONSTRAINT test_reject_change CHECK (event_type <> 'account_changed')`)
	require.NoError(t, err)
	cfg := service.DefaultOAuth429Config()
	cfg.Enabled, cfg.RemoveGroups, cfg.LimitConcurrency, cfg.LimitModels = true, true, true, true
	cfg.AllowedModels = []string{"other"}
	cfg.GroupIDs = []int64{selected}
	task := oauth429ConfirmedTask(id, cfg.Revision)
	err = oauth429ApplyInTx(t, db, &task, cfg)
	require.ErrorContains(t, err, "test_reject_change")
	require.Empty(t, task.ActualActions)
	var concurrency, bindings, audits, events int
	var mapping string
	require.NoError(t, db.QueryRow(`SELECT concurrency, credentials->'model_mapping',
		(SELECT COUNT(*) FROM account_groups WHERE account_id=$1 AND group_id=$2),
		(SELECT COUNT(*) FROM account_action_audit WHERE account_id=$1),
		(SELECT COUNT(*) FROM scheduler_outbox WHERE account_id=$1)
		FROM accounts WHERE id=$1`, id, selected).Scan(&concurrency, &mapping, &bindings, &audits, &events))
	require.Equal(t, 3, concurrency)
	require.JSONEq(t, `{"my-*":"ordinary","other":"other"}`, mapping)
	require.Equal(t, 1, bindings)
	require.Zero(t, audits)
	require.Zero(t, events)
}
