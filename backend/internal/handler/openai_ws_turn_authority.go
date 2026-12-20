package handler

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/ip"
	"github.com/Wei-Shaw/sub2api/internal/service"
	coderws "github.com/coder/websocket"
)

func openAIWSTurnAccessDenied(cause error) error {
	return service.NewOpenAIWSClientCloseError(coderws.StatusPolicyViolation, "group access changed or could not be verified; please reconnect", cause)
}

// fresh must be the result of GetByKeyForReentry for this grant. Auto routing
// passes that same snapshot to the pinned resolver for selected-group admission.
func (h *OpenAIGatewayHandler) authorizeOpenAIWSTurnPrimary(ctx context.Context, primary, fresh *service.APIKey, subscription *service.UserSubscription, clientIP, model string, candidates []string, image bool) (*service.UserSubscription, error) {
	if primary == nil || fresh == nil || primary.Key == "" || fresh.Key != primary.Key || primary.ID <= 0 || fresh.ID != primary.ID ||
		primary.User == nil || primary.User.ID != primary.UserID || fresh.UserID <= 0 || fresh.UserID != primary.UserID ||
		fresh.User == nil || fresh.User.ID != fresh.UserID || fresh.User.DeletedAt != nil || !fresh.User.IsActive() {
		return nil, openAIWSTurnAccessDenied(nil)
	}
	simple := h.cfg != nil && h.cfg.RunMode == config.RunModeSimple
	billingBlocked := fresh.Status == service.StatusAPIKeyExpired || fresh.Status == service.StatusAPIKeyQuotaExhausted
	if (!fresh.IsActive() && (!simple || !billingBlocked)) || (!simple && (fresh.IsExpired() || fresh.IsQuotaExhausted())) {
		return nil, openAIWSTurnAccessDenied(nil)
	}
	if len(fresh.IPWhitelist) > 0 || len(fresh.IPBlacklist) > 0 {
		// A missing compiled rule set must never turn a configured ACL into allow-all.
		if (len(fresh.IPWhitelist) > 0 && fresh.CompiledIPWhitelist == nil) || (len(fresh.IPBlacklist) > 0 && fresh.CompiledIPBlacklist == nil) {
			return nil, openAIWSTurnAccessDenied(nil)
		}
		if ok, _ := ip.CheckIPRestrictionWithCompiledRules(clientIP, fresh.CompiledIPWhitelist, fresh.CompiledIPBlacklist); !ok {
			return nil, openAIWSTurnAccessDenied(nil)
		}
	}

	group := fresh.Group
	mode := service.NormalizeAPIKeyRoutingMode(fresh.RoutingMode)
	model = strings.TrimSpace(model)
	if mode == "" || mode != service.NormalizeAPIKeyRoutingMode(primary.RoutingMode) || model == "" {
		return nil, openAIWSTurnAccessDenied(nil)
	}
	if fresh.GroupID == nil {
		if mode != service.APIKeyRoutingModeFixed || primary.GroupID != nil || primary.Group != nil || group != nil || subscription != nil ||
			(!simple && !(fresh.User.Balance > 0)) || h.settingService == nil || !h.settingService.IsUngroupedKeySchedulingAllowed(ctx) {
			return nil, openAIWSTurnAccessDenied(nil)
		}
		return nil, nil
	}
	if primary.GroupID == nil || primary.Group == nil || group == nil || group.ID <= 0 || group.ID != *fresh.GroupID || group.ID != *primary.GroupID ||
		group.ID != primary.Group.ID || !group.IsActive() || group.Platform != primary.Group.Platform || group.SubscriptionType != primary.Group.SubscriptionType {
		return nil, openAIWSTurnAccessDenied(nil)
	}
	if !group.IsSubscriptionType() && !fresh.User.CanBindGroup(group.ID, group.IsExclusive) {
		return nil, openAIWSTurnAccessDenied(nil)
	}
	if !group.ModelAllowlist.Allows(model) || blockedModelAllowlistCandidate(group, candidates) != "" {
		return nil, service.NewOpenAIWSClientCloseError(coderws.StatusPolicyViolation, "model is not available for this group", nil)
	}
	if image && !service.GroupAllowsImageGeneration(group) {
		return nil, service.NewOpenAIWSClientCloseError(coderws.StatusPolicyViolation, service.ImageGenerationPermissionMessage(), nil)
	}
	if mode == service.APIKeyRoutingModeAuto {
		// Resolve (or revalidate for an existing pin) checks both grants and
		// identifies the subscription to charge, which may be in another group.
		return nil, nil
	}
	if !service.SameAPIKeyBillingRoute(primary, fresh) || group.MaxReasoningEffort != primary.Group.MaxReasoningEffort ||
		group.MaxReasoningEffortOverLimit != primary.Group.MaxReasoningEffortOverLimit || !slices.Equal(group.ReasoningEffortMappings, primary.Group.ReasoningEffortMappings) {
		return nil, openAIWSTurnAccessDenied(nil)
	}
	if group.Platform == service.PlatformComposite {
		// The first frame installs its route after primary authorization. On
		// later frames, the transport and upstream model are already pinned.
		if pinnedModel, pinned := service.ResolvedUpstreamModelFromContext(ctx); pinned {
			public, _ := service.RequestedPublicModelFromContext(ctx)
			platform, _ := service.ResolvedTargetPlatformFromContext(ctx)
			source, _ := service.CompositeRouteSourceFromContext(ctx)
			if model != public {
				return nil, newOpenAIWSUnsupportedModelSwitchError(model)
			}
			route, err := h.compositeResolver.Resolve(ctx, group.ID, model, service.CompositeRouteEndpointResponses)
			if err != nil || !route.Matched || route.UpstreamModel != pinnedModel || route.TargetPlatform != platform || route.Source != source {
				return nil, openAIWSTurnAccessDenied(err)
			}
		} else if poolCandidates := service.CompositeCandidatePlatformsFromContext(ctx); len(poolCandidates) > 0 && h.compositeResolver != nil {
			if public, ok := service.RequestedPublicModelFromContext(ctx); ok && public != "" && model != public {
				return nil, newOpenAIWSUnsupportedModelSwitchError(model)
			}
			route, err := h.compositeResolver.Resolve(ctx, group.ID, model, service.CompositeRouteEndpointResponses)
			if err != nil || !route.Matched {
				return nil, openAIWSTurnAccessDenied(err)
			}
			wsCompatible := false
			for _, candidate := range route.CandidatePlatforms {
				if isResponsesWebSocketCompositePlatform(candidate) && slices.Contains(poolCandidates, candidate) {
					wsCompatible = true
					break
				}
			}
			if !wsCompatible && (!isResponsesWebSocketCompositePlatform(route.TargetPlatform) || !slices.Contains(poolCandidates, route.TargetPlatform)) {
				return nil, openAIWSTurnAccessDenied(nil)
			}
		}
	}
	if simple || !group.IsSubscriptionType() {
		if subscription != nil || (!simple && !(fresh.User.Balance > 0)) {
			return nil, openAIWSTurnAccessDenied(nil)
		}
		return nil, nil
	}
	return h.authorizeOpenAIWSFixedSubscription(ctx, fresh, subscription)
}

func (h *OpenAIGatewayHandler) authorizeOpenAIWSFixedSubscription(ctx context.Context, key *service.APIKey, pinned *service.UserSubscription) (*service.UserSubscription, error) {
	if pinned == nil || pinned.ID <= 0 || pinned.UserID != key.UserID || pinned.GroupID != key.Group.ID || h.subscriptionService == nil {
		return nil, openAIWSTurnAccessDenied(nil)
	}
	sameGrant := func(sub *service.UserSubscription) bool {
		return sub != nil && sub.ID == pinned.ID && sub.UserID == key.UserID && sub.GroupID == key.Group.ID &&
			sub.DeletedAt == nil && !sub.StartsAt.After(time.Now()) && sub.IsActive()
	}
	sub, err := h.subscriptionService.GetActiveSubscriptionForReentry(ctx, key.UserID, key.Group.ID)
	if err != nil || !sameGrant(sub) {
		return nil, openAIWSTurnAccessDenied(err)
	}
	maintenance, err := h.subscriptionService.ValidateAndCheckLimits(sub, key.Group)
	if maintenance {
		sub, err = h.subscriptionService.EnsureWindowMaintenance(ctx, sub)
		if err != nil || !sameGrant(sub) {
			return nil, openAIWSTurnAccessDenied(err)
		}
		maintenance, err = h.subscriptionService.ValidateAndCheckLimits(sub, key.Group)
	}
	if err != nil || maintenance {
		return nil, openAIWSTurnAccessDenied(err)
	}
	return sub, nil
}

func authorizeOpenAIWSTurnAccount(group *service.Group, account *service.Account, platform, mappedModel string, image, compact bool) error {
	if account == nil || account.ID <= 0 || account.Platform != platform || !account.IsSchedulableForModel(mappedModel) {
		return openAIWSTurnAccessDenied(nil)
	}
	if group != nil && ((group.RequireOAuthOnly && account.Type == service.AccountTypeAPIKey) || (group.RequirePrivacySet && !account.IsPrivacySet())) {
		return openAIWSTurnAccessDenied(nil)
	}
	if strings.TrimSpace(mappedModel) == "" || !account.IsModelSupported(mappedModel) {
		return newOpenAIWSUnsupportedModelSwitchError(mappedModel)
	}
	// Account and channel aliases can resolve to an image model even when the
	// public name did not express image intent.
	image = image || service.IsImageGenerationIntentForPlatformValidated("/v1/responses", mappedModel, nil, platform) ||
		service.IsImageGenerationIntentForPlatformValidated("/v1/responses", account.GetMappedModel(mappedModel), nil, platform)
	if image {
		if !service.GroupAllowsImageGeneration(group) {
			return service.NewOpenAIWSClientCloseError(coderws.StatusPolicyViolation, service.ImageGenerationPermissionMessage(), nil)
		}
		if account.IsGrok() {
			if eligible, _ := account.GrokMediaGenerationEligibility(); !eligible {
				return openAIWSTurnAccessDenied(nil)
			}
		} else if !account.SupportsOpenAIImageCapability(service.OpenAIImagesCapabilityBasic) {
			return openAIWSTurnAccessDenied(nil)
		}
	}
	capability := openAIResponsesRequiredCapabilityForRequest(image, compact, platform)
	if !account.SupportsOpenAIEndpointCapability(capability) || (compact && !account.IsGrok() && !account.AllowsOpenAICompact()) {
		return openAIWSTurnAccessDenied(nil)
	}
	return nil
}
