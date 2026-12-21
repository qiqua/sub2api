/**
 * [INPUT]: 依赖 service.BPSExitPool、middleware 管理员与受限密钥鉴权及 response 分页封装
 * [OUTPUT]: 对外提供 BPSPoolHandler（Get、Put、Delete、Probe、Options）账号专属出口代理池管理接口
 * [POS]: internal/handler/admin 的 BasisPoints 出口代理池配置与节点健康探测控制器
 * [PROTOCOL]: Update this header on change, then check GEMINI.md
 */
package admin

import (
	"encoding/json"
	"io"
	"net/http"
	"strconv"

	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

type BPSPoolHandler struct {
	pool *service.BPSExitPool
}

func NewBPSPoolHandler(pool *service.BPSExitPool) *BPSPoolHandler {
	return &BPSPoolHandler{pool: pool}
}

func bpsPoolAccountID(c *gin.Context) (int64, bool) {
	role, ok := middleware.GetUserRoleFromContext(c)
	if !ok || role != service.RoleAdmin || adminaccess.RestrictedFromContext(c.Request.Context()) != nil {
		response.Forbidden(c, "Full administrator access required")
		return 0, false
	}
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		response.BadRequest(c, "Invalid account ID")
		return 0, false
	}
	return id, true
}

func (h *BPSPoolHandler) ensureReady(c *gin.Context) bool {
	c.Header("Cache-Control", "no-store")
	if h == nil || h.pool == nil {
		response.Error(c, http.StatusServiceUnavailable, "BPS exit pool service unavailable")
		return false
	}
	return true
}

func (h *BPSPoolHandler) view(c *gin.Context, id int64) {
	if !h.ensureReady(c) {
		return
	}
	v, err := h.pool.View(c.Request.Context(), id)
	if !response.ErrorFrom(c, err) {
		response.Success(c, v)
	}
}

func (h *BPSPoolHandler) Get(c *gin.Context) {
	if id, ok := bpsPoolAccountID(c); ok {
		h.view(c, id)
	}
}

func (h *BPSPoolHandler) Put(c *gin.Context) {
	if !h.ensureReady(c) {
		return
	}
	id, ok := bpsPoolAccountID(c)
	if !ok {
		return
	}
	var cfg service.BPSPoolConfig
	decoder := json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, 8192))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&cfg); err != nil || decoder.Decode(&struct{}{}) != io.EOF {
		response.BadRequest(c, "Invalid BPS exit pool configuration")
		return
	}
	if !response.ErrorFrom(c, h.pool.Configure(c.Request.Context(), id, cfg)) {
		h.view(c, id)
	}
}

func (h *BPSPoolHandler) Delete(c *gin.Context) {
	if !h.ensureReady(c) {
		return
	}
	id, ok := bpsPoolAccountID(c)
	if ok && !response.ErrorFrom(c, h.pool.Remove(c.Request.Context(), id)) {
		response.Success(c, nil)
	}
}

func (h *BPSPoolHandler) Probe(c *gin.Context) {
	if !h.ensureReady(c) {
		return
	}
	id, ok := bpsPoolAccountID(c)
	if !ok {
		return
	}
	proxyID, err := strconv.ParseInt(c.Param("proxy_id"), 10, 64)
	if err != nil || proxyID <= 0 {
		response.BadRequest(c, "Invalid local proxy ID")
		return
	}
	if !response.ErrorFrom(c, h.pool.Probe(c.Request.Context(), id, proxyID)) {
		h.view(c, id)
	}
}

func (h *BPSPoolHandler) Options(c *gin.Context) {
	if !h.ensureReady(c) {
		return
	}
	if _, ok := bpsPoolAccountID(c); !ok {
		return
	}
	page, size := response.ParsePagination(c)
	items, total, err := h.pool.Options(c.Request.Context(), page, size, c.Query("search"))
	if !response.ErrorFrom(c, err) {
		response.Paginated(c, items, total, page, size)
	}
}
