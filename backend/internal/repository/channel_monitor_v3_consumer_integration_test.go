//go:build integration

package repository

import (
	"context"
	"database/sql"
	"fmt"
	"testing"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/Wei-Shaw/sub2api/migrations"
	"github.com/stretchr/testify/require"
)

// V2 recompute rewrites a time range across every group, and V3 has singleton
// settings. Keep both, including pruning and foreign-key cascades, test-local.
func channelMonitorV3TestDB(t *testing.T) (*sql.DB, *dbent.Client) {
	t.Helper()
	schema := fmt.Sprintf("monitor_v3_%d", time.Now().UnixNano())
	_, err := integrationDB.Exec(`CREATE SCHEMA ` + schema)
	require.NoError(t, err)
	t.Cleanup(func() {
		_, err := integrationDB.Exec(`DROP SCHEMA ` + schema + ` CASCADE`)
		require.NoError(t, err)
	})
	db := openGroupUsageRollupSchemaDB(t, schema, "Asia/Shanghai")
	for _, name := range []string{"users", "api_keys", "groups", "accounts", "account_groups", "usage_logs", "ops_error_logs"} {
		_, err := db.Exec(`CREATE TABLE ` + name + ` (LIKE public.` + name + ` INCLUDING ALL)`)
		require.NoError(t, err)
	}
	for _, file := range []string{"194_channel_monitor_v2.sql", "199_channel_monitor_v2_fixed_rollups.sql", "258_channel_monitor_v3.sql"} {
		migration, err := migrations.FS.ReadFile(file)
		require.NoError(t, err)
		_, err = db.Exec(string(migration))
		require.NoError(t, err, file)
	}
	client := dbent.NewClient(dbent.Driver(entsql.OpenDB(dialect.Postgres, db)))
	return db, client
}

func TestChannelMonitorV3StatusAndIncidentsFromV2Sources(t *testing.T) {
	ctx := context.Background()
	db, client := channelMonitorV3TestDB(t)
	repo := NewChannelMonitorV3Repository(db)
	svc := service.NewChannelMonitorV3Service(repo, NewGroupRepository(client, db))
	group := mustCreateGroup(t, client, &service.Group{Name: "selected", Platform: service.PlatformOpenAI})
	other := mustCreateGroup(t, client, &service.Group{Name: "private", Platform: service.PlatformOpenAI})
	category, err := svc.CreateCategory(ctx, service.ChannelMonitorV3CategoryInput{Name: "Providers"})
	require.NoError(t, err)
	create := func(name string, id int64, models []string) *service.ChannelMonitorV3Component {
		t.Helper()
		c, err := svc.CreateComponent(ctx, service.ChannelMonitorV3ComponentInput{
			Name: name, GroupID: id, CategoryID: &category.ID, Models: models, Enabled: true,
		})
		require.NoError(t, err)
		return c
	}
	multi := create("Pair", group.ID, []string{" a ", "b", "a"})
	require.Equal(t, []string{"a", "b"}, multi.Models)
	require.Equal(t, "a", multi.Model)
	single := create("One", group.ID, []string{"a"})
	whole := create("All", group.ID, nil)
	private := create("Private", other.ID, []string{"a"})
	empty := create("Empty", group.ID, []string{"absent"})
	cfg, err := repo.GetConfig(ctx)
	require.NoError(t, err)
	// M01 must hold even when the admin counts context_limit. Authentication
	// exercises the separate configurable health exclusion.
	cfg.IgnoredErrorCategories = []string{"authentication"}
	cfg.IntervalMinutes = 10
	_, err = svc.UpdateConfig(ctx, *cfg, 0)
	require.NoError(t, err)

	at := time.Now().UTC().Truncate(10 * time.Minute).Add(-20 * time.Minute)
	exec := func(q string, args ...any) {
		t.Helper()
		_, err := db.ExecContext(ctx, q, args...)
		require.NoError(t, err)
	}
	// a: 1 success, 2 provider failures; b: 2 successes; c: 5 successes.
	// Same-name traffic from a different visible group must never affect a/b.
	usage := func(groupID int64, model string, count, ttft, requestType int, cost float64) {
		t.Helper()
		exec(`INSERT INTO usage_logs (user_id, api_key_id, account_id, group_id, request_id, model, requested_model,
			first_token_ms, duration_ms, request_type, actual_cost, created_at)
			SELECT 1, 1, 1, $1, gen_random_uuid()::text,
				'provider-alias', $2, $4, 90000, $5, $6, $7 FROM generate_series(1, $3::int) n`,
			groupID, model, count, ttft, requestType, cost, at)
	}
	usage(group.ID, "a", 1, 80, 1, 1)
	usage(group.ID, "b", 2, 1999, 1, 1)
	usage(group.ID, "c", 5, 8999, 1, 1)
	usage(other.ID, "a", 6, 14999, 1, 1)
	usage(group.ID, "a", 8, 60000, 4, 1) // billed policy rows
	usage(group.ID, "a", 8, 60000, 1, 0) // zero-cost placeholders
	exec(`INSERT INTO ops_error_logs (group_id, platform, requested_model, error_phase, error_owner,
		error_source, error_type, status_code, upstream_status_code, is_business_limited, created_at)
		VALUES ($1, 'openai', 'a', 'upstream', 'provider', 'upstream', 'failed', 502, 502, false, $2),
		       ($1, 'openai', 'a', 'upstream', 'provider', 'upstream', 'failed', 502, 502, false, $2),
		       ($1, 'openai', 'b', 'request', 'client', 'client_request', 'unauthorized', 401, NULL, false, $2),
		       ($1, 'openai', 'a', 'request', 'client', 'client_request', 'context_limit', 400, 400, true, $2),
		       ($1, 'openai', 'a', 'upstream', 'provider', 'upstream', 'failed', 413, 413, false, $2)`, group.ID, at)
	require.NoError(t, NewChannelMonitorV2Repository(db).RecomputeRange(ctx, at, at.Add(10*time.Minute)))

	status, err := svc.Status(ctx, service.ChannelMonitorV3Viewer{Admin: true}, nil)
	require.NoError(t, err)
	require.Len(t, status.Categories, 1)
	components := map[int64]service.ChannelMonitorV3ComponentStatus{}
	for _, component := range status.Categories[0].Components {
		components[component.ID] = component
	}
	require.Len(t, components, 5)
	for _, want := range []struct {
		id, requests, errors, ignored, p50 int64
		availability                       float64
	}{
		{single.ID, 3, 2, 0, 100, 100.0 / 3},
		{multi.ID, 5, 2, 1, 2000, 60},
		{whole.ID, 10, 2, 1, 10000, 80},
		{private.ID, 6, 0, 0, 15000, 100},
	} {
		item := components[want.id]
		require.Equal(t, want.requests, item.Requests, item.Name)
		require.NotNil(t, item.Availability, item.Name)
		require.InDelta(t, want.availability, *item.Availability, 1e-8, item.Name)
		var cells []*service.ChannelMonitorV3Cell
		for _, cell := range item.Cells {
			if cell != nil {
				cells = append(cells, cell)
			}
		}
		require.Len(t, cells, 1, item.Name)
		cell := cells[0]
		require.True(t, at.Equal(cell.Start))
		require.Equal(t, want.requests, cell.Requests)
		require.Equal(t, want.errors, cell.Errors)
		require.Equal(t, want.ignored, cell.IgnoredErrors)
		require.NotNil(t, cell.TTFTP50Ms)
		require.Equal(t, want.p50, *cell.TTFTP50Ms, item.Name)
		require.InDelta(t, want.availability/100, cell.SuccessRate, 1e-8)
		if want.errors > 0 {
			require.Equal(t, "upstream_5xx", cell.TopError)
		}
	}
	require.Nil(t, components[empty.ID].Availability)
	require.Equal(t, service.ChannelMonitorV3StatusUnknown, components[empty.ID].Status)
	page, err := svc.Incidents(ctx, service.ChannelMonitorV3Viewer{Admin: true}, 1, 20)
	require.NoError(t, err)
	require.Len(t, page.Items, 3)
	wantRequests := map[int64]int64{single.ID: 3, multi.ID: 5, whole.ID: 10}
	for _, incident := range page.Items {
		require.Contains(t, wantRequests, incident.ComponentID)
		require.Equal(t, wantRequests[incident.ComponentID], incident.Requests)
		require.Equal(t, int64(2), incident.Errors)
		require.Equal(t, "upstream_5xx", incident.TopError)
		delete(wantRequests, incident.ComponentID)
	}

	viewer := service.ChannelMonitorV3Viewer{AllowedGroups: map[int64]bool{other.ID: true}}
	visible, err := svc.Status(ctx, viewer, nil)
	require.NoError(t, err)
	require.Len(t, visible.Categories, 1)
	require.Len(t, visible.Categories[0].Components, 1)
	row := visible.Categories[0].Components[0]
	require.Equal(t, private.ID, row.ID)
	require.Zero(t, row.GroupID)
	require.Zero(t, row.Requests)
	page, err = svc.Incidents(ctx, viewer, 1, 20)
	require.NoError(t, err)
	require.Zero(t, page.Total)
}

func TestChannelMonitorV3RejectsUnavailableSources(t *testing.T) {
	ctx := context.Background()
	db, client := channelMonitorV3TestDB(t)
	repo := NewChannelMonitorV3Repository(db)
	svc := service.NewChannelMonitorV3Service(repo, NewGroupRepository(client, db))
	allowed := mustCreateGroup(t, client, &service.Group{Name: "restricted", Platform: service.PlatformOpenAI,
		ModelAllowlist: service.GroupModelAllowlist{Enabled: true, Models: []string{"alpha"}}})
	disabled := mustCreateGroup(t, client, &service.Group{Name: "disabled", Status: "disabled"})
	for _, input := range []service.ChannelMonitorV3ComponentInput{
		{Name: "missing", GroupID: 999999999},
		{Name: "disabled", GroupID: disabled.ID},
		{Name: "bad secondary", GroupID: allowed.ID, Models: []string{"alpha", "beta"}},
	} {
		_, err := svc.CreateComponent(ctx, input)
		require.ErrorIs(t, err, service.ErrChannelMonitorV3Invalid)
	}
	rows, err := repo.ListComponents(ctx)
	require.NoError(t, err)
	require.Empty(t, rows)
}
