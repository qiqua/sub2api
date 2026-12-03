package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"maps"
	"slices"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/lib/pq"
)

// SaveConfig and Complete both lock the selected groups. A group can change
// platform, be disabled, or be deleted between saving a policy and using it.
func validateOAuth429Groups(ctx context.Context, tx *sql.Tx, ids []int64) error {
	if len(ids) == 0 {
		return nil
	}
	rows, err := tx.QueryContext(ctx, `SELECT id FROM groups WHERE id = ANY($1)
		AND platform = $2 AND status = $3 AND deleted_at IS NULL ORDER BY id FOR SHARE`,
		pq.Array(ids), service.PlatformOpenAI, service.StatusActive)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	count := 0
	for rows.Next() {
		count++
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if count != len(ids) {
		return infraerrors.BadRequest("OAUTH_429_GROUP_INVALID", "Select active OpenAI groups")
	}
	return nil
}

// The ordinary map is the admission gate for both routes. Keep a literal
// source only if both of its previous destinations are inside the new scope.
// Pin an exact compact entry even when it matches the ordinary destination:
// an absent entry would allow the gateway-wide compact fallback on a retry.
func oauth429ModelIntersection(a *service.Account, models []string, fallback ...string) (ordinary, compact map[string]string) {
	allowed := make(map[string]bool, len(models))
	for _, model := range models {
		allowed[model] = true
	}
	ordinary = make(map[string]string)
	compact = make(map[string]string)
	for _, source := range models {
		if !a.IsModelSupported(source) {
			continue
		}
		target := source
		if !a.IsOpenAIPassthroughEnabled() {
			target = a.GetMappedModel(source)
		}
		upstream := service.ResolveOpenAIAccountUpstreamModelForRequest(a, source, false)
		compactTarget := service.ResolveOpenAIAccountUpstreamModelForRequest(a, source, true)
		if len(fallback) > 0 && fallback[0] != "" {
			if _, matched := a.ResolveCompactMappedModel(source); !matched {
				compactTarget = service.ResolveOpenAIAccountUpstreamModelForRequest(a, fallback[0], false)
			}
		}
		if allowed[target] && allowed[upstream] && allowed[compactTarget] {
			ordinary[source] = target
			compact[source] = compactTarget
		}
	}
	return ordinary, compact
}

// Complete owns the transaction, lease and epoch fences. Read the native
// controls from the locked account and merge only the keys this policy owns.
func applyOAuth429Actions(ctx context.Context, tx *sql.Tx, task *service.OAuth429Task, cfg service.OAuth429Config) error {
	if task == nil || !cfg.Enabled || cfg.Revision != task.Revision {
		return errors.New("OAuth 429 action requires the enabled trigger revision")
	}
	reason := task.DecisionReason()
	if reason == "" {
		return errors.New("OAuth 429 action requires confirmed review evidence")
	}
	if err := cfg.Validate(); err != nil {
		return err
	}
	if cfg.RemoveGroups {
		if err := validateOAuth429Groups(ctx, tx, cfg.GroupIDs); err != nil {
			return err
		}
	}

	a := service.Account{ID: task.AccountID, Platform: service.PlatformOpenAI, Type: service.AccountTypeOAuth}
	var credentials, extra []byte
	err := tx.QueryRowContext(ctx, `SELECT concurrency, schedulable,
		jsonb_build_object('model_mapping', credentials->'model_mapping', 'compact_model_mapping', credentials->'compact_model_mapping'),
		jsonb_build_object('openai_passthrough', extra->'openai_passthrough', 'openai_oauth_passthrough', extra->'openai_oauth_passthrough',
			'openai_passthrough_model_filter', extra->'openai_passthrough_model_filter')
		FROM accounts WHERE id=$1 AND platform=$2 AND type=$3 AND deleted_at IS NULL FOR UPDATE`,
		a.ID, a.Platform, a.Type).Scan(&a.Concurrency, &a.Schedulable, &credentials, &extra)
	if err != nil {
		return err
	}
	if err = json.Unmarshal(credentials, &a.Credentials); err != nil {
		return err
	}
	if err = json.Unmarshal(extra, &a.Extra); err != nil {
		return err
	}

	before, after := map[string]any{}, map[string]any{}
	next, schedulable := a.Concurrency, a.Schedulable
	if cfg.LimitConcurrency {
		next = min(a.Concurrency, cfg.TargetConcurrency)
		before["concurrency"], after["concurrency"] = a.Concurrency, next
	}
	credsPatch, extraPatch := map[string]any{}, map[string]any{}
	if cfg.LimitModels {
		previous, previousCompact := a.GetModelMapping(), a.GetCompactModelMapping()
		ordinary, compact := oauth429ModelIntersection(&a, cfg.AllowedModels, task.CompactFallback)
		if len(ordinary) == 0 {
			// An empty native whitelist admits everything. Keep the mappings for
			// manual review and use the native pause instead.
			schedulable = false
			ordinary, compact = previous, previousCompact
		} else {
			if !maps.Equal(previous, ordinary) || !maps.Equal(previousCompact, compact) {
				credsPatch["model_mapping"], credsPatch["compact_model_mapping"] = ordinary, compact
			}
			if a.IsOpenAIPassthroughEnabled() && !a.IsOpenAIPassthroughModelFilterEnabled() {
				extraPatch["openai_passthrough_model_filter"] = true
			}
		}
		before["model_mapping"], after["model_mapping"] = previous, ordinary
		before["compact_model_mapping"], after["compact_model_mapping"] = previousCompact, compact
		before["schedulable"], after["schedulable"] = a.Schedulable, schedulable
		before["passthrough"], after["passthrough"] = a.IsOpenAIPassthroughEnabled(), a.IsOpenAIPassthroughEnabled()
		before["passthrough_model_filter"] = a.IsOpenAIPassthroughModelFilterEnabled()
		after["passthrough_model_filter"] = a.IsOpenAIPassthroughModelFilterEnabled() || len(extraPatch) != 0
	}
	changed := next != a.Concurrency || schedulable != a.Schedulable || len(credsPatch) != 0 || len(extraPatch) != 0
	if changed {
		credentials, err = json.Marshal(credsPatch)
		if err != nil {
			return err
		}
		extra, err = json.Marshal(extraPatch)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `UPDATE accounts SET concurrency=$2, schedulable=$3,
			credentials=credentials || $4::jsonb, extra=extra || $5::jsonb,
			updated_at=GREATEST(clock_timestamp(),updated_at+interval '1 microsecond') WHERE id=$1`,
			a.ID, next, schedulable, string(credentials), string(extra))
		if err != nil {
			return err
		}
	}

	actual := map[string]any{"before": before, "after": after}
	if cfg.RemoveGroups {
		removed, err := removeOAuth429Groups(ctx, tx, a.ID, cfg.GroupIDs)
		if err != nil {
			return err
		}
		actual["selected_group_ids"] = cfg.GroupIDs
		before["group_ids"], after["group_ids"] = removed, []int64{}
		if len(removed) > 0 {
			changed = true
			if err := enqueueSchedulerOutbox(ctx, tx, service.SchedulerOutboxEventAccountGroupsChanged, &a.ID, nil, buildSchedulerGroupPayload(removed)); err != nil {
				return err
			}
		}
	}
	evidence := map[string]any{
		"trigger_id": task.TriggerID, "generation": task.Generation, "model": task.Model, "endpoint": task.Endpoint,
		"window_start": task.WindowStart, "triggered_at": task.TriggeredAt, "sample_count": task.SampleCount,
		"error_count": task.ErrorCount, "limited_count": task.LimitedCount, "runs": task.Runs,
	}
	if cfg.RemoveGroups {
		evidence["selected_group_ids"] = cfg.GroupIDs
	}
	err = RecordAccountActionTx(ctx, tx, AccountActionRecord{
		Source: "oauth_429", Kind: "degradation", Target: task.Model, Operation: "apply", Reason: reason,
		AccountID: a.ID, RuleEpoch: task.Revision, AccountEpoch: task.AccountEpoch,
		Before: before, After: after, Details: evidence,
	}, changed)
	if err != nil {
		return err
	}
	task.ActualActions, err = json.Marshal(actual)
	return err
}

func removeOAuth429Groups(ctx context.Context, tx *sql.Tx, accountID int64, ids []int64) ([]int64, error) {
	rows, err := tx.QueryContext(ctx, `DELETE FROM account_groups WHERE account_id=$1 AND group_id=ANY($2) RETURNING group_id`, accountID, pq.Array(ids))
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	removed := make([]int64, 0, len(ids))
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		removed = append(removed, id)
	}
	slices.Sort(removed)
	return removed, rows.Err()
}
