/**
 * [INPUT]: 依赖 internal/handler.Handlers、internal/server/middleware.PanelRateLimiter 与 internal/service 路径常量
 * [OUTPUT]: 对外提供 RegisterPublicTransitRoutes 匿名公开路由注册函数
 * [POS]: server/routes 层公开资料出口路由注册表，统一施加 Cache-Control: no-store 与公共 IP 速率限制
 * [PROTOCOL]: Update this header on change, then check GEMINI.md
 */

package routes

import (
	"github.com/Wei-Shaw/sub2api/internal/handler"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

func RegisterPublicTransitRoutes(r *gin.Engine, v1 *gin.RouterGroup, h *handler.Handlers, limiter *middleware.PanelRateLimiter) {
	if h == nil || h.PublicTransit == nil {
		return
	}
	guard := func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		c.Next()
	}
	public := r.Group("", guard, limiter.PublicIP())
	compat := v1.Group("/public/transit", guard, limiter.PublicIP())
	public.GET(service.PublicTransitWellKnownPath, h.PublicTransit.Discovery)
	public.GET(service.PublicTransitSnapshotPath, h.PublicTransit.SnapshotAuto)
	public.GET(service.PublicTransitV1SnapshotPath, h.PublicTransit.Snapshot)
	public.GET(service.PublicTransitPassiveSnapshotPath, h.PublicTransit.SnapshotV2)
	compat.GET("/snapshot", h.PublicTransit.Snapshot)
	compat.GET("/v2/snapshot", h.PublicTransit.SnapshotV2)
}
