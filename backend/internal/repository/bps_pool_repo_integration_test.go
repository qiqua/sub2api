//go:build integration

package repository

import (
	"context"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestBPSPoolRepositoryCRUD(t *testing.T) {
	ctx := context.Background()
	repo := NewBPSPoolRepository(integrationDB)
	client := testEntClient(t)
	account := func() int64 {
		a := mustCreateAccount(t, client, &service.Account{Name: t.Name(), Platform: service.PlatformOpenAI, Extra: map[string]any{"openai_excel_bps": true}})
		t.Cleanup(func() {
			_, err := integrationDB.Exec(`DELETE FROM accounts WHERE id=$1`, a.ID)
			require.NoError(t, err)
		})
		return a.ID
	}
	proxy := func() int64 {
		p := mustCreateProxy(t, client, &service.Proxy{Name: t.Name()})
		t.Cleanup(func() { _, err := integrationDB.Exec(`DELETE FROM proxies WHERE id=$1`, p.ID); require.NoError(t, err) })
		return p.ID
	}
	p1, p2 := proxy(), proxy()
	a, b := account(), account()
	read := func(id int64, want *service.BPSPoolConfig) {
		t.Helper()
		got, err := repo.Get(ctx, id)
		require.NoError(t, err)
		require.Equal(t, want, got)
	}
	read(a, nil)
	fixed := service.BPSPoolConfig{Mode: "fixed", ProxyIDs: []int64{p1}}
	lease := service.BPSPoolConfig{Mode: "lease", ProxyIDs: []int64{p2, p1}, LeaseSeconds: 900}
	require.NoError(t, repo.Put(ctx, a, fixed))
	require.NoError(t, repo.Put(ctx, b, fixed))
	read(a, &fixed)
	require.NoError(t, repo.Put(ctx, a, lease))
	read(a, &lease)
	read(b, &fixed)

	page, err := repo.ListAccountIDs(ctx, a-1, 1)
	require.NoError(t, err)
	require.Equal(t, []int64{a}, page)
	page, err = repo.ListAccountIDs(ctx, a, 1)
	require.NoError(t, err)
	require.Equal(t, []int64{b}, page)

	restricted := adminaccess.WithPrincipal(ctx, &adminaccess.Principal{KeyID: "limited"})
	require.Error(t, repo.Put(restricted, a, fixed))
	require.Error(t, repo.Delete(restricted, a))
	read(a, &lease)

	_, err = integrationDB.Exec(`UPDATE proxies SET deleted_at=now() WHERE id=$1`, p2)
	require.NoError(t, err)
	// A removed member stays selected so the view can report it as missing.
	read(a, &lease)
	require.Error(t, repo.Put(ctx, b, lease))
	read(b, &fixed)
	_, err = integrationDB.Exec(`DELETE FROM proxies WHERE id=$1`, p2)
	require.NoError(t, err)
	read(a, &lease)

	// Recovery keeps its saved selection only while the disabled grant still
	// matches the original account, settings and group configuration.
	_, err = integrationDB.Exec(`UPDATE accounts SET extra='{"openai_excel_bps":false,"openai_excel_bps_recovery_probe":true,"openai_excel_bps_auto_disable_403":true}',
		credentials='{"chatgpt_account_id":"fixture-workspace","chatgpt_user_id":"fixture-user"}' WHERE id=$1`, a)
	require.NoError(t, err)
	_, err = integrationDB.Exec(`INSERT INTO excel_bps_grants(account_id,workspace_id,user_id,state,ciphertext,expires_at)
		VALUES($1,'fixture-workspace','fixture-user','forbidden','offline-fixture',now()+interval '1 day')`, a)
	require.NoError(t, err)
	_, err = integrationDB.Exec(`UPDATE excel_bps_grants g SET disable_fence=v.fence FROM excel_bps_grant_context v
		WHERE g.account_id=v.account_id AND g.account_id=$1`, a)
	require.NoError(t, err)
	read(a, &lease)
	page, err = repo.ListAccountIDs(ctx, a-1, 1)
	require.NoError(t, err)
	require.Equal(t, []int64{a}, page)
	require.Error(t, repo.Put(ctx, a, fixed))
	_, err = integrationDB.Exec(`UPDATE accounts SET extra=extra||'{"openai_excel_bps_all_models":true}' WHERE id=$1`, a)
	require.NoError(t, err)
	_, err = repo.Get(ctx, a)
	require.Error(t, err)

	_, err = integrationDB.Exec(`UPDATE accounts SET extra='{}' WHERE id=$1`, a)
	require.NoError(t, err)
	got, err := repo.Get(ctx, a)
	require.Error(t, err)
	require.Nil(t, got)
	require.Error(t, repo.Put(ctx, a, fixed))
	page, err = repo.ListAccountIDs(ctx, a-1, 1)
	require.NoError(t, err)
	require.Equal(t, []int64{b}, page)
	require.NoError(t, repo.Delete(ctx, a))
	require.NoError(t, repo.Delete(ctx, a))
	read(a, nil)
	read(b, &fixed)
	_, err = integrationDB.Exec(`DELETE FROM accounts WHERE id=$1`, b)
	require.NoError(t, err)
	read(b, nil)
	require.Error(t, repo.Put(ctx, b, fixed))
}
