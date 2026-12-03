package admin

import (
	"database/sql"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

func qualityPlanRequest(c *gin.Context) (planID, actorID int64, ok bool) {
	subject, found := middleware.GetAuthSubjectFromContext(c)
	if !found || subject.UserID <= 0 {
		response.Unauthorized(c, "authenticated administrator required")
		return 0, 0, false
	}
	role, found := middleware.GetUserRoleFromContext(c)
	if !found || role != service.RoleAdmin {
		response.Forbidden(c, "administrator access required")
		return 0, 0, false
	}
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		response.BadRequest(c, "invalid plan id")
		return 0, 0, false
	}
	return id, subject.UserID, true
}

func qualityHistoryLimit(c *gin.Context) (int, bool) {
	limit, err := strconv.Atoi(c.DefaultQuery("limit", "50"))
	if err != nil || limit < 1 || limit > 1000 {
		response.BadRequest(c, "limit must be between 1 and 1000")
		return 0, false
	}
	return limit, true
}

func qualityError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, service.ErrQualityBusy):
		response.ErrorWithDetails(c, http.StatusConflict, "a round is already running", "QUALITY_BUSY", nil)
	case errors.Is(err, service.ErrQualityConflict):
		response.ErrorWithDetails(c, http.StatusConflict, "plan state, ownership or lease changed; review current holds and history", "QUALITY_CONFLICT", nil)
	case errors.Is(err, service.ErrQualityConfig):
		response.BadRequest(c, "invalid quality configuration; check the model, quiz, thresholds, retention and action targets")
	case errors.Is(err, sql.ErrNoRows):
		response.NotFound(c, "plan not found")
	default:
		response.InternalError(c, "unable to complete the scheduled test operation")
	}
}

func scheduledPlanWriteError(c *gin.Context, err error) {
	if strings.HasPrefix(err.Error(), "invalid cron expression:") {
		response.BadRequest(c, "invalid cron expression")
		return
	}
	qualityError(c, err)
}

func (h *ScheduledTestHandler) RunQualityNow(c *gin.Context) {
	id, _, ok := qualityPlanRequest(c)
	if !ok {
		return
	}
	run, err := h.scheduledTestSvc.RunQualityNow(c.Request.Context(), id)
	if err != nil {
		qualityError(c, err)
		return
	}
	c.JSON(http.StatusOK, run)
}

func (h *ScheduledTestHandler) ListQualityRuns(c *gin.Context) {
	id, _, ok := qualityPlanRequest(c)
	if !ok {
		return
	}
	limit, ok := qualityHistoryLimit(c)
	if !ok {
		return
	}
	runs, err := h.scheduledTestSvc.ListQualityRuns(c.Request.Context(), id, limit)
	if err != nil {
		qualityError(c, err)
		return
	}
	c.JSON(http.StatusOK, runs)
}

func (h *ScheduledTestHandler) ListQualityActions(c *gin.Context) {
	id, _, ok := qualityPlanRequest(c)
	if !ok {
		return
	}
	limit, ok := qualityHistoryLimit(c)
	if !ok {
		return
	}
	actions, err := h.scheduledTestSvc.ListQualityActions(c.Request.Context(), id, limit)
	if err != nil {
		qualityError(c, err)
		return
	}
	c.JSON(http.StatusOK, actions)
}

func (h *ScheduledTestHandler) ListQualityHolds(c *gin.Context) {
	id, _, ok := qualityPlanRequest(c)
	if !ok {
		return
	}
	holds, err := h.scheduledTestSvc.ListQualityHolds(c.Request.Context(), id)
	if err != nil {
		qualityError(c, err)
		return
	}
	c.JSON(http.StatusOK, holds)
}

func (h *ScheduledTestHandler) ReleaseQuality(c *gin.Context) {
	id, actorID, ok := qualityPlanRequest(c)
	if !ok {
		return
	}
	if err := h.scheduledTestSvc.ReleaseQuality(c.Request.Context(), id, actorID); err != nil {
		qualityError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}
