package routes

import (
	"net/http"

	"github.com/Wei-Shaw/sub2api/internal/handler"
	adminhandler "github.com/Wei-Shaw/sub2api/internal/handler/admin"
	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

func registerAccountOperationsRoutes(admin *gin.RouterGroup, h *handler.AdminHandlers) {
	ops := admin.Group("")
	ops.Use(func(c *gin.Context) {
		role, ok := middleware.GetUserRoleFromContext(c)
		if !ok || role != service.RoleAdmin || adminaccess.RestrictedFromContext(c.Request.Context()) != nil {
			response.Error(c, http.StatusForbidden, "Full administrator access required")
			c.Abort()
			return
		}
		c.Next()
	})
	adminhandler.RegisterOAuthImportConfigRoutes(ops, h.Account)
	h.ExcelAuthorization.Register(ops)
	reviews := ops.Group("/oauth-429")
	reviews.GET("/config", h.OAuth429.GetConfig)
	reviews.PUT("/config", h.OAuth429.SaveConfig)
	reviews.GET("/history", h.OAuth429.History)
	pool := ops.Group("/accounts/:id/bps-pool")
	pool.GET("", h.BPSPool.Get)
	pool.PUT("", h.BPSPool.Put)
	pool.DELETE("", h.BPSPool.Delete)
	pool.GET("/options", h.BPSPool.Options)
	pool.POST("/probe/:proxy_id", h.BPSPool.Probe)
}
