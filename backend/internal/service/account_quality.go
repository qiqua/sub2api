/**
 * [INPUT]: 依赖 AccountQualityRepository、AccountRepository 与系统配置，管理巡检题库与并发租约状态
 * [OUTPUT]: 对外提供 AccountQualityService、AccountQualityConfig 及轮次认领、结果落库与取消安全收尾能力
 * [POS]: internal/service 的账号智商巡检核心领域层，驱动上游探测结论向账号标签与调度状态收敛
 * [PROTOCOL]: Update this header on change, then check GEMINI.md
 */
package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
)

var (
	ErrQualityConfig   = errors.New("invalid account quality configuration")
	ErrQualityBusy     = errors.New("quality round already claimed")
	ErrQualityConflict = errors.New("quality configuration, ownership or lease changed")
)

type AccountQualityConfig struct {
	QuizVersion      string                   `json:"quiz_version"`
	Action           string                   `json:"action"`
	FailureThreshold int                      `json:"failure_threshold"`
	PassThreshold    int                      `json:"pass_threshold"`
	AutoRestore      bool                     `json:"auto_restore"`
	GroupIDs         []int64                  `json:"group_ids,omitempty"`
	SelectedModels   []string                 `json:"selected_models,omitempty"`
	BPS              *AccountQualityBPSConfig `json:"bps,omitempty"`
}

type AccountQualityQuestion struct {
	ID         string `json:"id"`
	Prompt     string `json:"prompt"`
	Output     string `json:"output"`
	Parsed     string `json:"parsed"`
	Verdict    string `json:"verdict"`
	Reason     string `json:"reason"`
	HTTPStatus int    `json:"http_status"`
	Truncated  bool   `json:"truncated"`
}

type AccountQualityRound struct {
	ResolvedModel string                   `json:"resolved_model"`
	Path          string                   `json:"path"`
	Verdict       string                   `json:"verdict"`
	Questions     []AccountQualityQuestion `json:"questions"`
}

type AccountQualityRun struct {
	ID             int64      `json:"id"`
	PlanID         int64      `json:"plan_id"`
	AccountID      int64      `json:"account_id"`
	PlanEpoch      int64      `json:"plan_epoch"`
	AccountEpoch   int64      `json:"account_epoch"`
	Source         string     `json:"source"`
	RequestedModel string     `json:"requested_model"`
	QuizVersion    string     `json:"quiz_version"`
	StartedAt      time.Time  `json:"started_at"`
	FinishedAt     *time.Time `json:"finished_at"`
	TerminalReason string     `json:"terminal_reason,omitempty"`
	AccountQualityRound
}

type AccountQualityAction struct {
	Source         string    `json:"source"`
	ConflictFields []string  `json:"conflict_fields,omitempty"`
	ID             int64     `json:"id"`
	PlanID         int64     `json:"plan_id"`
	RunID          int64     `json:"run_id"`
	AccountID      int64     `json:"account_id"`
	ActorID        int64     `json:"actor_id"`
	Kind           string    `json:"kind"`
	Target         string    `json:"target"`
	Operation      string    `json:"operation"`
	Reason         string    `json:"reason"`
	CreatedAt      time.Time `json:"created_at"`
}

type AccountQualityHold struct {
	Kind           string `json:"kind"`
	Target         string `json:"target"`
	PlanEpoch      int64  `json:"plan_epoch"`
	AccountEpoch   int64  `json:"account_epoch"`
	RunID          int64  `json:"run_id"`
	ConflictReason string `json:"conflict_reason,omitempty"`
}

type AccountQualityStore interface {
	ClaimQuality(context.Context, *ScheduledTestPlan, string, time.Time) (*AccountQualityRun, error)
	FinishQuality(context.Context, *AccountQualityRun, AccountQualityRound) error
	ListQualityRuns(context.Context, int64, int) ([]AccountQualityRun, error)
	ListQualityActions(context.Context, int64, int) ([]AccountQualityAction, error)
	ListQualityHolds(context.Context, int64) ([]AccountQualityHold, error)
	ReleaseQuality(context.Context, int64, int64) error
}

type accountQualityProbe interface {
	ProbeAccountQuality(context.Context, int64, string, string) AccountQualityRound
}

func validateAccountQualityPlan(plan *ScheduledTestPlan) error {
	if plan == nil {
		return ErrQualityConfig
	}
	q := plan.Quality
	if q == nil {
		return nil
	}
	if q.Action == "" {
		q.Action = "observe"
	}
	if q.QuizVersion == "" {
		q.QuizVersion = "quiz-v1"
	}
	if q.FailureThreshold == 0 {
		q.FailureThreshold = 3
	}
	if q.PassThreshold == 0 {
		q.PassThreshold = 2
	}
	if plan.MaxResults == 0 {
		plan.MaxResults = 50
	}
	if q.QuizVersion != "quiz-v1" || !validQualityModel(plan.ModelID) || plan.AccountID <= 0 || plan.MaxResults < 1 || plan.MaxResults > 1000 || q.FailureThreshold < 1 || q.FailureThreshold > 1000 || q.PassThreshold < 1 || q.PassThreshold > 1000 {
		return fmt.Errorf("%w: check model, quiz version, retention and thresholds", ErrQualityConfig)
	}
	if len(q.GroupIDs) > 64 || len(q.SelectedModels) > 64 {
		return ErrQualityConfig
	}
	switch q.Action {
	case "group", "pause":
		if len(q.SelectedModels) == 0 {
			return fmt.Errorf("%w: select evidence models", ErrQualityConfig)
		}
	case "observe", "model":
	case QualityActionEnableBPS:
		if err := q.BPS.Validate(); err != nil {
			return fmt.Errorf("%w: %v", ErrQualityConfig, err)
		}
	default:
		return ErrQualityConfig
	}
	if q.Action != QualityActionEnableBPS && q.BPS != nil {
		return ErrQualityConfig
	}
	if (q.Action == "group") != (len(q.GroupIDs) > 0) {
		return fmt.Errorf("%w: select groups only for a group action", ErrQualityConfig)
	}
	models := make(map[string]bool, len(q.SelectedModels))
	for _, m := range q.SelectedModels {
		if !validQualityModel(m) || models[m] {
			return ErrQualityConfig
		}
		models[m] = true
	}
	ids := make(map[int64]bool, len(q.GroupIDs))
	for _, id := range q.GroupIDs {
		if id <= 0 || ids[id] {
			return ErrQualityConfig
		}
		ids[id] = true
	}
	return nil
}

func validQualityModel(m string) bool {
	return m != "" && len(m) <= 100 && !strings.ContainsAny(m, "*?") && strings.IndexFunc(m, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) < 0
}

// PrepareScheduledQualityPlan is shared by admin creation and the atomic account-import transaction.
func PrepareScheduledQualityPlan(p *ScheduledTestPlan, now time.Time) error {
	if p == nil || p.Quality == nil {
		return ErrQualityConfig
	}
	if err := validateAccountQualityPlan(p); err != nil {
		return err
	}
	next, err := computeNextRun(p.CronExpression, now)
	if err != nil || next.IsZero() {
		return fmt.Errorf("%w: invalid cron expression", ErrQualityConfig)
	}
	p.NextRunAt = &next
	return nil
}

func (s *ScheduledTestService) qualityStore() (AccountQualityStore, error) {
	store, ok := s.planRepo.(AccountQualityStore)
	if !ok {
		return nil, errors.New("account quality store unavailable")
	}
	return store, nil
}

func (s *ScheduledTestService) RunQualityNow(ctx context.Context, planID int64) (*AccountQualityRun, error) {
	p, err := s.GetPlan(ctx, planID)
	if err != nil {
		return nil, err
	}
	return s.runQuality(ctx, p, "manual")
}

func (s *ScheduledTestService) runQuality(ctx context.Context, p *ScheduledTestPlan, source string) (*AccountQualityRun, error) {
	if p == nil || p.Quality == nil {
		return nil, ErrQualityConfig
	}
	if !p.Enabled {
		return nil, ErrQualityConflict
	}
	store, err := s.qualityStore()
	if err != nil {
		return nil, err
	}
	if s.qualityProbe == nil {
		return nil, errors.New("account quality probe unavailable")
	}
	next, err := computeNextRun(p.CronExpression, time.Now())
	if err != nil || next.IsZero() {
		return nil, ErrQualityConfig
	}
	run, err := store.ClaimQuality(ctx, p, source, next)
	if err != nil {
		return nil, err
	}
	probeCtx, cancel := context.WithTimeout(withAccountQualityProbeRun(ctx, run), 90*time.Second)
	defer cancel()
	round := s.qualityProbe.ProbeAccountQuality(probeCtx, run.AccountID, run.RequestedModel, run.QuizVersion)
	finishCtx := ctx
	if probeCtx.Err() != nil {
		// Cancellation is evidence of neither correctness nor failure. Never submit a late action.
		round.Verdict = "unknown"
		finishCtx = context.WithoutCancel(ctx)
	}
	if err := store.FinishQuality(finishCtx, run, round); err != nil {
		return nil, err
	}
	return run, nil
}

func qualityResultLimit(limit int) int {
	if limit <= 0 {
		return 50
	}
	return min(limit, 1000)
}

func (s *ScheduledTestService) ListQualityRuns(ctx context.Context, planID int64, limit int) ([]AccountQualityRun, error) {
	store, err := s.qualityStore()
	if err != nil {
		return nil, err
	}
	return store.ListQualityRuns(ctx, planID, qualityResultLimit(limit))
}

func (s *ScheduledTestService) ListQualityActions(ctx context.Context, planID int64, limit int) ([]AccountQualityAction, error) {
	store, err := s.qualityStore()
	if err != nil {
		return nil, err
	}
	return store.ListQualityActions(ctx, planID, qualityResultLimit(limit))
}

func (s *ScheduledTestService) ListQualityHolds(ctx context.Context, planID int64) ([]AccountQualityHold, error) {
	store, err := s.qualityStore()
	if err != nil {
		return nil, err
	}
	return store.ListQualityHolds(ctx, planID)
}

func (s *ScheduledTestService) ReleaseQuality(ctx context.Context, planID, actorID int64) error {
	if actorID <= 0 {
		return ErrQualityConfig
	}
	store, err := s.qualityStore()
	if err != nil {
		return err
	}
	return store.ReleaseQuality(ctx, planID, actorID)
}
