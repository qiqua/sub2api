/**
 * [INPUT]: 依赖 internal/server/middleware 的用户角色上下文读取能力
 * [OUTPUT]: 对外提供 isAdminOnlyChannelMonitor 与 isChannelMonitorAdminRequest 可见性判定函数
 * [POS]: internal/handler 的渠道监控权限边界工具，被 channel_monitor_user_handler.go 调用以隔离私有探针
 * [PROTOCOL]: Update this header on change, then check GEMINI.md
 */
package handler

import (
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/gin-gonic/gin"
)

// isAdminOnlyChannelMonitor 判断监控项名称或分组名称是否带有管理员专属/私有标记。
func isAdminOnlyChannelMonitor(name, groupName string) bool {
	combined := strings.ToLower(strings.TrimSpace(name) + " " + strings.TrimSpace(groupName))
	if combined == "" {
		return false
	}
	adminOnlyMarkers := []string{
		"仅管理员",
		"[admin]",
		"admin_only",
		"admin-only",
		"[private]",
	}
	for _, marker := range adminOnlyMarkers {
		if strings.Contains(combined, marker) {
			return true
		}
	}
	return false
}

func isChannelMonitorAdminRequest(c *gin.Context) bool {
	if c == nil {
		return false
	}
	role, ok := middleware.GetUserRoleFromContext(c)
	return ok && strings.EqualFold(strings.TrimSpace(role), "admin")
}
