/**
 * [INPUT]: 依赖 service.AccountInspectionService 与 internal/pkg/response 标准错误封装
 * [OUTPUT]: 对外提供 AccountInspectionHandler（GetStatus、UpdateSettings、Start、Stop）后台账号巡检接口
 * [POS]: internal/handler/admin 的定时/手动账号健康巡检与自动处置控制器
 * [PROTOCOL]: Update this header on change, then check GEMINI.md
 */
package admin

import (
	"errors"
	"net/http"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

type AccountInspectionHandler struct {
	svc *service.AccountInspectionService
}

func NewAccountInspectionHandler(svc *service.AccountInspectionService) *AccountInspectionHandler {
	return &AccountInspectionHandler{svc: svc}
}

func (h *AccountInspectionHandler) GetStatus(c *gin.Context) {
	if h == nil || h.svc == nil {
		response.Error(c, http.StatusServiceUnavailable, "account inspection service unavailable")
		return
	}
	status, err := h.svc.GetStatus(c.Request.Context())
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, status)
}

func (h *AccountInspectionHandler) UpdateSettings(c *gin.Context) {
	if h == nil || h.svc == nil {
		response.Error(c, http.StatusServiceUnavailable, "account inspection service unavailable")
		return
	}
	var req service.AccountInspectionSettings
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "invalid inspection settings")
		return
	}
	settings, err := h.svc.UpdateSettings(c.Request.Context(), req)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, settings)
}

func (h *AccountInspectionHandler) Start(c *gin.Context) {
	if h == nil || h.svc == nil {
		response.Error(c, http.StatusServiceUnavailable, "account inspection service unavailable")
		return
	}
	run, err := h.svc.StartRun(c.Request.Context(), true)
	if err != nil {
		if errors.Is(err, service.ErrAccountInspectionRunning) {
			response.Error(c, http.StatusConflict, "account inspection is already running")
			return
		}
		response.ErrorFrom(c, err)
		return
	}
	response.Accepted(c, run)
}

func (h *AccountInspectionHandler) Stop(c *gin.Context) {
	if h == nil || h.svc == nil {
		response.Error(c, http.StatusServiceUnavailable, "account inspection service unavailable")
		return
	}
	run, err := h.svc.StopRun(c.Request.Context())
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, run)
}
