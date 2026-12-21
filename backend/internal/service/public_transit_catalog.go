/**
 * [INPUT]: 依赖 Group、AvailableChannel、PricingService、matchGroupModelPricing 与 internal/pkg/usagestats 缓存窗口聚合模型
 * [OUTPUT]: 对外提供同包 buildPublicTransitGroups、toPublicTransitModel 与 publicGroupCacheUsage 公开目录构造器
 * [POS]: service 层公开资料出口目录合成模块，负责过滤专属分组、执行模型白名单与合并分组缓存命中率窗口
 * [PROTOCOL]: Update this header on change, then check GEMINI.md
 */

package service

import (
	"context"
	"sort"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/usagestats"
)

// ============================================================================
// 公开分组与模型价格目录合成
// ============================================================================

func buildPublicTransitGroups(
	configuredGroups []Group,
	channels []AvailableChannel,
	cacheUsageByGroupID map[int64]PublicTransitCacheUsage,
	pricingService *PricingService,
) []PublicTransitGroup {
	type groupKey struct {
		id       int64
		name     string
		platform string
	}
	byKey := make(map[groupKey]*PublicTransitGroup)
	modelSeen := make(map[groupKey]map[string]struct{})
	groupByKey := make(map[groupKey]Group)

	for _, g := range configuredGroups {
		if g.Status != StatusActive || g.IsExclusive || !publicTransitLabel(g.Name) || !publicTransitLabel(g.Platform) {
			continue
		}
		key := groupKey{id: g.ID, name: g.Name, platform: g.Platform}
		groupByKey[key] = g
		byKey[key] = &PublicTransitGroup{
			ID:               g.ID,
			Name:             g.Name,
			Platform:         g.Platform,
			SubscriptionType: g.SubscriptionType,
			RateMultiplier:   g.RateMultiplier,
			IsExclusive:      false,
			CacheUsage:       publicCacheUsageForGroup(cacheUsageByGroupID, g.ID),
			Models:           []PublicTransitModel{},
		}
		modelSeen[key] = make(map[string]struct{})
	}

	for _, ch := range channels {
		if ch.Status != StatusActive {
			continue
		}
		for _, g := range ch.Groups {
			if g.IsExclusive {
				continue
			}
			key := groupKey{id: g.ID, name: g.Name, platform: g.Platform}
			out, ok := byKey[key]
			if !ok {
				continue
			}
			for _, m := range ch.SupportedModels {
				if (m.Platform != g.Platform && g.Platform != PlatformComposite) ||
					!groupByKey[key].ModelAllowlist.Allows(m.Name) ||
					!publicTransitLabel(m.Name) ||
					!publicTransitLabel(m.Platform) {
					continue
				}
				modelKey := strings.ToLower(m.Platform + "\x00" + m.Name)
				if _, exists := modelSeen[key][modelKey]; exists {
					continue
				}
				modelSeen[key][modelKey] = struct{}{}
				group := groupByKey[key]
				out.Models = append(out.Models, toPublicTransitModel(m, group))
			}
		}
	}

	for _, g := range configuredGroups {
		if g.Status != StatusActive || g.IsExclusive || !g.ModelAllowlistEnabled() || !publicTransitLabel(g.Name) || !publicTransitLabel(g.Platform) {
			continue
		}
		key := groupKey{id: g.ID, name: g.Name, platform: g.Platform}
		out, ok := byKey[key]
		if !ok {
			continue
		}
		for _, modelName := range g.ModelAllowlist.Models {
			modelName = strings.TrimSpace(modelName)
			if modelName == "" || strings.Contains(modelName, "*") || !publicTransitLabel(modelName) {
				continue
			}
			modelKey := strings.ToLower(g.Platform + "\x00" + modelName)
			if _, exists := modelSeen[key][modelKey]; exists {
				continue
			}
			modelSeen[key][modelKey] = struct{}{}
			out.Models = append(out.Models, toPublicTransitModel(
				supportedModelFromPublicCatalog(g.Platform, modelName, pricingService),
				g,
			))
		}
	}

	groups := make([]PublicTransitGroup, 0, len(byKey))
	for _, g := range byKey {
		sort.SliceStable(g.Models, func(i, j int) bool {
			return strings.ToLower(g.Models[i].StandardModel) < strings.ToLower(g.Models[j].StandardModel)
		})
		groups = append(groups, *g)
	}
	sort.SliceStable(groups, func(i, j int) bool {
		if groups[i].Platform == groups[j].Platform {
			return strings.ToLower(groups[i].Name) < strings.ToLower(groups[j].Name)
		}
		return groups[i].Platform < groups[j].Platform
	})
	return groups
}

func publicPricingService(channelService *ChannelService) *PricingService {
	if channelService == nil {
		return nil
	}
	return channelService.pricingService
}

func supportedModelFromPublicCatalog(platform, name string, pricingService *PricingService) SupportedModel {
	out := SupportedModel{
		Name:          name,
		Platform:      platform,
		PricingSource: ModelPriceSourceUnknown,
		CatalogSource: ModelCatalogSourceGroupModelsList,
	}
	if pricingService == nil {
		return out
	}
	if lp := pricingService.GetModelPricing(name); lp != nil {
		out.Pricing = synthesizePricingFromLiteLLM(lp, nil)
		out.PricingSource = ModelPriceSourceStandard
	}
	return out
}

func toPublicTransitModel(m SupportedModel, group Group) PublicTransitModel {
	if override := matchGroupModelPricing(&group, m.Name); override != nil {
		m.Pricing = override
		m.PricingSource = ModelPriceSourceCustom
	}
	billingMode := publicBillingMode(m.Pricing)
	priceSource := m.PricingSource
	if priceSource == "" {
		if m.Pricing != nil {
			priceSource = ModelPriceSourceCustom
		} else {
			priceSource = ModelPriceSourceUnknown
		}
	}
	catalogSource := m.CatalogSource
	if catalogSource == "" {
		catalogSource = ModelCatalogSourceChannel
	}
	out := PublicTransitModel{
		StandardModel:     m.Name,
		RawModel:          m.Name,
		Platform:          m.Platform,
		BillingMode:       billingMode,
		PriceSource:       priceSource,
		CatalogSource:     catalogSource,
		Price:             toPublicTransitPrice(m.Pricing, group),
		Source:            defaultPublicTransitModelSource(),
		SupportedProtocol: protocolsForPlatform(m.Platform),
	}
	if m.Pricing != nil {
		out.Intervals = toPublicTransitIntervals(m.Pricing.Intervals)
	}
	return out
}

func publicBillingMode(p *ChannelModelPricing) string {
	if p == nil || p.BillingMode == "" {
		return string(BillingModeToken)
	}
	if p.BillingMode == BillingModePerRequest || p.BillingMode == BillingModeImage {
		return string(BillingModePerRequest)
	}
	return string(BillingModeToken)
}

func toPublicTransitPrice(p *ChannelModelPricing, group Group) *PublicTransitModelPrice {
	if p == nil {
		return nil
	}
	return &PublicTransitModelPrice{
		InputUSDPerToken:       p.InputPrice,
		OutputUSDPerToken:      p.OutputPrice,
		CacheWriteUSDPerToken:  p.CacheWritePrice,
		CacheReadUSDPerToken:   p.CacheReadPrice,
		ImageOutputUSDPerToken: p.ImageOutputPrice,
		PerRequestUSD:          p.PerRequestPrice,
		ImageSizePrices:        publicImageSizePrices(p, group),
	}
}

func publicImageSizePrices(p *ChannelModelPricing, group Group) map[string]*float64 {
	if p == nil || (p.BillingMode != BillingModeImage && p.BillingMode != BillingModePerRequest) {
		return nil
	}
	prices := map[string]*float64{}
	if group.ImagePrice1K != nil {
		prices["1k"] = group.ImagePrice1K
	}
	if group.ImagePrice2K != nil {
		prices["2k"] = group.ImagePrice2K
	}
	if group.ImagePrice4K != nil {
		prices["4k"] = group.ImagePrice4K
	}
	if len(prices) == 0 {
		return nil
	}
	return prices
}

func toPublicTransitIntervals(src []PricingInterval) []PublicTransitPriceInterval {
	out := make([]PublicTransitPriceInterval, 0, len(src))
	for _, iv := range src {
		out = append(out, PublicTransitPriceInterval{
			MinTokens:             iv.MinTokens,
			MaxTokens:             iv.MaxTokens,
			TierLabel:             iv.TierLabel,
			InputUSDPerToken:      iv.InputPrice,
			OutputUSDPerToken:     iv.OutputPrice,
			CacheWriteUSDPerToken: iv.CacheWritePrice,
			CacheReadUSDPerToken:  iv.CacheReadPrice,
			PerRequestUSD:         iv.PerRequestPrice,
		})
	}
	return out
}

func defaultPublicTransitModelSource() PublicTransitModelSource {
	return PublicTransitModelSource{Disclosure: "undisclosed"}
}

func protocolsForPlatform(platform string) []string {
	switch strings.ToLower(platform) {
	case "anthropic":
		return []string{"anthropic_messages", "openai_compatible"}
	case "openai":
		return []string{"openai_chat_completions", "openai_responses"}
	case "gemini":
		return []string{"gemini", "openai_compatible"}
	default:
		return []string{"openai_compatible"}
	}
}

// ============================================================================
// 分组缓存命中率窗口汇总映射
// ============================================================================

func (s *PublicTransitService) publicGroupCacheUsage(ctx context.Context) (map[int64]PublicTransitCacheUsage, error) {
	if s == nil || s.usageRepo == nil {
		return map[int64]PublicTransitCacheUsage{}, nil
	}
	cacheRepo, ok := s.usageRepo.(interface {
		GetGroupCacheUsageSummary(context.Context, time.Time, time.Time) ([]usagestats.GroupCacheUsageSummary, error)
	})
	if !ok {
		return map[int64]PublicTransitCacheUsage{}, nil
	}
	now := time.Now().UTC()
	rows, err := cacheRepo.GetGroupCacheUsageSummary(ctx, now.Add(-24*time.Hour), now.Add(-7*24*time.Hour))
	if err != nil {
		return nil, err
	}
	out := make(map[int64]PublicTransitCacheUsage, len(rows))
	for _, row := range rows {
		out[row.GroupID] = publicCacheUsageFromSummary(row)
	}
	return out, nil
}

func publicCacheUsageForGroup(cacheUsageByGroupID map[int64]PublicTransitCacheUsage, groupID int64) PublicTransitCacheUsage {
	if usage, ok := cacheUsageByGroupID[groupID]; ok {
		return usage
	}
	return PublicTransitCacheUsage{
		Last24h: PublicTransitCacheUsageWindow{Period: "last_24h"},
		Last7d:  PublicTransitCacheUsageWindow{Period: "last_7d"},
		Total:   PublicTransitCacheUsageWindow{Period: "total"},
	}
}

func publicCacheUsageFromSummary(row usagestats.GroupCacheUsageSummary) PublicTransitCacheUsage {
	return PublicTransitCacheUsage{
		Last24h: publicCacheUsageWindow("last_24h", row.Last24h),
		Last7d:  publicCacheUsageWindow("last_7d", row.Last7d),
		Total:   publicCacheUsageWindow("total", row.Total),
	}
}

func publicCacheUsageWindow(period string, src usagestats.GroupCacheUsageWindow) PublicTransitCacheUsageWindow {
	return PublicTransitCacheUsageWindow{
		Period:              period,
		InputTokens:         src.InputTokens,
		CacheCreationTokens: src.CacheCreationTokens,
		CacheReadTokens:     src.CacheReadTokens,
		CacheHitRate:        src.CacheHitRate,
	}
}
