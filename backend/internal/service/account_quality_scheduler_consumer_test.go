//go:build unit

package service

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
)

type qualitySchedulerRepo struct {
	AccountRepository
	held func(accountID, groupID int64, model string) (bool, error)
}

func (r qualitySchedulerRepo) AccountQualityHeld(_ context.Context, id, group int64, model string) (bool, error) {
	return r.held(id, group, model)
}

func newQualityOpenAIScheduler(repo AccountRepository, slots ConcurrencyCache, advanced bool) *OpenAIGatewayService {
	var limits *RateLimitService
	if advanced {
		limits = newOpenAIAdvancedSchedulerRateLimitService("true")
	}
	return NewOpenAIGatewayService(repo, nil, nil, nil, nil, nil, &schedulerTestGatewayCache{}, testConfig(), nil,
		NewConcurrencyService(slots), nil, limits, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil)
}

func TestQualitySchedulerFinalCompactRemap(t *testing.T) {
	group := int64(703)
	account := Account{ID: 11, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Status: StatusActive, Schedulable: true, Concurrency: 1, GroupIDs: []int64{group},
		Credentials: map[string]any{"model_mapping": map[string]any{"public": "ordinary"}, "compact_model_mapping": map[string]any{"ordinary": "compact-wire"}},
		Extra:       map[string]any{"openai_compact_supported": true}}
	for _, advanced := range []bool{false, true} {
		t.Run(map[bool]string{false: "legacy", true: "advanced"}[advanced], func(t *testing.T) {
			resetOpenAIAdvancedSchedulerSettingCacheForTest()
			t.Cleanup(resetOpenAIAdvancedSchedulerSettingCacheForTest)
			var checked []string
			repo := qualitySchedulerRepo{schedulerTestOpenAIAccountRepo{accounts: []Account{account}}, func(id, g int64, model string) (bool, error) {
				require.Equal(t, account.ID, id)
				require.Equal(t, group, g)
				checked = append(checked, model)
				return model == "compact-wire", nil
			}}
			svc := newQualityOpenAIScheduler(repo, schedulerTestConcurrencyCache{}, advanced)
			selected, _, err := svc.SelectAccountWithScheduler(context.Background(), &group, "", "", "public", nil, OpenAIUpstreamTransportAny, true)
			require.Error(t, err)
			require.Nil(t, selected)
			require.Contains(t, checked, "compact-wire")
			checked = nil
			selected, _, err = svc.SelectAccountWithScheduler(context.Background(), &group, "", "", "public", nil, OpenAIUpstreamTransportAny, false)
			require.NoError(t, err)
			require.Equal(t, account.ID, selected.Account.ID)
			require.Contains(t, checked, "ordinary")
			selected.ReleaseFunc()
		})
	}
}

func TestLegacyCompactSentinelRequiresOtherwiseEligibleAccount(t *testing.T) {
	group := int64(708)
	account := Account{ID: 32, GroupIDs: []int64{group}, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Status: StatusActive, Schedulable: true, Concurrency: 1,
		Extra: map[string]any{"openai_compact_supported": false}}
	held := false
	repo := qualitySchedulerRepo{schedulerTestOpenAIAccountRepo{accounts: []Account{account}}, func(id, gid int64, model string) (bool, error) {
		require.Equal(t, account.ID, id)
		require.Equal(t, group, gid)
		require.Equal(t, "gpt-5.4", model)
		return held, nil
	}}
	resetOpenAIAdvancedSchedulerSettingCacheForTest()
	t.Cleanup(resetOpenAIAdvancedSchedulerSettingCacheForTest)
	svc := newQualityOpenAIScheduler(repo, schedulerTestConcurrencyCache{}, false)
	svc.cfg.Gateway.Scheduling.LoadBatchEnabled = false
	pick := func() error {
		selection, _, err := svc.SelectAccountWithScheduler(context.Background(), &group, "", "", "gpt-5.4", nil, OpenAIUpstreamTransportAny, true)
		require.Nil(t, selection)
		return err
	}
	require.ErrorIs(t, pick(), ErrNoAvailableCompactAccounts)
	held = true
	err := pick()
	require.ErrorIs(t, err, ErrNoAvailableAccounts)
	require.NotErrorIs(t, err, ErrNoAvailableCompactAccounts)
}

func TestQualitySchedulerDeniesStaleIdentityAndReleasesSlot(t *testing.T) {
	group := int64(704)
	account := Account{ID: 12, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Status: StatusActive, Schedulable: true, Concurrency: 1, GroupIDs: []int64{group}}
	var acquired, released []int64
	repo := qualitySchedulerRepo{schedulerTestOpenAIAccountRepo{accounts: []Account{account}}, func(id, g int64, model string) (bool, error) {
		require.Equal(t, account.ID, id)
		require.Equal(t, group, g)
		require.Equal(t, "gpt-5.4", model)
		if len(acquired) != 0 {
			return false, errors.New("identity no longer current")
		}
		return false, nil
	}}
	resetOpenAIAdvancedSchedulerSettingCacheForTest()
	svc := newQualityOpenAIScheduler(repo, schedulerTestConcurrencyCache{acquiredIDs: &acquired, releasedIDs: &released}, false)
	selected, _, err := svc.SelectAccountWithScheduler(context.Background(), &group, "", "", "gpt-5.4", nil, OpenAIUpstreamTransportAny, false)
	require.Error(t, err)
	require.Nil(t, selected)
	require.Equal(t, []int64{account.ID}, acquired)
	require.Equal(t, acquired, released)
}

func TestQualitySchedulerCompositeGroupHoldSelectsHealthySibling(t *testing.T) {
	group := &Group{ID: 705, Platform: PlatformComposite, Status: StatusActive, Hydrated: true}
	accounts := []Account{
		{ID: 21, Platform: PlatformAnthropic, Type: AccountTypeAPIKey, Status: StatusActive, Schedulable: true, Priority: 1, AccountGroups: []AccountGroup{{GroupID: group.ID}}},
		{ID: 22, Platform: PlatformAnthropic, Type: AccountTypeAPIKey, Status: StatusActive, Schedulable: true, Priority: 2, AccountGroups: []AccountGroup{{GroupID: group.ID}}},
	}
	repo := qualitySchedulerRepo{&mockAccountRepoForPlatform{accounts: accounts, accountsByID: map[int64]*Account{21: &accounts[0], 22: &accounts[1]}}, func(id, g int64, model string) (bool, error) {
		require.Equal(t, group.ID, g)
		require.Equal(t, "claude-sonnet-4-5", model)
		return id == 21 && g == group.ID, nil
	}}
	svc := NewGatewayService(repo, &mockGroupRepoForGateway{groups: map[int64]*Group{group.ID: group}}, nil, nil, nil, nil, nil, nil, testConfig(), nil,
		nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil)
	ctx := WithCompositeRouteDecision(context.Background(), CompositeRouteDecision{Matched: true, Source: CompositeRouteSourceDetector, GroupID: group.ID, PublicModel: "public", TargetPlatform: PlatformAnthropic, UpstreamModel: "claude-sonnet-4-5"})
	selection, err := svc.SelectAccountWithLoadAwareness(ctx, &group.ID, "", "public", nil, "", 0)
	require.NoError(t, err)
	require.Equal(t, int64(22), selection.Account.ID)
	selection.ReleaseFunc()
}

func TestQualitySchedulerRejectsSubstitutedGroupAndUnknownModel(t *testing.T) {
	group := int64(706)
	account := Account{ID: 13, Platform: PlatformOpenAI, Type: AccountTypeOAuth, Status: StatusActive, Schedulable: true, Concurrency: 1}
	checked := false
	repo := qualitySchedulerRepo{schedulerTestOpenAIAccountRepo{accounts: []Account{account}}, func(id, g int64, model string) (bool, error) {
		checked = true
		require.Zero(t, g)
		require.Empty(t, model)
		return true, nil
	}}
	resetOpenAIAdvancedSchedulerSettingCacheForTest()
	svc := newQualityOpenAIScheduler(repo, schedulerTestConcurrencyCache{}, false)
	ctx := WithHeaderOverrideRequestScope(context.Background(), 1, 2, &group)
	selected, _, err := svc.SelectAccountWithScheduler(ctx, nil, "", "", "gpt-5.4", nil, OpenAIUpstreamTransportAny, false)
	require.Error(t, err)
	require.Nil(t, selected)
	require.False(t, checked)
	selected, _, err = svc.SelectAccountWithScheduler(context.Background(), nil, "", "", "", nil, OpenAIUpstreamTransportAny, false)
	require.Error(t, err)
	require.Nil(t, selected)
	require.True(t, checked)
}

func TestQualitySchedulerGeminiOAuthPreservesWireModel(t *testing.T) {
	group := &Group{ID: 707, Platform: PlatformGemini, Status: StatusActive, Hydrated: true}
	account := Account{ID: 31, Platform: PlatformGemini, Type: AccountTypeOAuth, Status: StatusActive, Schedulable: true,
		Credentials: map[string]any{"model_mapping": map[string]any{"gemini-public": "unused-target"}}}
	checked := false
	repo := qualitySchedulerRepo{&mockAccountRepoForPlatform{accounts: []Account{account}}, func(id, g int64, model string) (bool, error) {
		checked = true
		require.Equal(t, account.ID, id)
		require.Equal(t, group.ID, g)
		require.Equal(t, "gemini-public", model)
		return model == "gemini-public", nil
	}}
	svc := NewGeminiMessagesCompatService(repo, &mockGroupRepoForGateway{groups: map[int64]*Group{group.ID: group}}, nil, nil, nil, nil, nil, nil, testConfig())
	selected, err := svc.SelectAccountForModel(context.Background(), &group.ID, "", "gemini-public")
	require.Error(t, err)
	require.Nil(t, selected)
	require.True(t, checked)
}
