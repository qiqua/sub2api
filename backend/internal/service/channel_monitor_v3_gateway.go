package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/Wei-Shaw/sub2api/internal/pkg/apicompat"
	"github.com/gin-gonic/gin"
)

func ProvideChannelMonitorV3Service(repo ChannelMonitorV3Repository, groups GroupRepository) *ChannelMonitorV3Service {
	return NewChannelMonitorV3Service(repo, groups)
}

func ProvideChannelMonitorV3Prober(repo ChannelMonitorV3Repository, groups GroupRepository, gateway *GatewayService, openai *OpenAIGatewayService, gemini *GeminiMessagesCompatService, antigravity *AntigravityGatewayService, slots *ConcurrencyService, billing *BillingService, settings *SettingService) *ChannelMonitorV3Prober {
	runner := &channelMonitorV3Gateway{groups, gateway, openai, gemini, antigravity, slots, billing}
	prober := NewChannelMonitorV3Prober(repo, runner, settings)
	prober.Start()
	return prober
}

type channelMonitorV3Gateway struct {
	groups      channelMonitorV3Groups
	gateway     *GatewayService
	openai      *OpenAIGatewayService
	gemini      *GeminiMessagesCompatService
	antigravity *AntigravityGatewayService
	slots       *ConcurrencyService
	billing     *BillingService
}

// Probes issue one text completion through the selected group's ordinary account
// and transport. They hold a real account slot and have their own fact table.
func (r *channelMonitorV3Gateway) RunProbe(ctx context.Context, groupID int64, model, prompt, effort string) (string, int64, *float64, error) {
	group, err := r.groups.GetByID(ctx, groupID)
	if err != nil {
		return "", 0, nil, err
	}
	if group == nil || group.ID != groupID || !group.IsActive() || model == "" || !group.ModelAllowlist.Allows(model) {
		return "", 0, nil, errors.New("probe source unavailable")
	}
	platform := group.Platform
	ctx = r.gateway.withGroupContext(ctx, group)
	ctx = withQualityRouteGroup(ctx, &groupID)
	isPool := false
	allOpenAIPool := false
	if platform == PlatformComposite {
		decision, ok, err := r.gateway.resolveCompositeRouteDecision(ctx, group, model, CompositeRouteEndpointChatCompletions)
		if err != nil || !ok {
			return "", 0, nil, errors.New("probe model has no active composite route")
		}
		ctx = WithCompositeRouteDecision(ctx, decision)
		if isCompositePoolDecision(decision) {
			isPool = true
			allOpenAIPool, _ = compositePoolAllOpenAIGateway(decision.CandidatePlatforms)
		} else {
			platform = decision.TargetPlatform
			if decision.UpstreamModel != "" {
				model = decision.UpstreamModel
			}
		}
	}
	mapping, restricted := r.gateway.ResolveChannelMappingAndRestrict(ctx, &groupID, model)
	if restricted || r.gateway.checkChannelPricingRestriction(ctx, &groupID, model) {
		return "", 0, nil, errors.New("probe model restricted by channel")
	}
	forwardModel := model
	if mapping.Mapped && !isPool {
		forwardModel = mapping.MappedModel
	}
	var selected *AccountSelectionResult
	if domain.UsesOpenAIGateway(platform) || allOpenAIPool {
		schedPlatform := platform
		if allOpenAIPool {
			schedPlatform = PlatformComposite
		}
		selected, _, err = r.openai.SelectAccountWithSchedulerForCapability(ctx, &groupID, "", "", forwardModel, nil, OpenAIUpstreamTransportAny, OpenAIEndpointCapabilityChatCompletions, false, false, true, schedPlatform)
	} else {
		selected, err = r.gateway.SelectAccountWithLoadAwareness(ctx, &groupID, "", forwardModel, nil, "", 0)
	}
	if err != nil || selected == nil || selected.Account == nil {
		return "", 0, nil, ErrNoAvailableAccounts
	}
	if selected.ReleaseFunc != nil {
		defer selected.ReleaseFunc()
	}
	account := selected.Account
	if !selected.Acquired {
		if plan := selected.WaitPlan; plan != nil && plan.AccountID == account.ID {
			slot, err := r.slots.AcquireAccountSlot(ctx, plan.AccountID, plan.MaxConcurrency)
			if err != nil || slot == nil || !slot.Acquired {
				return "", 0, nil, errors.New("no available account slot")
			}
			defer slot.ReleaseFunc()
		} else {
			return "", 0, nil, errors.New("no available account slot")
		}
	}
	ctx = ContextWithSelectionProfitGate(ctx, selected)
	var veto bool
	if domain.UsesOpenAIGateway(platform) || (isPool && domain.UsesOpenAIGateway(account.Platform)) {
		account, veto, _ = r.openai.ProfitControlVetoLatest(ctx, account)
	} else {
		account, veto, _ = r.gateway.GatewayProfitControlVetoLatest(ctx, account)
	}
	if veto || !account.matchesSchedulingGroup(&groupID) {
		return "", 0, nil, ErrNoAvailableAccounts
	}
	return r.complete(ctx, account, forwardModel, prompt, effort)
}

func (r *channelMonitorV3Gateway) complete(ctx context.Context, account *Account, model, prompt, effort string) (string, int64, *float64, error) {
	payload := map[string]any{"model": model, "messages": []map[string]string{{"role": "user", "content": prompt}}, "max_completion_tokens": 1024}
	if effort != "" {
		payload["reasoning_effort"] = effort
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return "", account.ID, nil, err
	}
	w := &monitorProbeResponse{headers: make(http.Header)}
	c, _ := gin.CreateTestContext(w)
	c.Request, err = http.NewRequestWithContext(ctx, http.MethodPost, "/v1/chat/completions", bytes.NewReader(body))
	if err != nil {
		return "", account.ID, nil, err
	}
	c.Request.Header.Set("Content-Type", "application/json")
	switch {
	case account.IsOpenAICompatible():
		_, err = r.openai.ForwardAsChatCompletions(ctx, c, account, body, "", "")
	case account.Platform == PlatformGemini:
		_, err = r.gemini.ForwardAsChatCompletions(ctx, c, account, body)
	case account.Platform == PlatformAntigravity && account.IsOAuth():
		_, err = r.antigravity.ForwardAsChatCompletions(ctx, c, account, body, nil)
	default:
		_, err = r.gateway.ForwardAsChatCompletions(ctx, c, account, body, nil)
	}
	if err != nil || w.status >= 400 {
		var upstream *UpstreamFailoverError
		if errors.As(err, &upstream) {
			return "", account.ID, nil, fmt.Errorf("upstream HTTP %d", upstream.StatusCode)
		}
		if w.status >= 400 {
			return "", account.ID, nil, fmt.Errorf("gateway HTTP %d", w.status)
		}
		return "", account.ID, nil, errors.New("probe request failed")
	}
	var result apicompat.ChatCompletionsResponse
	if w.overflow || json.Unmarshal(w.body.Bytes(), &result) != nil || len(result.Choices) == 0 {
		return "", account.ID, nil, errors.New("invalid probe response")
	}
	var answer string
	if err := json.Unmarshal(result.Choices[0].Message.Content, &answer); err != nil || strings.TrimSpace(answer) == "" {
		return "", account.ID, nil, errors.New("probe returned no text")
	}
	var cost *float64
	if u := result.Usage; r.billing != nil && u != nil && u.TotalTokens > 0 {
		tokens := UsageTokens{InputTokens: u.PromptTokens, OutputTokens: u.CompletionTokens}
		if u.PromptTokensDetails != nil {
			tokens.CacheReadTokens = min(u.PromptTokens, u.PromptTokensDetails.CachedTokens)
			tokens.InputTokens -= tokens.CacheReadTokens
		}
		if bill, err := r.billing.CalculateCost(account.GetMappedModel(model), tokens, account.BillingRateMultiplier()); err == nil && bill != nil {
			cost = &bill.ActualCost
		}
	}
	return answer, account.ID, cost, nil
}

type monitorProbeResponse struct {
	headers  http.Header
	body     bytes.Buffer
	status   int
	overflow bool
}

func (w *monitorProbeResponse) Header() http.Header    { return w.headers }
func (w *monitorProbeResponse) WriteHeader(status int) { w.status = status }
func (w *monitorProbeResponse) Flush()                 {}
func (w *monitorProbeResponse) Write(b []byte) (int, error) {
	if len(b) > (64<<10)-w.body.Len() {
		w.overflow = true
		return 0, errors.New("probe result exceeds capture limit")
	}
	return w.body.Write(b)
}
