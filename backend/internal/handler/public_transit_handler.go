/**
 * [INPUT]: 依赖 internal/service.PublicTransitService 与 internal/pkg/response 标准错误封装
 * [OUTPUT]: 对外提供 PublicTransitHandler 及其 Discovery、Snapshot、SnapshotAuto、SnapshotV2 匿名 HTTP 处理器
 * [POS]: handler 层公开资料出口控制器，服务 /.well-known/ai-transit.json 与 /api/public/transit/* 路由
 * [PROTOCOL]: Update this header on change, then check GEMINI.md
 */

package handler

import (
	"net/http"
	"net/url"
	"strings"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

// ============================================================================
// 公开资料出口 HTTP 处理器
// ============================================================================

type PublicTransitHandler struct {
	publicTransitService *service.PublicTransitService
}

func NewPublicTransitHandler(publicTransitService *service.PublicTransitService) *PublicTransitHandler {
	return &PublicTransitHandler{publicTransitService: publicTransitService}
}

func (h *PublicTransitHandler) ensureReady(c *gin.Context) bool {
	if h == nil || h.publicTransitService == nil {
		response.Error(c, http.StatusServiceUnavailable, "Public snapshot unavailable")
		return false
	}
	return true
}

func (h *PublicTransitHandler) Discovery(c *gin.Context) {
	if !h.ensureReady(c) {
		return
	}
	payload, err := h.publicTransitService.Discovery(c.Request.Context(), requestBaseURL(c))
	if err != nil {
		publicTransitError(c, err)
		return
	}
	c.JSON(http.StatusOK, payload)
}

func (h *PublicTransitHandler) Snapshot(c *gin.Context) {
	if !h.ensureReady(c) {
		return
	}
	payload, err := h.publicTransitService.Snapshot(c.Request.Context(), requestBaseURL(c))
	if err != nil {
		publicTransitError(c, err)
		return
	}
	c.JSON(http.StatusOK, payload)
}

func (h *PublicTransitHandler) SnapshotAuto(c *gin.Context) {
	if !h.ensureReady(c) {
		return
	}
	payload, err := h.publicTransitService.SnapshotAuto(c.Request.Context(), requestBaseURL(c), c.Query("range"))
	if err != nil {
		publicTransitError(c, err)
		return
	}
	c.JSON(http.StatusOK, payload)
}

func (h *PublicTransitHandler) SnapshotV2(c *gin.Context) {
	if !h.ensureReady(c) {
		return
	}
	payload, err := h.publicTransitService.SnapshotV2Range(c.Request.Context(), requestBaseURL(c), c.Query("range"))
	if err != nil {
		publicTransitError(c, err)
		return
	}
	c.JSON(http.StatusOK, payload)
}

func requestBaseURL(c *gin.Context) string {
	if c == nil || c.Request == nil {
		return ""
	}
	scheme := "http"
	if c.Request.TLS != nil || strings.EqualFold(strings.TrimSpace(c.GetHeader("X-Forwarded-Proto")), "https") {
		scheme = "https"
	}
	host := strings.TrimSpace(c.Request.Host)
	if host == "" || strings.ContainsAny(host, "/\\ \t\r\n@") {
		return ""
	}
	u, err := url.Parse(scheme + "://" + host)
	if err != nil || u.User != nil || u.Host != host || u.Hostname() == "" || (u.Port() != "" && len(u.Port()) > 5) {
		return ""
	}
	return u.String()
}

func publicTransitError(c *gin.Context, err error) {
	if infraerrors.Reason(err) == "PUBLIC_TRANSIT_DISABLED" {
		response.NotFound(c, "Public transit is disabled")
		return
	}
	response.Error(c, http.StatusServiceUnavailable, "Public snapshot unavailable")
}
