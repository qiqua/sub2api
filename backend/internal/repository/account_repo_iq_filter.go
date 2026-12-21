/**
 * [INPUT]: 依赖 Ent 生成的 Account 查询构造器、sqljson 方言工具与 service 层的上下文筛选契约
 * [OUTPUT]: 对外提供 GetAccountIQSummary 汇总实现及 applyAccountContextFilters、accountCodexUsageOrder 查询谓词
 * [POS]: internal/repository 的账号多维查询扩展层，与 account_repo.go 共享 accountRepository 实例
 * [PROTOCOL]: Update this header on change, then check GEMINI.md
 */
package repository

import (
	"context"
	"strings"

	entsql "entgo.io/ent/dialect/sql"
	"entgo.io/ent/dialect/sql/sqljson"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	dbaccount "github.com/Wei-Shaw/sub2api/ent/account"
	dbpredicate "github.com/Wei-Shaw/sub2api/ent/predicate"
	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	"github.com/Wei-Shaw/sub2api/internal/service"
)

// ============================================================================
// IQ Status Predicates & Live Summary Aggregation
// ============================================================================

func accountIQStatusPredicate(iqStatus string) dbpredicate.Account {
	normalized := service.NormalizeAccountIQStatusFilter(iqStatus)
	if normalized == "" {
		return nil
	}
	return dbpredicate.Account(func(s *entsql.Selector) {
		path := sqljson.Path(service.AccountExtraHookAIIQCheckKey, "status")
		switch normalized {
		case "unchecked":
			s.Where(entsql.Or(
				entsql.Not(sqljson.HasKey(dbaccount.FieldExtra, path)),
				sqljson.ValueEQ(dbaccount.FieldExtra, "", path),
			))
		default:
			s.Where(sqljson.ValueEQ(dbaccount.FieldExtra, normalized, path))
		}
	})
}

func applyAccountIQStatusFilter(ctx context.Context, q *dbent.AccountQuery) *dbent.AccountQuery {
	if pred := accountIQStatusPredicate(service.AccountIQStatusFilterFromContext(ctx)); pred != nil {
		return q.Where(pred)
	}
	return q
}

// GetAccountIQSummary 在当前筛选范围（不含 iq_status 自身）下实时统计各智商状态账号数。
func (r *accountRepository) GetAccountIQSummary(
	ctx context.Context,
	platform, accountType, status, search string,
	groupID int64,
	privacyMode, usageWindow, planType string,
) (*service.AccountIQSummary, error) {
	scopedCtx := service.WithAccountPlanTypeFilter(service.WithAccountUsageWindowFilter(ctx, usageWindow), planType)
	base := applyAccountContextFilters(scopedCtx, r.accountListFilteredQuery(platform, accountType, status, search, groupID, privacyMode))

	total, err := base.Clone().Count(ctx)
	if err != nil {
		return nil, err
	}
	normal, err := base.Clone().Where(accountIQStatusPredicate("normal")).Count(ctx)
	if err != nil {
		return nil, err
	}
	degraded, err := base.Clone().Where(accountIQStatusPredicate("degraded")).Count(ctx)
	if err != nil {
		return nil, err
	}
	errCnt, err := base.Clone().Where(accountIQStatusPredicate("error")).Count(ctx)
	if err != nil {
		return nil, err
	}
	unchecked := total - normal - degraded - errCnt
	if unchecked < 0 {
		unchecked = 0
	}
	return &service.AccountIQSummary{
		Total:     int64(total),
		Normal:    int64(normal),
		Degraded:  int64(degraded),
		Error:     int64(errCnt),
		Unchecked: int64(unchecked),
	}, nil
}

// ============================================================================
// Plan Type & Codex Usage Window Predicates & Ordering
// ============================================================================

func applyAccountContextFilters(ctx context.Context, q *dbent.AccountQuery) *dbent.AccountQuery {
	if q == nil || ctx == nil {
		return q
	}
	q = applyAccountIQStatusFilter(ctx, q)
	if planType := service.AccountPlanTypeFilterFromContext(ctx); planType != "" {
		q = q.Where(accountPlanTypeFilter(planType))
	}
	if usageWindow := service.AccountUsageWindowFilterFromContext(ctx); usageWindow != "" {
		if predicate := accountUsageWindowPredicate(usageWindow); predicate != nil {
			q = q.Where(predicate)
		}
	}
	return q
}

func accountPlanTypeFilter(planType string) dbpredicate.Account {
	candidates := normalizedAccountPlanTypeCandidates(planType)
	return dbpredicate.Account(func(s *entsql.Selector) {
		s.Where(entsql.P(func(b *entsql.Builder) {
			normalizedAccountPlanTypeExpr(b, s).WriteString(" IN (")
			for index, candidate := range candidates {
				if index > 0 {
					b.WriteString(", ")
				}
				b.Arg(candidate)
			}
			b.WriteString(")")
		}))
	})
}

func normalizedAccountPlanTypeExpr(b *entsql.Builder, s *entsql.Selector) *entsql.Builder {
	return b.WriteString("LOWER(REGEXP_REPLACE(BTRIM(COALESCE(NULLIF(").
		Ident(s.C(dbaccount.FieldCredentials)).
		WriteString("->>'plan_type', ''), NULLIF(").
		Ident(s.C(dbaccount.FieldCredentials)).
		WriteString("->>'chatgpt_plan_type', ''))), '[[:space:]_-]+', '', 'g'))")
}

func normalizedAccountPlanTypeCandidates(planType string) []string {
	normalized := strings.ToLower(strings.NewReplacer(" ", "", "_", "", "-", "").Replace(strings.TrimSpace(planType)))
	switch normalized {
	case "promax", "pro500":
		return []string{"promax"}
	case "pro", "pro200", "pro20x", "chatgptpro":
		return []string{"pro", "chatgptpro"}
	case "prolite", "pro100", "pro5x":
		return []string{"prolite"}
	case "business", "businesspremium", "selfservebusinessprolite", "selfservebusinessusagebased":
		return []string{"business", "selfservebusinessprolite", "selfservebusinessusagebased"}
	case "team", "businessstandard":
		return []string{"team"}
	case "k12", "edu", "education", "chatgptedu", "chatgpteducation", "eduplus", "edupro":
		return []string{"k12", "edu", "education", "chatgptedu", "chatgpteducation", "eduplus", "edupro"}
	case "enterprise", "ent26", "enterprisecbpautomation", "enterprisecbpusagebased":
		return []string{"enterprise", "ent26", "enterprisecbpautomation", "enterprisecbpusagebased"}
	default:
		return []string{normalized}
	}
}

func accountCodexUsagePercentExpr(s *entsql.Selector, key string) string {
	raw := s.C(dbaccount.FieldExtra) + "->>'" + key + "'"
	return "CASE WHEN (" + raw + ") ~ '^\\s*-?[0-9]+(\\.[0-9]+)?\\s*$' THEN (" + raw + ")::numeric ELSE 0 END"
}

func accountUsageWindowPredicate(usageWindow string) func(*entsql.Selector) {
	const fullThreshold = 100
	switch usageWindow {
	case "5h_full", "7d_full", "any_full", "5h_available", "7d_available", "any_available":
	default:
		return nil
	}

	return func(s *entsql.Selector) {
		usage5h := accountCodexUsagePercentExpr(s, "codex_5h_used_percent")
		usage7d := accountCodexUsagePercentExpr(s, "codex_7d_used_percent")
		switch usageWindow {
		case "5h_full":
			s.Where(entsql.ExprP(usage5h+" >= ?", fullThreshold))
		case "7d_full":
			s.Where(entsql.ExprP(usage7d+" >= ?", fullThreshold))
		case "any_full":
			s.Where(entsql.Or(
				entsql.ExprP(usage5h+" >= ?", fullThreshold),
				entsql.ExprP(usage7d+" >= ?", fullThreshold),
			))
		case "5h_available":
			s.Where(entsql.ExprP(usage5h+" < ?", fullThreshold))
		case "7d_available":
			s.Where(entsql.ExprP(usage7d+" < ?", fullThreshold))
		case "any_available":
			s.Where(entsql.Or(
				entsql.ExprP(usage5h+" < ?", fullThreshold),
				entsql.ExprP(usage7d+" < ?", fullThreshold),
			))
		}
	}
}

func accountCodexUsageOrder(sortBy string, sortOrder string) []func(*entsql.Selector) {
	return []func(*entsql.Selector){
		func(s *entsql.Selector) {
			expr := accountCodexUsagePercentExpr(s, sortBy)
			if sortOrder == pagination.SortOrderDesc {
				s.OrderExpr(entsql.Expr(expr + " DESC"))
				s.OrderBy(entsql.Desc(s.C(dbaccount.FieldID)))
				return
			}
			s.OrderExpr(entsql.Expr(expr + " ASC"))
			s.OrderBy(entsql.Asc(s.C(dbaccount.FieldID)))
		},
	}
}
