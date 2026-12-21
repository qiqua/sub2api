/**
 * [INPUT]: 依赖 context 与 strings 标准库及 adminServiceImpl 的 accountRepo 依赖
 * [OUTPUT]: 对外提供 AccountIQSummary、上下文过滤键注入/提取器及 AccountIQSummaryProvider 扩展接口
 * [POS]: internal/service 的账号多维过滤上下文契约层，在不改动 AccountRepository 主接口的前提下贯通 IQ、套餐与窗口筛选
 * [PROTOCOL]: Update this header on change, then check GEMINI.md
 */
package service

import (
	"context"
	"strings"
)

// ============================================================================
// Context Filter Keys & Summary Contract
// ============================================================================

type accountIQStatusCtxKey struct{}
type accountUsageWindowFilterContextKey struct{}
type accountPlanTypeFilterContextKey struct{}

// AccountIQSummary 汇总当前筛选条件下的账号智商巡检状态分布。
type AccountIQSummary struct {
	Total     int64 `json:"total"`
	Normal    int64 `json:"normal"`
	Degraded  int64 `json:"degraded"`
	Error     int64 `json:"error"`
	Unchecked int64 `json:"unchecked"`
}

// NormalizeAccountIQStatusFilter 标准化可选的 ?iq_status= 查询参数。
func NormalizeAccountIQStatusFilter(raw string) string {
	normalized := strings.ToLower(strings.TrimSpace(raw))
	switch normalized {
	case "normal", "degraded", "error", "unchecked":
		return normalized
	default:
		return ""
	}
}

// WithAccountIQStatusFilter 将智商状态筛选条件挂载到上下文，供仓储层无侵入读取。
func WithAccountIQStatusFilter(ctx context.Context, iqStatus string) context.Context {
	normalized := NormalizeAccountIQStatusFilter(iqStatus)
	if ctx == nil || normalized == "" {
		return ctx
	}
	return context.WithValue(ctx, accountIQStatusCtxKey{}, normalized)
}

// AccountIQStatusFilterFromContext 从上下文读取标准化后的智商状态筛选值。
func AccountIQStatusFilterFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	if v, ok := ctx.Value(accountIQStatusCtxKey{}).(string); ok {
		return NormalizeAccountIQStatusFilter(v)
	}
	return ""
}

// WithAccountUsageWindowFilter 将 Codex 用量窗口筛选条件（如 5h_full、7d_available）挂载到上下文。
func WithAccountUsageWindowFilter(ctx context.Context, usageWindow string) context.Context {
	trimmed := strings.TrimSpace(usageWindow)
	if ctx == nil || trimmed == "" {
		return ctx
	}
	return context.WithValue(ctx, accountUsageWindowFilterContextKey{}, trimmed)
}

// AccountUsageWindowFilterFromContext 从上下文读取 Codex 用量窗口筛选值。
func AccountUsageWindowFilterFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	v, _ := ctx.Value(accountUsageWindowFilterContextKey{}).(string)
	return strings.TrimSpace(v)
}

// WithAccountPlanTypeFilter 将账号凭据套餐类型（plan_type）筛选条件挂载到上下文。
func WithAccountPlanTypeFilter(ctx context.Context, planType string) context.Context {
	trimmed := strings.TrimSpace(planType)
	if ctx == nil || trimmed == "" {
		return ctx
	}
	if len(trimmed) > 100 {
		trimmed = trimmed[:100]
	}
	return context.WithValue(ctx, accountPlanTypeFilterContextKey{}, trimmed)
}

// AccountPlanTypeFilterFromContext 从上下文读取套餐类型筛选值。
func AccountPlanTypeFilterFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	v, _ := ctx.Value(accountPlanTypeFilterContextKey{}).(string)
	return strings.TrimSpace(v)
}

// AccountIQSummaryProvider 由支持智商汇总聚合的仓储与管理服务按需实现（遵循 ISP 接口隔离）。
type AccountIQSummaryProvider interface {
	GetAccountIQSummary(ctx context.Context, platform, accountType, status, search string, groupID int64, privacyMode, usageWindow, planType string) (*AccountIQSummary, error)
}

// GetAccountIQSummary 委托底层账号仓储统计当前过滤条件下的智商分布。
func (s *adminServiceImpl) GetAccountIQSummary(ctx context.Context, platform, accountType, status, search string, groupID int64, privacyMode, usageWindow, planType string) (*AccountIQSummary, error) {
	if s == nil || s.accountRepo == nil {
		return &AccountIQSummary{}, nil
	}
	if provider, ok := s.accountRepo.(AccountIQSummaryProvider); ok {
		return provider.GetAccountIQSummary(ctx, platform, accountType, status, search, groupID, privacyMode, usageWindow, planType)
	}
	return &AccountIQSummary{}, nil
}
