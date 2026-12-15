package service

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"
)

// OAuth429Config.Revision is a compare-and-swap token. Each successful save,
// including a disable/re-enable, starts a new observation window.
type OAuth429Config struct {
	Revision          int64    `json:"revision"`
	Enabled           bool     `json:"enabled"`
	MinSamples        int      `json:"min_samples"`
	ErrorPercent      int      `json:"error_percent"`
	RateLimitPercent  int      `json:"rate_limit_percent"`
	LimitConcurrency  bool     `json:"limit_concurrency"`
	TargetConcurrency int      `json:"target_concurrency"`
	LimitModels       bool     `json:"limit_models"`
	AllowedModels     []string `json:"allowed_models"`
	RemoveGroups      bool     `json:"remove_groups"`
	GroupIDs          []int64  `json:"group_ids"`
}

func DefaultOAuth429Config() OAuth429Config {
	return OAuth429Config{MinSamples: 20, ErrorPercent: 80, RateLimitPercent: 80, TargetConcurrency: 1}
}

var ErrOAuth429RevisionConflict = errors.New("OAuth 429 settings changed; reload before saving")

func (c OAuth429Config) Validate() error {
	if c.MinSamples < 20 || c.MinSamples > 200 || c.ErrorPercent < 1 || c.ErrorPercent > 100 || c.RateLimitPercent < 1 || c.RateLimitPercent > 100 {
		return errors.New("expected 20–200 samples and thresholds between 1 and 100 percent")
	}
	if c.LimitConcurrency && c.TargetConcurrency < 1 {
		return errors.New("target concurrency must be positive")
	}
	if (c.LimitModels && len(c.AllowedModels) == 0) || (c.RemoveGroups && len(c.GroupIDs) == 0) {
		return errors.New("select at least one model or group for each enabled action")
	}
	if len(c.AllowedModels) > 200 || len(c.GroupIDs) > 200 {
		return errors.New("too many selected models or groups")
	}
	seen := make(map[string]bool, len(c.AllowedModels))
	for _, model := range c.AllowedModels {
		if model == "" || len(model) > 256 || model != strings.TrimSpace(model) || strings.ContainsAny(model, "*?\r\n\x00") || seen[model] {
			return errors.New("expected distinct literal model names")
		}
		seen[model] = true
	}
	groups := make(map[int64]bool, len(c.GroupIDs))
	for _, id := range c.GroupIDs {
		if id <= 0 || groups[id] {
			return errors.New("expected distinct positive group IDs")
		}
		groups[id] = true
	}
	return nil
}

type OAuth429Observation struct {
	AccountID                                         int64
	Model, RequestModel, Endpoint, RouteHash, Request string
	CompactFallback                                   string
	Revision                                          int64
	StartedAt, At, RetryAt                            time.Time
	Status                                            int
}

type OAuth429Run struct {
	ID         string    `json:"id"`
	ResultID   string    `json:"result_id,omitempty"`
	TriggerID  string    `json:"trigger_id"`
	StartedAt  time.Time `json:"started_at"`
	FinishedAt time.Time `json:"finished_at,omitempty"`
	RetryAt    time.Time `json:"retry_at,omitempty"`
	HTTPStatus int       `json:"http_status,omitempty"`
	Verdict    string    `json:"verdict"`
}

type OAuth429Task struct {
	AccountID       int64           `json:"account_id"`
	AccountEpoch    int64           `json:"account_epoch"`
	Revision        int64           `json:"revision"`
	TriggerID       string          `json:"trigger_id"`
	Generation      int64           `json:"generation"`
	Lease           string          `json:"lease,omitempty"`
	LeaseUntil      time.Time       `json:"lease_until,omitempty"`
	Model           string          `json:"model"`
	RequestModel    string          `json:"request_model"`
	Endpoint        string          `json:"endpoint"`
	RouteHash       string          `json:"route_hash,omitempty"`
	CompactFallback string          `json:"compact_fallback,omitempty"`
	State           string          `json:"state"`
	Reason          string          `json:"reason,omitempty"`
	TriggeredAt     time.Time       `json:"triggered_at"`
	ExpiresAt       time.Time       `json:"expires_at"`
	NextRunAt       time.Time       `json:"next_run_at"`
	WindowStart     time.Time       `json:"window_start"`
	SampleCount     int             `json:"sample_count"`
	ErrorCount      int             `json:"error_count"`
	LimitedCount    int             `json:"limited_count"`
	Runs            []OAuth429Run   `json:"runs"`
	ActualActions   json.RawMessage `json:"actual_actions,omitempty"`
}

const OAuth429ConsecutiveLimit = 5

// Each completed run must belong to the original trigger. Recovered dispatches
// with unknown outcomes terminate the episode rather than issuing a replacement.
func (t OAuth429Task) consecutiveRateLimits() int {
	streak := 0
	for _, r := range t.Runs {
		if r.HTTPStatus == http.StatusTooManyRequests && r.Verdict == "rate_limited" {
			streak++
		} else {
			streak = 0
		}
	}
	return streak
}

func (t OAuth429Task) NeedsAnotherRun() bool {
	if len(t.Runs) == 0 {
		return true
	}
	last := t.Runs[len(t.Runs)-1]
	if last.Verdict != "success" && last.Verdict != "rate_limited" {
		return false
	}
	return len(t.Runs) == 1 || (len(t.Runs) < OAuth429ConsecutiveLimit+1 && t.consecutiveRateLimits() > 0 && t.consecutiveRateLimits() < OAuth429ConsecutiveLimit)
}

func (t OAuth429Task) DecisionReason() string {
	if t.TriggerID == "" || t.TriggeredAt.IsZero() || !t.ExpiresAt.After(t.TriggeredAt) || len(t.Runs) < OAuth429ConsecutiveLimit || len(t.Runs) > OAuth429ConsecutiveLimit+1 || t.consecutiveRateLimits() != OAuth429ConsecutiveLimit {
		return ""
	}
	last := t.TriggeredAt
	ids := make(map[string]bool, 2*len(t.Runs))
	for _, r := range t.Runs {
		if r.TriggerID != t.TriggerID || r.ID == "" || r.ResultID == "" || r.ID == r.ResultID || ids[r.ID] || ids[r.ResultID] || r.StartedAt.Before(last) || r.FinishedAt.Before(r.StartedAt) || r.FinishedAt.After(t.ExpiresAt) {
			return ""
		}
		if (r.Verdict == "rate_limited" && r.HTTPStatus != http.StatusTooManyRequests) || (r.Verdict != "rate_limited" && (r.Verdict != "success" || r.HTTPStatus < 200 || r.HTTPStatus >= 300)) {
			return ""
		}
		ids[r.ID], ids[r.ResultID] = true, true
		last = r.FinishedAt
		if r.RetryAt.After(last) {
			last = r.RetryAt
		}
	}
	return "five_consecutive_429"
}

type OAuth429Repository interface {
	SetCompactRoute(context.Context, string) error
	Config(context.Context) (OAuth429Config, error)
	SaveConfig(context.Context, OAuth429Config) (OAuth429Config, error)
	History(context.Context, int, int) ([]OAuth429Task, error)
	Observe(context.Context, OAuth429Observation) error
	Claim(context.Context) (*OAuth429Task, error)
	DeferClaim(context.Context, OAuth429Task) error
	StartRun(context.Context, OAuth429Task) (*OAuth429Run, error)
	FinishRun(context.Context, OAuth429Task, OAuth429Run) error
	Complete(context.Context, OAuth429Task) error
}
