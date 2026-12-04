//go:build integration

package repository

import (
	"context"
	"database/sql"
	"fmt"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func excelTestAccount(t *testing.T) int64 {
	t.Helper()
	a := mustCreateAccount(t, integrationEntClient, &service.Account{
		Name: t.Name(), Platform: service.PlatformOpenAI, Type: service.AccountTypeOAuth,
		Credentials: map[string]any{"chatgpt_account_id": "workspace", "chatgpt_user_id": "user"},
		Extra:       map[string]any{"openai_excel_bps": true, "openai_excel_bps_auto_disable_403": true, "openai_excel_bps_recovery_probe": true},
	})
	t.Cleanup(func() {
		_, err := integrationDB.Exec(`DELETE FROM accounts WHERE id=$1`, a.ID)
		require.NoError(t, err)
	})
	return a.ID
}

func excelTestGrant() service.ExcelGrantRow {
	return service.ExcelGrantRow{State: "ready", Ciphertext: "sealed envelope", AccountID: "workspace", UserID: "user", ExpiresAt: time.Now().Add(time.Hour)}
}

func TestAccountEpochsWithLegacyExtra(t *testing.T) {
	tx, err := integrationDB.Begin()
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()

	var id, quality, excel int64
	err = tx.QueryRow(`INSERT INTO accounts (name, platform, type, extra)
		VALUES ($1, $2, $3, '{"privacy_mode":"private"}')
		RETURNING id, quality_config_epoch, excel_config_epoch`, t.Name(), service.PlatformAnthropic, service.AccountTypeOAuth).Scan(&id, &quality, &excel)
	require.NoError(t, err)
	for _, step := range []struct {
		platform     string
		extra        string
		qualityDelta int64
		excelChanged bool
	}{
		{service.PlatformAnthropic, `"legacy"`, 1, true},
		{service.PlatformAnthropic, `"legacy"`, 0, false},
		{service.PlatformAnthropic, `[{"openai_excel_bps":true}]`, 1, false},
		{service.PlatformAnthropic, `null`, 1, false},
		{service.PlatformAnthropic, `{"quota_used":1}`, 1, false},
		{service.PlatformAnthropic, `{"quota_used":2}`, 0, false},
		{service.PlatformOpenAI, `{"quota_used":2}`, 1, true},
		{service.PlatformOpenAI, `{"quota_used":2,"openai_excel_bps":true}`, 0, true},
		{service.PlatformOpenAI, `{"openai_excel_bps":true,"privacy_mode":"private"}`, 1, true},
	} {
		var nextQuality, nextExcel int64
		err := tx.QueryRow(`UPDATE accounts SET platform=$2, extra=$3::jsonb WHERE id=$1
			RETURNING quality_config_epoch, excel_config_epoch`, id, step.platform, step.extra).Scan(&nextQuality, &nextExcel)
		require.NoError(t, err, "extra=%s", step.extra)
		require.Equal(t, quality+step.qualityDelta, nextQuality, "quality epoch for extra=%s", step.extra)
		if step.excelChanged {
			require.Greater(t, nextExcel, excel, "Excel epoch for extra=%s", step.extra)
		} else {
			require.Equal(t, excel, nextExcel, "Excel epoch for extra=%s", step.extra)
		}
		quality, excel = nextQuality, nextExcel
	}
}

func TestExcelAuthorizationCASAndPending(t *testing.T) {
	ctx := context.Background()
	id := excelTestAccount(t)
	store := NewExcelAuthorizationRepository(integrationDB)
	row, err := store.Load(ctx, id)
	require.NoError(t, err)
	require.Nil(t, row)
	until := time.Now().Add(time.Minute)
	require.NoError(t, store.PutPending(ctx, id, 11, "first", "ct1", until))
	require.NoError(t, store.PutPending(ctx, id, 11, "second", "ct2", until))
	_, err = store.TakePending(ctx, id, 11, "first")
	require.Error(t, err)
	_, err = store.TakePending(ctx, id, 12, "second")
	require.Error(t, err)
	ct, err := store.TakePending(ctx, id, 11, "second")
	require.NoError(t, err)
	require.Equal(t, "ct2", ct)
	_, err = store.TakePending(ctx, id, 11, "second")
	require.Error(t, err)

	grant := excelTestGrant()
	grant.UserID = "different user"
	require.ErrorIs(t, store.Save(ctx, id, 0, grant, "authorized"), service.ErrExcelConflict)
	grant.UserID = "user"
	results := make(chan error, 2)
	for range 2 {
		go func() { results <- store.Save(ctx, id, 0, grant, "authorized") }()
	}
	a, b := <-results, <-results
	if a != nil {
		a, b = b, a
	}
	require.NoError(t, a)
	require.ErrorIs(t, b, service.ErrExcelConflict)
	row, err = store.Load(ctx, id)
	require.NoError(t, err)
	require.Equal(t, int64(1), row.Version)
	require.Equal(t, grant.Ciphertext, row.Ciphertext)
	require.NotEmpty(t, row.Fence)
	require.NoError(t, store.PutPending(ctx, id, 12, "later", "ct3", until))
	require.NoError(t, store.Save(ctx, id, 1, service.ExcelGrantRow{State: "revoked", AccountID: "workspace", UserID: "user"}, "revoked"))
	_, err = store.TakePending(ctx, id, 12, "later")
	require.Error(t, err)
	row, err = store.Load(ctx, id)
	require.NoError(t, err)
	require.Empty(t, row.Ciphertext)
	require.Equal(t, int64(2), row.Version)
	events, err := store.History(ctx, id)
	require.NoError(t, err)
	require.Len(t, events, 5)
	require.Equal(t, "revoked", events[0].Event)
}

func TestExcelAuthorizationPinnedRefreshLock(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	id := excelTestAccount(t)
	db, err := sql.Open("postgres", integrationDSN)
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	db.SetMaxOpenConns(1)
	first, second := NewExcelAuthorizationRepository(db), NewExcelAuthorizationRepository(integrationDB)
	err = first.WithRefreshLock(ctx, id, func(locked context.Context) error {
		err := second.WithRefreshLock(ctx, id, func(context.Context) error { return fmt.Errorf("overlapping refresh") })
		require.ErrorIs(t, err, service.ErrExcelConflict)
		_, err = first.Load(locked, id)
		if err != nil {
			return err
		}
		return first.Save(locked, id, 0, excelTestGrant(), "authorized")
	})
	require.NoError(t, err)
	require.NoError(t, second.WithRefreshLock(ctx, id, func(context.Context) error { return nil }))
}
