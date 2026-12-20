/**
 * [INPUT]: 依赖 internal/service 的 PricingService、BillingService、CatalogEdit，以及 internal/server/middleware 的管理员身份上下文
 * [OUTPUT]: 对外提供 ChannelHandler 的 PriceCatalog、ConfigurePriceCatalog、EditPriceCatalog、CheckPriceCatalog、ApplyPriceCatalog HTTP 处理方法
 * [POS]: handler/admin 层全局模型价卡管理端点，挂载于 /api/v1/admin/price-catalog 路由组
 * [PROTOCOL]: Update this header on change, then check GEMINI.md
 */

package admin

import (
	"net/http"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

// ============================================================================
// 管理端全局模型价卡 HTTP 接口
// ============================================================================

func (h *ChannelHandler) PriceCatalog(c *gin.Context) {
	result, err := h.pricingService.PriceCatalog(c.Request.Context(), h.billingService)
	if !response.ErrorFrom(c, err) {
		response.Success(c, result)
	}
}

func catalogInput(c *gin.Context, input any) (int64, bool) {
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "Administrator identity required")
		return 0, false
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 1<<20)
	if err := c.ShouldBindJSON(input); err != nil {
		response.BadRequest(c, "Invalid price catalog request")
		return 0, false
	}
	return subject.UserID, true
}

func catalogSaved(c *gin.Context, err error) {
	if !response.ErrorFrom(c, err) {
		response.Success(c, gin.H{"saved": true})
	}
}

func (h *ChannelHandler) ConfigurePriceCatalog(c *gin.Context) {
	var req struct {
		Revision *int64 `json:"revision" binding:"required"`
		URL      string `json:"url"`
		Minutes  int    `json:"minutes"`
	}
	if actor, ok := catalogInput(c, &req); ok {
		catalogSaved(c, h.pricingService.ConfigurePriceCatalog(c.Request.Context(), *req.Revision, actor, req.URL, req.Minutes))
	}
}

func (h *ChannelHandler) EditPriceCatalog(c *gin.Context) {
	var req service.CatalogEdit
	if actor, ok := catalogInput(c, &req); ok {
		catalogSaved(c, h.pricingService.EditPriceCatalog(c.Request.Context(), actor, req, h.billingService))
	}
}

func (h *ChannelHandler) CheckPriceCatalog(c *gin.Context) {
	var req struct {
		Revision *int64 `json:"revision" binding:"required"`
	}
	if actor, ok := catalogInput(c, &req); ok {
		catalogSaved(c, h.pricingService.CheckPriceCatalog(c.Request.Context(), *req.Revision, actor))
	}
}

func (h *ChannelHandler) ApplyPriceCatalog(c *gin.Context) {
	var req struct {
		Revision   *int64            `json:"revision" binding:"required"`
		Hash       string            `json:"hash" binding:"required"`
		Selections map[string]string `json:"selections" binding:"required"`
	}
	if actor, ok := catalogInput(c, &req); ok {
		catalogSaved(c, h.pricingService.ApplyPriceCatalog(c.Request.Context(), *req.Revision, actor, req.Hash, req.Selections))
	}
}
