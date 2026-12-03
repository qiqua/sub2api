//go:build integration

package repository

import (
	"context"
	"testing"

	"github.com/Wei-Shaw/sub2api/migrations"
	"github.com/stretchr/testify/require"
)

func TestAPIKeyConcurrencyLimitMigrationUpgrade(t *testing.T) {
	tx := testTx(t)
	ctx := context.Background()
	migration, err := migrations.FS.ReadFile("254_api_key_concurrency_limit.sql")
	require.NoError(t, err)
	// Reproduce a pre-254 table and its existing trigger in a rollback-only schema.
	_, err = tx.ExecContext(ctx, `CREATE SCHEMA key_limit_upgrade;
		SET LOCAL search_path TO key_limit_upgrade, public;
		CREATE TABLE api_keys (key text PRIMARY KEY, status text, user_id bigint, group_id bigint,
			deleted_at timestamptz, expires_at timestamptz, ip_whitelist jsonb, ip_blacklist jsonb);
		INSERT INTO api_keys(key) VALUES ('sk-limit-upgrade');`)
	require.NoError(t, err)
	prior, err := migrations.FS.ReadFile("184_auth_cache_invalidation_outbox.sql")
	require.NoError(t, err)
	// The previous migration also installs triggers for user and group changes.
	_, err = tx.ExecContext(ctx, `CREATE TABLE users (id bigint PRIMARY KEY);
		CREATE TABLE groups (id bigint PRIMARY KEY);
		CREATE TABLE user_allowed_groups (user_id bigint, group_id bigint)`)
	require.NoError(t, err)
	_, err = tx.ExecContext(ctx, string(prior))
	require.NoError(t, err)
	_, err = tx.ExecContext(ctx, string(migration))
	require.NoError(t, err)

	var limit, events int
	require.NoError(t, tx.QueryRowContext(ctx, `SELECT concurrency_limit FROM api_keys WHERE key='sk-limit-upgrade'`).Scan(&limit))
	require.Zero(t, limit)
	require.NoError(t, tx.QueryRowContext(ctx, `INSERT INTO api_keys(key) VALUES ('sk-limit-new') RETURNING concurrency_limit`).Scan(&limit))
	require.Zero(t, limit)
	for _, value := range []int{2147483647, 2147483647, 0} {
		_, err = tx.ExecContext(ctx, `UPDATE api_keys SET concurrency_limit=$1 WHERE key='sk-limit-upgrade'`, value)
		require.NoError(t, err)
	}
	require.NoError(t, tx.QueryRowContext(ctx, `SELECT count(*) FROM auth_cache_invalidation_outbox
		WHERE cache_key = encode(sha256(convert_to('sk-limit-upgrade','UTF8')), 'hex')`).Scan(&events))
	require.Equal(t, 2, events, "outbox receives one event per actual limit change")
	for _, value := range []string{"NULL", "-1", "2147483648"} {
		_, err = tx.ExecContext(ctx, `SAVEPOINT before_bad_limit`)
		require.NoError(t, err)
		_, err = tx.ExecContext(ctx, `UPDATE api_keys SET concurrency_limit=`+value)
		require.Error(t, err)
		_, err = tx.ExecContext(ctx, `ROLLBACK TO SAVEPOINT before_bad_limit`)
		require.NoError(t, err)
	}
}
