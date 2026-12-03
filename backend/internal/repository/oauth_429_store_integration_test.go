//go:build integration

package repository

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/Wei-Shaw/sub2api/migrations"
	"github.com/stretchr/testify/require"
)

// Workers commit on independent connections. Install the real migration in a
// private schema so leases, account triggers and config changes are isolated.
func oauth429TestDB(t *testing.T) *sql.DB {
	t.Helper()
	schema := fmt.Sprintf("oauth429_%d", time.Now().UnixNano())
	_, err := integrationDB.Exec(`CREATE SCHEMA ` + schema)
	require.NoError(t, err)
	t.Cleanup(func() {
		_, err := integrationDB.Exec(`DROP SCHEMA ` + schema + ` CASCADE`)
		require.NoError(t, err)
	})
	u, err := url.Parse(integrationDSN)
	require.NoError(t, err)
	q := u.Query()
	q.Set("search_path", schema+",public")
	u.RawQuery = q.Encode()
	db, err := sql.Open("postgres", u.String())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	for _, table := range []string{"accounts", "proxies", "account_groups", "groups", "account_action_audit", "scheduler_outbox"} {
		_, err := db.Exec(`CREATE TABLE ` + table + ` (LIKE public.` + table + ` INCLUDING ALL)`)
		require.NoError(t, err)
	}
	migration, err := migrations.FS.ReadFile("257_oauth_429_review.sql")
	require.NoError(t, err)
	_, err = db.Exec(string(migration))
	require.NoError(t, err)
	return db
}

func TestOAuth429StoreConfigUsesRevision(t *testing.T) {
	db := oauth429TestDB(t)
	repo := NewOAuth429Repository(db)
	ctx := context.Background()
	initial, err := repo.Config(ctx)
	require.NoError(t, err)
	require.Equal(t, service.DefaultOAuth429Config(), initial)
	next := initial
	next.Enabled = true
	next, err = repo.SaveConfig(ctx, next)
	require.NoError(t, err)
	require.Greater(t, next.Revision, initial.Revision)
	_, err = repo.SaveConfig(ctx, initial)
	require.ErrorIs(t, err, service.ErrOAuth429RevisionConflict)
	invalid := next
	invalid.MinSamples = 1
	_, err = repo.SaveConfig(ctx, invalid)
	require.Error(t, err)
	got, err := repo.Config(ctx)
	require.NoError(t, err)
	require.Equal(t, next, got)
}
