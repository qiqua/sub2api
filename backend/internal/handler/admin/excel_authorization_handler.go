package admin

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"

	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

type ExcelAuthorizationHandler struct {
	auth *service.ExcelAuthorizationService
}

func NewExcelAuthorizationHandler(auth *service.ExcelAuthorizationService) *ExcelAuthorizationHandler {
	return &ExcelAuthorizationHandler{auth: auth}
}

func (h *ExcelAuthorizationHandler) Register(admin *gin.RouterGroup) {
	settings := admin.Group("/excel-bps", h.requireAdmin)
	settings.GET("/settings", h.settings)
	settings.PUT("/settings", h.updateSettings)
	account := admin.Group("/accounts/:id/excel-bps", h.requireAdmin)
	account.GET("", h.status)
	account.POST("/authorize", h.begin)
	account.POST("/complete", h.complete)
	account.POST("/revoke", h.revoke)
	account.POST("/probe", h.probe)
}

func (h *ExcelAuthorizationHandler) requireAdmin(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	role, _ := middleware.GetUserRoleFromContext(c)
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok || subject.UserID <= 0 || role != service.RoleAdmin || adminaccess.RestrictedFromContext(c.Request.Context()) != nil {
		response.Forbidden(c, "A full administrator is required")
		c.Abort()
		return
	}
	if h.auth == nil {
		response.Error(c, http.StatusServiceUnavailable, "Excel authorization is unavailable")
		c.Abort()
	}
}

func excelAccountParam(c *gin.Context) (int64, bool) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		response.BadRequest(c, "Invalid account ID")
		return 0, false
	}
	return id, true
}

func excelDecode(c *gin.Context, dst any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, 16384))
	dec.DisallowUnknownFields()
	if dec.Decode(dst) != nil || dec.Decode(new(any)) != io.EOF {
		response.BadRequest(c, "Invalid Excel authorization request")
		return false
	}
	return true
}

func excelResult(c *gin.Context, data any, err error) {
	switch {
	case err == nil:
		response.Success(c, data)
	case errors.Is(err, service.ErrExcelConflict):
		response.Error(c, http.StatusConflict, "Excel authorization or policy changed. Reload the account before retrying.")
	case errors.Is(err, service.ErrExcelConsent):
		response.BadRequest(c, "Consent, account eligibility or configuration does not allow this action.")
	case errors.Is(err, service.ErrExcelRejected):
		response.Forbidden(c, "The independent Excel grant was rejected. Authorize the matching account and workspace.")
	case errors.Is(err, service.ErrAccountNotFound):
		response.NotFound(c, "Account not found")
	default:
		response.Error(c, http.StatusServiceUnavailable, "The Excel authorization operation could not be completed.")
	}
}

func (h *ExcelAuthorizationHandler) settings(c *gin.Context) {
	p, err := h.auth.Policy(c.Request.Context())
	excelResult(c, p, err)
}

func (h *ExcelAuthorizationHandler) updateSettings(c *gin.Context) {
	var patch service.ExcelPolicyPatch
	if !excelDecode(c, &patch) {
		return
	}
	if patch.Enabled == nil && patch.AutoDisable403 == nil && patch.AutoMoveOn403 == nil && patch.RecoveryProbe == nil && patch.RecoveryGroupID == nil {
		response.BadRequest(c, "No Excel settings were supplied")
		return
	}
	p, err := h.auth.UpdatePolicy(c.Request.Context(), patch)
	excelResult(c, p, err)
}

func (h *ExcelAuthorizationHandler) status(c *gin.Context) {
	id, ok := excelAccountParam(c)
	if !ok {
		return
	}
	v, err := h.auth.Status(c.Request.Context(), id)
	excelResult(c, v, err)
}

func (h *ExcelAuthorizationHandler) begin(c *gin.Context) {
	id, ok := excelAccountParam(c)
	if !ok {
		return
	}
	var body struct {
		Consent bool `json:"consent"`
	}
	if !excelDecode(c, &body) {
		return
	}
	subject, _ := middleware.GetAuthSubjectFromContext(c)
	u, err := h.auth.Begin(c.Request.Context(), id, subject.UserID, body.Consent)
	excelResult(c, gin.H{"url": u}, err)
}

func (h *ExcelAuthorizationHandler) complete(c *gin.Context) {
	id, ok := excelAccountParam(c)
	if !ok {
		return
	}
	var body struct {
		State string `json:"state"`
		Code  string `json:"code"`
	}
	if !excelDecode(c, &body) {
		return
	}
	subject, _ := middleware.GetAuthSubjectFromContext(c)
	excelResult(c, nil, h.auth.Complete(c.Request.Context(), id, subject.UserID, body.State, body.Code))
}

func (h *ExcelAuthorizationHandler) revoke(c *gin.Context) {
	id, ok := excelAccountParam(c)
	if !ok {
		return
	}
	excelResult(c, nil, h.auth.Revoke(c.Request.Context(), id))
}

func (h *ExcelAuthorizationHandler) probe(c *gin.Context) {
	id, ok := excelAccountParam(c)
	if !ok {
		return
	}
	excelResult(c, nil, h.auth.Probe(c.Request.Context(), id))
}
