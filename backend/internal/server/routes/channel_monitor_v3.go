package routes

import (
	"github.com/Wei-Shaw/sub2api/internal/handler"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

func registerChannelMonitorV3UserRoutes(authenticated *gin.RouterGroup, h *handler.Handlers, settings *service.SettingService, heavy gin.HandlerFunc) {
	monitor := authenticated.Group("/channel-monitor-v3", heavy, channelMonitorModeV3Guard(settings))
	monitor.GET("/status", h.ChannelMonitorV3.Status)
	monitor.GET("/incidents", h.ChannelMonitorV3.Incidents)
}

func channelMonitorModeV3Guard(settings *service.SettingService) gin.HandlerFunc {
	return func(c *gin.Context) {
		if settings == nil {
			response.ErrorFrom(c, service.ErrChannelMonitorDisabled)
			c.Abort()
			return
		}
		runtime := settings.GetChannelMonitorRuntime(c.Request.Context())
		if !runtime.Enabled {
			response.ErrorFrom(c, service.ErrChannelMonitorDisabled)
			c.Abort()
			return
		}
		if !runtime.V3Active() {
			response.ErrorFrom(c, service.ErrChannelMonitorModeMismatch)
			c.Abort()
			return
		}
		c.Next()
	}
}

// Admins can prepare and preview components before selecting V3.
func registerChannelMonitorV3Routes(admin *gin.RouterGroup, h *handler.Handlers, settings *service.SettingService) {
	admin.PUT("/channel-monitor-mode", h.ChannelMonitorV3.SetMode)
	monitor := admin.Group("/channel-monitor-v3", channelMonitorAdminFeatureGuard(settings))
	monitor.GET("/settings", h.ChannelMonitorV3.GetSettings)
	monitor.PUT("/config", h.ChannelMonitorV3.UpdateConfig)
	monitor.PUT("/idle-probe", h.ChannelMonitorV3.UpdateIdleProbe)
	monitor.POST("/categories", h.ChannelMonitorV3.CreateCategory)
	monitor.PUT("/categories/:id", h.ChannelMonitorV3.UpdateCategory)
	monitor.DELETE("/categories/:id", h.ChannelMonitorV3.DeleteCategory)
	monitor.POST("/components", h.ChannelMonitorV3.CreateComponent)
	monitor.PUT("/components/:id", h.ChannelMonitorV3.UpdateComponent)
	monitor.DELETE("/components/:id", h.ChannelMonitorV3.DeleteComponent)
	monitor.POST("/reorder", h.ChannelMonitorV3.Reorder)
	monitor.GET("/status", h.ChannelMonitorV3.Status)
	monitor.GET("/incidents", h.ChannelMonitorV3.Incidents)
}
