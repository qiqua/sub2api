package admin

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"strconv"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

type oauth429AdminService interface {
	Config(context.Context) (service.OAuth429Config, error)
	SaveConfig(context.Context, service.OAuth429Config) (service.OAuth429Config, error)
	History(context.Context, int, int) ([]service.OAuth429Task, error)
}

type OAuth429Handler struct {
	service oauth429AdminService
}

func NewOAuth429Handler(s *service.OAuth429Service) *OAuth429Handler {
	return &OAuth429Handler{service: s}
}

func (h *OAuth429Handler) GetConfig(c *gin.Context) {
	cfg, err := h.service.Config(c.Request.Context())
	if err != nil {
		response.InternalError(c, "Could not load OAuth 429 configuration")
		return
	}
	response.Success(c, cfg)
}

func (h *OAuth429Handler) SaveConfig(c *gin.Context) {
	var req struct {
		service.OAuth429Config
		Revision *int64 `json:"revision"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, 512<<10))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&req); err != nil || decoder.Decode(new(any)) != io.EOF || req.Revision == nil || *req.Revision < 0 {
		response.BadRequest(c, "Expected a configuration object with its current revision")
		return
	}
	cfg := req.OAuth429Config
	cfg.Revision = *req.Revision
	if err := cfg.Validate(); err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	saved, err := h.service.SaveConfig(c.Request.Context(), cfg)
	if errors.Is(err, service.ErrOAuth429RevisionConflict) {
		response.Error(c, http.StatusConflict, "Configuration changed. Reload before saving.")
		return
	}
	if infraerrors.IsBadRequest(err) {
		response.BadRequest(c, "Check the selected actions and choose active OpenAI groups")
		return
	}
	if err != nil {
		response.InternalError(c, "Could not save OAuth 429 configuration")
		return
	}
	response.Success(c, saved)
}

// Explicit history DTOs keep worker leases, routing fingerprints and future
// private evidence fields out of the admin API, including nested audit JSON.
type oauth429ActionValues struct {
	Concurrency            *int               `json:"concurrency,omitempty"`
	ModelMapping           *map[string]string `json:"model_mapping,omitempty"`
	CompactModelMapping    *map[string]string `json:"compact_model_mapping,omitempty"`
	Schedulable            *bool              `json:"schedulable,omitempty"`
	Passthrough            *bool              `json:"passthrough,omitempty"`
	PassthroughModelFilter *bool              `json:"passthrough_model_filter,omitempty"`
	GroupIDs               *[]int64           `json:"group_ids,omitempty"`
}

type oauth429Actions struct {
	Before           oauth429ActionValues `json:"before"`
	After            oauth429ActionValues `json:"after"`
	SelectedGroupIDs []int64              `json:"selected_group_ids,omitempty"`
}

type oauth429RunEvidence struct {
	HTTPStatus int       `json:"http_status,omitempty"`
	Verdict    string    `json:"verdict"`
	StartedAt  time.Time `json:"started_at"`
	FinishedAt time.Time `json:"finished_at,omitzero"`
	RetryAt    time.Time `json:"retry_at,omitzero"`
}

type oauth429HistoryItem struct {
	AccountID     int64                 `json:"account_id"`
	AccountEpoch  int64                 `json:"account_epoch"`
	Revision      int64                 `json:"revision"`
	TriggerID     string                `json:"trigger_id"`
	Model         string                `json:"model"`
	Endpoint      string                `json:"endpoint"`
	State         string                `json:"state"`
	Reason        string                `json:"reason,omitempty"`
	TriggeredAt   time.Time             `json:"triggered_at"`
	WindowStart   time.Time             `json:"window_start"`
	SampleCount   int                   `json:"sample_count"`
	ErrorCount    int                   `json:"error_count"`
	LimitedCount  int                   `json:"limited_count"`
	Runs          []oauth429RunEvidence `json:"runs"`
	ActualActions *oauth429Actions      `json:"actual_actions,omitempty"`
}

func (h *OAuth429Handler) History(c *gin.Context) {
	limit, err := strconv.Atoi(c.DefaultQuery("limit", "20"))
	if err != nil || limit < 1 || limit > 100 {
		response.BadRequest(c, "limit must be between 1 and 100")
		return
	}
	offset, err := strconv.Atoi(c.DefaultQuery("offset", "0"))
	if err != nil || offset < 0 || offset > math.MaxInt-limit {
		response.BadRequest(c, "invalid history offset")
		return
	}
	tasks, err := h.service.History(c.Request.Context(), limit, offset)
	if err != nil {
		response.InternalError(c, "Could not load OAuth 429 history")
		return
	}
	items := make([]oauth429HistoryItem, len(tasks))
	for i := range tasks {
		t := &tasks[i]
		item := &items[i]
		*item = oauth429HistoryItem{
			AccountID: t.AccountID, AccountEpoch: t.AccountEpoch, Revision: t.Revision,
			TriggerID: t.TriggerID, Model: t.Model, Endpoint: t.Endpoint, State: t.State, Reason: t.Reason,
			TriggeredAt: t.TriggeredAt, WindowStart: t.WindowStart, SampleCount: t.SampleCount,
			ErrorCount: t.ErrorCount, LimitedCount: t.LimitedCount, Runs: make([]oauth429RunEvidence, len(t.Runs)),
		}
		for j, run := range t.Runs {
			item.Runs[j] = oauth429RunEvidence{HTTPStatus: run.HTTPStatus, Verdict: run.Verdict,
				StartedAt: run.StartedAt, FinishedAt: run.FinishedAt, RetryAt: run.RetryAt}
		}
		if len(t.ActualActions) != 0 && json.Unmarshal(t.ActualActions, &item.ActualActions) != nil {
			response.InternalError(c, "Could not read recorded OAuth 429 actions")
			return
		}
	}
	response.Success(c, gin.H{"items": items, "limit": limit, "offset": offset})
}
