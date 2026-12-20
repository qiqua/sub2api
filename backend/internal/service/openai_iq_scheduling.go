/**
 * [INPUT]: 依赖 OpenAIGatewayService、Account 领域模型、ConcurrencyService 批量负载接口与调度快照查询接口
 * [OUTPUT]: 对外提供 OpenAI 账号五层智商优先排序（满血/未测/异常/降智/Free 兜底）、降智粘性会话让渡与跨组空池回退能力
 * [POS]: internal/service 的 OpenAI 调度增强核心层，与 openai_account_scheduler.go 和 openai_gateway_scheduling.go 协同工作
 * [PROTOCOL]: Update this header on change, then check GEMINI.md
 */
package service

import (
	"context"
	mathrand "math/rand"
	"slices"
	"sort"
	"strings"
)

// ============================================================================
// Constants & IQ Schedule Key Model
// ============================================================================

// AccountExtraHookAIIQCheckKey 是账号 Extra 中承载巡检智商判定快照的键名，
// 同时由 scheduler_cache.go 投影进 Redis 精简元数据。
const AccountExtraHookAIIQCheckKey = "hookai_iq_check"

const (
	openAIIQStatusNormal   = "normal"
	openAIIQStatusDegraded = "degraded"
	openAIIQStatusError    = "error"

	openAIFallbackGroupMaxHops = 4
)

// openAIIQScheduleKey 在不篡改数据库 Account.Priority 的前提下表达 OpenAI 账号分层调度序：
//   - poolTier 0: 非 Free 且巡检确认为满血正常（normal），组内按 Priority 升序
//   - poolTier 1: 非 Free 且尚未测智（unchecked），组内按 Priority 升序
//   - poolTier 2: 非 Free 且测智探测异常（error），组内按 Priority 升序
//   - poolTier 3: 非 Free 且确认疑似降智（degraded），组内按 Priority 升序
//   - poolTier 4: OpenAI OAuth Free 套餐账号（plan_type=free），始终置于池底兜底
type openAIIQScheduleKey struct {
	poolTier int
	priority int
	iqRank   int
}

// ============================================================================
// Account IQ & Plan Classification
// ============================================================================

func isOpenAIOAuthFreeAccount(account *Account) bool {
	if account == nil || account.Platform != PlatformOpenAI || account.Type != AccountTypeOAuth {
		return false
	}
	plan := ""
	if account.Credentials != nil {
		if v, ok := account.Credentials["plan_type"].(string); ok && strings.TrimSpace(v) != "" {
			plan = v
		} else if v, ok := account.Credentials["chatgpt_plan_type"].(string); ok && strings.TrimSpace(v) != "" {
			plan = v
		}
	}
	if strings.TrimSpace(plan) == "" && account.Extra != nil {
		if v, ok := account.Extra["plan_type"].(string); ok && strings.TrimSpace(v) != "" {
			plan = v
		} else if v, ok := account.Extra["chatgpt_plan_type"].(string); ok && strings.TrimSpace(v) != "" {
			plan = v
		}
	}
	return strings.EqualFold(strings.TrimSpace(plan), "free")
}

func openAIIQStatus(account *Account) string {
	if account == nil || account.Extra == nil {
		return ""
	}
	raw, ok := account.Extra[AccountExtraHookAIIQCheckKey]
	if !ok || raw == nil {
		return ""
	}
	obj, ok := raw.(map[string]any)
	if !ok || obj == nil {
		return ""
	}
	status, _ := obj["status"].(string)
	switch strings.ToLower(strings.TrimSpace(status)) {
	case openAIIQStatusNormal:
		return openAIIQStatusNormal
	case openAIIQStatusDegraded:
		return openAIIQStatusDegraded
	case openAIIQStatusError:
		return openAIIQStatusError
	default:
		return ""
	}
}

func openAIIQScheduleKeyForAccount(account *Account) openAIIQScheduleKey {
	if account == nil {
		return openAIIQScheduleKey{poolTier: 4, priority: 1 << 30, iqRank: 2}
	}
	status := openAIIQStatus(account)
	if isOpenAIOAuthFreeAccount(account) {
		iqRank := 0
		if status == openAIIQStatusDegraded {
			iqRank = 1
		}
		return openAIIQScheduleKey{
			poolTier: 4,
			priority: account.Priority,
			iqRank:   iqRank,
		}
	}
	poolTier := 1 // unchecked
	switch status {
	case openAIIQStatusNormal:
		poolTier = 0
	case openAIIQStatusError:
		poolTier = 2
	case openAIIQStatusDegraded:
		poolTier = 3
	}
	return openAIIQScheduleKey{
		poolTier: poolTier,
		priority: account.Priority,
		iqRank:   0,
	}
}

// ============================================================================
// Candidate Ordering & Effective Priority Projection
// ============================================================================

// compareOpenAIIQScheduleOrder 比较两个账号的分层调度先后：返回 -1 表示 a 优先，+1 表示 b 优先，0 表示同层同优先级。
func compareOpenAIIQScheduleOrder(a, b *Account) int {
	ka := openAIIQScheduleKeyForAccount(a)
	kb := openAIIQScheduleKeyForAccount(b)
	if ka.poolTier != kb.poolTier {
		if ka.poolTier < kb.poolTier {
			return -1
		}
		return 1
	}
	if ka.priority != kb.priority {
		if ka.priority < kb.priority {
			return -1
		}
		return 1
	}
	if ka.iqRank != kb.iqRank {
		if ka.iqRank < kb.iqRank {
			return -1
		}
		return 1
	}
	return 0
}

// openAIEffectiveSchedulingPriority 将分层键映射为单调标量，供高级加权调度器归一化 priorityFactor。
// 当候选池全部为未测智的非 Free 账号时，仿射变换 100000 + priority*10 精确保持原有归一化比例不变。
func openAIEffectiveSchedulingPriority(account *Account) int {
	if account == nil {
		return 0
	}
	key := openAIIQScheduleKeyForAccount(account)
	return key.poolTier*100000 + key.priority*10 + key.iqRank*3
}

func sameOpenAIAccountWithLoadGroup(a, b accountWithLoad) bool {
	if compareOpenAIIQScheduleOrder(a.account, b.account) != 0 {
		return false
	}
	if a.loadInfo.LoadRate != b.loadInfo.LoadRate {
		return false
	}
	return sameLastUsedAt(a.account.LastUsedAt, b.account.LastUsedAt)
}

// shuffleWithinOpenAISortGroups 仅在完全相同的 (poolTier, Priority, iqRank, LoadRate, LastUsedAt) 等价类内部随机打散。
func shuffleWithinOpenAISortGroups(accounts []accountWithLoad) {
	if len(accounts) <= 1 {
		return
	}
	i := 0
	for i < len(accounts) {
		j := i + 1
		for j < len(accounts) && sameOpenAIAccountWithLoadGroup(accounts[i], accounts[j]) {
			j++
		}
		if j-i > 1 {
			mathrand.Shuffle(j-i, func(a, b int) {
				accounts[i+a], accounts[i+b] = accounts[i+b], accounts[i+a]
			})
		}
		i = j
	}
}

// sortOpenAIAccountsByPriorityIQAndLastUsed 按智商分层优先级与 LRU 时间稳定排序并在同级内打散。
func sortOpenAIAccountsByPriorityIQAndLastUsed(accounts []*Account) {
	sort.SliceStable(accounts, func(i, j int) bool {
		a, b := accounts[i], accounts[j]
		if cmp := compareOpenAIIQScheduleOrder(a, b); cmp != 0 {
			return cmp < 0
		}
		switch {
		case a.LastUsedAt == nil && b.LastUsedAt != nil:
			return true
		case a.LastUsedAt != nil && b.LastUsedAt == nil:
			return false
		case a.LastUsedAt == nil && b.LastUsedAt == nil:
			return false
		default:
			return a.LastUsedAt.Before(*b.LastUsedAt)
		}
	})
	if len(accounts) <= 1 {
		return
	}
	i := 0
	for i < len(accounts) {
		j := i + 1
		for j < len(accounts) &&
			compareOpenAIIQScheduleOrder(accounts[i], accounts[j]) == 0 &&
			sameLastUsedAt(accounts[i].LastUsedAt, accounts[j].LastUsedAt) {
			j++
		}
		if j-i > 1 {
			mathrand.Shuffle(j-i, func(a, b int) {
				accounts[i+a], accounts[i+b] = accounts[i+b], accounts[i+a]
			})
		}
		i = j
	}
}

// ============================================================================
// Sticky Session IQ Yield & Cross-Group Empty-Pool Fallback
// ============================================================================

func openAIIQStickyYieldTargetMaxTier(sticky *Account) (int, bool) {
	if sticky == nil || !sticky.IsOpenAIOAuth() {
		return -1, false
	}
	key := openAIIQScheduleKeyForAccount(sticky)
	switch {
	case key.poolTier >= 3:
		return 1, true
	case key.poolTier == 2:
		return 0, true
	default:
		return -1, false
	}
}

func (s *OpenAIGatewayService) openAIIQShouldYieldSticky(
	ctx context.Context,
	sticky *Account,
	groupID *int64,
	platform string,
	requestedModel string,
	requireCompact bool,
	excludedIDs map[int64]struct{},
	requiredCapability OpenAIEndpointCapability,
) bool {
	if s == nil {
		return false
	}
	maxTier, shouldCheck := openAIIQStickyYieldTargetMaxTier(sticky)
	if !shouldCheck {
		return false
	}
	platform = NormalizeOpenAICompatiblePlatform(platform)
	if platform != PlatformOpenAI {
		return false
	}
	accounts, err := s.listSchedulableAccounts(ctx, groupID, platform)
	if err != nil || len(accounts) == 0 {
		return false
	}

	needsUpstreamCheck := groupID != nil && s.needsUpstreamChannelRestrictionCheck(ctx, groupID)
	parentLookup := s.parentAccountLookup(ctx)

	var eligible []*Account
	for i := range accounts {
		acc := &accounts[i]
		if acc.ID == sticky.ID {
			continue
		}
		if excludedIDs != nil {
			if _, excluded := excludedIDs[acc.ID]; excluded {
				continue
			}
		}
		if openAIIQScheduleKeyForAccount(acc).poolTier > maxTier {
			continue
		}
		if !isOpenAICompatibleAccountEligibleForRequest(ctx, acc, platform, requestedModel, requireCompact, requiredCapability) {
			continue
		}
		if !parentHealthyForShadow(acc, parentLookup) {
			continue
		}
		if s.isOpenAIAccountRequestRuntimeBlocked(acc, requestedModel) {
			continue
		}
		if needsUpstreamCheck && s.isUpstreamModelRestrictedByChannel(ctx, *groupID, acc, requestedModel, requireCompact) {
			continue
		}
		if vetoed, _ := openAIProfitControlVetoReason(ctx, acc); vetoed {
			continue
		}
		eligible = append(eligible, acc)
	}
	if len(eligible) == 0 {
		return false
	}

	var loadMap map[int64]*AccountLoadInfo
	if s.concurrencyService != nil {
		accountLoads := make([]AccountWithConcurrency, 0, len(eligible))
		for _, acc := range eligible {
			accountLoads = append(accountLoads, AccountWithConcurrency{
				ID:             acc.ID,
				MaxConcurrency: acc.EffectiveLoadFactor(),
			})
		}
		if lm, loadErr := s.concurrencyService.GetAccountsLoadBatch(ctx, accountLoads); loadErr == nil {
			loadMap = lm
		}
	}

	sortOpenAIAccountsByPriorityIQAndLastUsed(eligible)

	for _, acc := range eligible {
		if loadMap != nil {
			if li := loadMap[acc.ID]; li != nil && li.LoadRate >= 100 {
				continue
			}
		}
		fresh := s.recheckSelectedOpenAIAccountFromDB(ctx, acc, groupID, platform, requestedModel, requireCompact, requiredCapability)
		if fresh == nil {
			continue
		}
		if !s.openAIAccountMatchesSchedulingGroup(fresh, groupID) {
			continue
		}
		if openAIIQScheduleKeyForAccount(fresh).poolTier > maxTier {
			continue
		}
		return true
	}
	return false
}

// nextOpenAIFallbackGroupID 在主分组无可用 OpenAI 账号时沿 Group.FallbackGroupID 解析下一跳活跃同平台兜底分组（最多 4 跳防环）。
func (s *OpenAIGatewayService) nextOpenAIFallbackGroupID(ctx context.Context, currentGroupID int64, visited map[int64]struct{}) (int64, bool) {
	if s == nil || s.schedulerSnapshot == nil || currentGroupID <= 0 {
		return 0, false
	}
	current, err := s.schedulerSnapshot.GetGroupByIDLite(ctx, currentGroupID)
	if err != nil || current == nil || current.FallbackGroupID == nil || *current.FallbackGroupID <= 0 {
		return 0, false
	}
	nextID := *current.FallbackGroupID
	if nextID == currentGroupID {
		return 0, false
	}
	if visited != nil {
		if _, seen := visited[nextID]; seen {
			return 0, false
		}
	}
	target, err := s.schedulerSnapshot.GetGroupByIDLite(ctx, nextID)
	if err != nil || target == nil || target.Status != StatusActive || target.Platform != PlatformOpenAI {
		return 0, false
	}
	return nextID, true
}

// openAIAccountMatchesGroupOrFallback 判断账号是否直接归属当前分组或其可达的活跃 FallbackGroupID 链路。
func (s *OpenAIGatewayService) openAIAccountMatchesGroupOrFallback(ctx context.Context, account *Account, groupID int64) bool {
	if account == nil || groupID <= 0 {
		return false
	}
	if slices.Contains(account.GroupIDs, groupID) {
		return true
	}
	if s == nil {
		return false
	}
	visited := map[int64]struct{}{groupID: {}}
	currentID := groupID
	for hop := 0; hop < openAIFallbackGroupMaxHops; hop++ {
		nextID, ok := s.nextOpenAIFallbackGroupID(ctx, currentID, visited)
		if !ok {
			break
		}
		if slices.Contains(account.GroupIDs, nextID) {
			return true
		}
		visited[nextID] = struct{}{}
		currentID = nextID
	}
	return false
}
