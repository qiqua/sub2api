/**
 * [INPUT]: 依赖 AccountHandler 的 adminService 接口及 infraerrors、response 响应封装包
 * [OUTPUT]: 对外提供 GetIQSummary（智商汇总统计）与 DeleteErrorAccounts（一键删除异常账号）HTTP 处理器
 * [POS]: internal/handler/admin 的账号巡检治理动作扩展处理器，与 account_handler.go 共享 AccountHandler
 * [PROTOCOL]: Update this header on change, then check GEMINI.md
 */
package admin

import (
	"strconv"
	"strings"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

// ============================================================================
// Account IQ Summary & Batch Error Cleanup Endpoints
// ============================================================================

// GetIQSummary 返回当前筛选条件下各智商状态（normal/degraded/error/unchecked）的实时计数。
// GET /api/v1/admin/accounts/iq-summary
func (h *AccountHandler) GetIQSummary(c *gin.Context) {
	platform := c.Query("platform")
	accountType := c.Query("type")
	status := c.Query("status")
	search := strings.TrimSpace(c.Query("search"))
	if len(search) > 100 {
		search = search[:100]
	}
	privacyMode := strings.TrimSpace(c.Query("privacy_mode"))
	usageWindow := strings.TrimSpace(c.Query("usage_window"))
	planType := strings.TrimSpace(c.Query("plan_type"))
	if len(planType) > 100 {
		planType = planType[:100]
	}

	var groupID int64
	if groupIDStr := c.Query("group"); groupIDStr != "" {
		if groupIDStr == accountListGroupUngroupedQueryValue {
			groupID = service.AccountListGroupUngrouped
		} else {
			parsedGroupID, parseErr := strconv.ParseInt(groupIDStr, 10, 64)
			if parseErr != nil || parsedGroupID < 0 {
				response.ErrorFrom(c, infraerrors.BadRequest("INVALID_GROUP_FILTER", "invalid group filter"))
				return
			}
			groupID = parsedGroupID
		}
	}

	provider, ok := h.adminService.(service.AccountIQSummaryProvider)
	if !ok {
		response.Success(c, &service.AccountIQSummary{})
		return
	}
	summary, err := provider.GetAccountIQSummary(c.Request.Context(), platform, accountType, status, search, groupID, privacyMode, usageWindow, planType)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, summary)
}

// DeleteErrorAccounts 批量删除当前处于 error 状态的全部账号（支持可选平台、类型、分组过滤范围）。
// POST /api/v1/admin/accounts/delete-error
func (h *AccountHandler) DeleteErrorAccounts(c *gin.Context) {
	if h == nil || h.adminService == nil {
		response.ErrorFrom(c, infraerrors.ServiceUnavailable("ADMIN_SERVICE_UNAVAILABLE", "admin service unavailable"))
		return
	}

	platform := strings.TrimSpace(c.Query("platform"))
	accountType := strings.TrimSpace(c.Query("type"))
	search := strings.TrimSpace(c.Query("search"))
	if len(search) > 100 {
		search = search[:100]
	}
	privacyMode := strings.TrimSpace(c.Query("privacy_mode"))
	usageWindow := strings.TrimSpace(c.Query("usage_window"))
	planType := strings.TrimSpace(c.Query("plan_type"))
	if len(planType) > 100 {
		planType = planType[:100]
	}
	iqStatus := strings.TrimSpace(c.Query("iq_status"))

	var groupID int64
	if groupIDStr := strings.TrimSpace(c.Query("group")); groupIDStr != "" {
		if groupIDStr == accountListGroupUngroupedQueryValue {
			groupID = service.AccountListGroupUngrouped
		} else {
			parsedGroupID, parseErr := strconv.ParseInt(groupIDStr, 10, 64)
			if parseErr != nil || parsedGroupID < 0 {
				response.ErrorFrom(c, infraerrors.BadRequest("INVALID_GROUP_FILTER", "invalid group filter"))
				return
			}
			groupID = parsedGroupID
		}
	}

	ctx := c.Request.Context()
	listCtx := service.WithAccountIQStatusFilter(ctx, iqStatus)
	listCtx = service.WithAccountUsageWindowFilter(listCtx, usageWindow)
	listCtx = service.WithAccountPlanTypeFilter(listCtx, planType)
	const batchFetchSize = 10000
	accounts, _, err := h.adminService.ListAccounts(listCtx, 1, batchFetchSize, platform, accountType, service.StatusError, search, groupID, privacyMode, "id", "asc")
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}

	successIDs := make([]int64, 0, len(accounts))
	failedIDs := make([]int64, 0)
	results := make([]gin.H, 0, len(accounts))

	for i := range accounts {
		if accounts[i].Status != service.StatusError {
			continue
		}
		accountID := accounts[i].ID
		if delErr := h.adminService.DeleteAccount(ctx, accountID); delErr != nil {
			failedIDs = append(failedIDs, accountID)
			results = append(results, gin.H{
				"account_id": accountID,
				"success":    false,
				"error":      delErr.Error(),
			})
			continue
		}
		successIDs = append(successIDs, accountID)
		results = append(results, gin.H{
			"account_id": accountID,
			"success":    true,
		})
	}

	response.Success(c, gin.H{
		"total":       len(successIDs) + len(failedIDs),
		"success":     len(successIDs),
		"failed":      len(failedIDs),
		"success_ids": successIDs,
		"failed_ids":  failedIDs,
		"results":     results,
	})
}
