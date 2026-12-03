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
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/Wei-Shaw/sub2api/migrations"
	"github.com/stretchr/testify/require"
)

func oauthImportDB(t *testing.T) *sql.DB {
	t.Helper()
	schema := fmt.Sprintf("oauth_import_%d", time.Now().UnixNano())
	_, err := integrationDB.Exec("CREATE SCHEMA " + schema)
	require.NoError(t, err)
	t.Cleanup(func() { _, err := integrationDB.Exec("DROP SCHEMA " + schema + " CASCADE"); require.NoError(t, err) })
	db := openGroupUsageRollupSchemaDB(t, schema, "UTC")
	for _, table := range []string{"accounts", "groups", "account_groups", "scheduler_outbox"} {
		_, err := db.Exec("CREATE TABLE " + table + " (LIKE public." + table + " INCLUDING ALL)")
		require.NoError(t, err)
	}
	migration, err := migrations.FS.ReadFile("260_oauth_import_config.sql")
	require.NoError(t, err)
	_, err = db.Exec(string(migration))
	require.NoError(t, err)
	return db
}

func TestOAuthImportPolicyAndCreationTransaction(t *testing.T) {
	db := oauthImportDB(t)
	ctx := context.Background()
	repo := NewOAuthImportConfigRepository(db)
	var groupID, otherID int64
	require.NoError(t, db.QueryRow(`INSERT INTO groups(name,platform) VALUES('initial','openai') RETURNING id`).Scan(&groupID))
	require.NoError(t, db.QueryRow(`INSERT INTO groups(name,platform) VALUES('other','gemini') RETURNING id`).Scan(&otherID))
	patch := func(jsonText string) (service.OAuthImportPolicy, error) {
		var fields map[string]json.RawMessage
		require.NoError(t, json.Unmarshal([]byte(jsonText), &fields))
		return repo.PatchPolicy(ctx, "openai", fields)
	}
	_, err := patch(fmt.Sprintf(`{"enabled":true,"group_ids":[%d],"priority":6,"rate_multiplier":2.5,"bps_enabled":true,"bps_model_ids":["gpt-5"]}`, groupID))
	require.NoError(t, err)
	_, err = patch(fmt.Sprintf(`{"group_ids":[%d]}`, otherID))
	require.Error(t, err)
	for _, j := range []bool{false, true} {
		for _, m := range []bool{false, true} {
			_, err = patch(fmt.Sprintf(`{"json_auto_schedule":%t,"two_fa_auto_schedule":%t}`, j, m))
			require.NoError(t, err)
			policy, err := repo.GetPolicy(ctx, "openai")
			require.NoError(t, err)
			require.Equal(t, []int64{groupID}, policy.GroupIDs)
			require.True(t, policy.BPSEnabled)
			for source, want := range map[service.OAuthImportSource]bool{service.OAuthImportJSON: j, service.OAuthImportTwoFA: m} {
				name := fmt.Sprintf("%s-%t-%t", source, j, m)
				in := &service.CreateAccountInput{Name: name, Platform: "openai", Type: "oauth", Credentials: map[string]any{"access_token": name}, Extra: map[string]any{"schedulable": true}}
				a, created, err := repo.CreateImport(ctx, in, source)
				require.NoError(t, err)
				require.True(t, created)
				var sched, bps bool
				var priority, groups, events int
				var rate float64
				require.NoError(t, db.QueryRow(`SELECT schedulable,priority,rate_multiplier,(extra->>'openai_excel_bps')::bool,(SELECT count(*) FROM account_groups WHERE account_id=a.id AND group_id=$2),(SELECT count(*) FROM scheduler_outbox WHERE account_id=a.id) FROM accounts a WHERE id=$1`, a.ID, groupID).Scan(&sched, &priority, &rate, &bps, &groups, &events))
				require.Equal(t, want, sched)
				require.Equal(t, 6, priority)
				require.Equal(t, 2.5, rate)
				require.True(t, bps)
				require.Equal(t, 1, groups)
				require.Equal(t, 1, events)
				// Manually recovered, renamed and rotated account must survive an import retry.
				_, err = db.Exec(`UPDATE accounts SET name='edited',credentials='{}',priority=71,rate_multiplier=0.7,schedulable=true WHERE id=$1`, a.ID)
				require.NoError(t, err)
				existing, created, err := repo.CreateImport(ctx, in, source)
				require.NoError(t, err)
				require.False(t, created)
				require.Equal(t, a.ID, existing.ID)
				require.True(t, existing.Schedulable)
				require.NoError(t, db.QueryRow(`SELECT priority,rate_multiplier FROM accounts WHERE id=$1`, a.ID).Scan(&priority, &rate))
				require.Equal(t, 71, priority)
				require.Equal(t, 0.7, rate)
			}
		}
	}
	input := &service.CreateAccountInput{Name: "metadata", Platform: "openai", Type: "oauth", Credentials: map[string]any{}, Extra: map[string]any{"schedulable": true}}
	a, created, err := repo.CreateImport(ctx, input, service.OAuthImportJSON)
	require.NoError(t, err)
	require.True(t, created)
	require.False(t, a.Schedulable)
	require.Equal(t, "missing_credentials", a.Extra["oauth_import_pause_reason"])
	restricted := adminaccess.WithPrincipal(ctx, &adminaccess.Principal{})
	_, err = repo.PatchPolicy(restricted, "openai", map[string]json.RawMessage{})
	require.Error(t, err)
	_, _, err = repo.CreateImport(restricted, input, service.OAuthImportJSON)
	require.Error(t, err)
	var previousGroups int
	require.NoError(t, db.QueryRow(`SELECT count(*) FROM account_groups`).Scan(&previousGroups))
	_, err = db.Exec(`ALTER TABLE scheduler_outbox ADD CONSTRAINT reject_new_account_events CHECK (account_id IS NULL) NOT VALID`)
	require.NoError(t, err)
	input.Name = "rollback"
	_, _, err = repo.CreateImport(ctx, input, service.OAuthImportJSON)
	require.Error(t, err)
	var accounts, memberships int
	require.NoError(t, db.QueryRow(`SELECT (SELECT count(*) FROM accounts WHERE name='rollback'),(SELECT count(*) FROM account_groups)`).Scan(&accounts, &memberships))
	require.Zero(t, accounts)
	require.Equal(t, previousGroups, memberships)
}

func TestOAuthImportLegacyAndConcurrentIdentity(t *testing.T) {
	db := oauthImportDB(t)
	ctx := context.Background()
	repo := NewOAuthImportConfigRepository(db)
	var oldID int64
	require.NoError(t, db.QueryRow(`INSERT INTO accounts(name,type,platform,credentials,schedulable) VALUES ('old','oauth','openai','{"chatgpt_account_id":"team","chatgpt_user_id":"alice","refresh_token":"legacy"}',false) RETURNING id`).Scan(&oldID))
	in := &service.CreateAccountInput{Name: "renamed", Type: "oauth", Platform: "openai", Credentials: map[string]any{"chatgpt_account_id": "team", "chatgpt_user_id": "alice", "refresh_token": "rotated"}}
	a, created, err := repo.CreateImport(ctx, in, service.OAuthImportTwoFA)
	require.NoError(t, err)
	require.False(t, created)
	require.Equal(t, oldID, a.ID)
	require.False(t, a.Schedulable)
	in.Credentials["chatgpt_user_id"] = "bob"
	type outcome struct {
		account *service.Account
		created bool
		err     error
	}
	start := make(chan struct{})
	results := make(chan outcome, 2)
	for _, source := range []service.OAuthImportSource{service.OAuthImportJSON, service.OAuthImportTwoFA} {
		go func(source service.OAuthImportSource) {
			<-start
			a, created, err := repo.CreateImport(ctx, in, source)
			results <- outcome{a, created, err}
		}(source)
	}
	close(start)
	first, second := <-results, <-results
	require.NoError(t, first.err)
	require.NoError(t, second.err)
	require.NotEqual(t, first.created, second.created)
	require.Equal(t, first.account.ID, second.account.ID)
	require.NotEqual(t, oldID, first.account.ID)
}
