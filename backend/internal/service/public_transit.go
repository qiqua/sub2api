/**
 * [INPUT]: 依赖 ChannelService、ChannelMonitorService、SettingService、PaymentConfigService、GroupRepository 与 UsageLogRepository
 * [OUTPUT]: 对外提供 PublicTransitService（Discovery、Snapshot、SnapshotAuto、Enabled、PageEnabled）及 ai-transit.v1 契约结构体与路径常量
 * [POS]: service 层公开资料出口核心编排器，与 public_transit_catalog.go、public_transit_passive.go 协作生成脱敏公开快照
 * [PROTOCOL]: Update this header on change, then check GEMINI.md
 */

package service

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"golang.org/x/sync/singleflight"
)

// ============================================================================
// 公开资料出口协议常量与标签脱敏校验
// ============================================================================

const (
	PublicTransitSchemaVersion = "ai-transit.v1"
	PublicTransitSystem        = "sub2api"

	PublicTransitWellKnownPath  = "/.well-known/ai-transit.json"
	PublicTransitSnapshotPath   = "/api/public/transit/snapshot"
	PublicTransitV1SnapshotPath = "/api/public/transit/v1/snapshot"
	PublicTransitPagePath       = "/public/transit"
)

type publicTransitCacheEntry struct {
	value     any
	expiresAt time.Time
}

const publicTransitCacheTTL = 15 * time.Second

// PublicTransitService 聚合只读白名单公开快照，严禁直接暴露内部鉴权端点与私有标识。
type PublicTransitService struct {
	channelService *ChannelService
	monitorService *ChannelMonitorService
	settingService *SettingService
	paymentConfig  *PaymentConfigService
	groupRepo      GroupRepository
	usageRepo      UsageLogRepository
	passiveRepo    PublicTransitPassiveMonitorRepository
	monitorV2      *ChannelMonitorV2Service

	cacheMu sync.RWMutex
	cache   map[string]publicTransitCacheEntry
	sf      singleflight.Group
}

func NewPublicTransitService(
	channelService *ChannelService,
	monitorService *ChannelMonitorService,
	settingService *SettingService,
	paymentConfig *PaymentConfigService,
	groupRepo GroupRepository,
	usageRepo UsageLogRepository,
) *PublicTransitService {
	return &PublicTransitService{
		channelService: channelService,
		monitorService: monitorService,
		settingService: settingService,
		paymentConfig:  paymentConfig,
		groupRepo:      groupRepo,
		usageRepo:      usageRepo,
	}
}

// 仅发布安全的配置展示标签，拒绝任何疑似凭据、邮箱、URL 或 IP 文本对外回显。
var publicTransitPrivateLabel = regexp.MustCompile(`(?i)@|://|[\x00-\x1f\x7f]|(?:^|[^a-z0-9])(?:sk-|ghp_|eyJ[a-z0-9_-]{12}|bearer\s|cookie|access[_-]?token|refresh[_-]?token|api[_-]?key|(?:token|key|password|secret)\s*[:=])|[a-z0-9_+/=-]{48,}|(?:\d{1,3}\.){3}\d{1,3}`)

func publicTransitLabel(s string) bool {
	return strings.TrimSpace(s) != "" && len(s) <= 192 && !publicTransitPrivateLabel.MatchString(s)
}

func isAdminOnlyPublicMonitor(name, groupName string) bool {
	for _, raw := range []string{name, groupName} {
		lower := strings.ToLower(strings.TrimSpace(raw))
		if lower == "" {
			continue
		}
		for _, marker := range []string{"[admin]", "admin-only", "admin_only", "[private]", "仅管理员"} {
			if strings.Contains(lower, marker) {
				return true
			}
		}
	}
	return false
}

func publicTransitStationName(s string) string {
	if publicTransitLabel(s) {
		return s
	}
	return defaultSiteName
}

// ============================================================================
// 运行时开关读取与公开快照结构定义
// ============================================================================

type PublicTransitRuntime struct {
	APIEnabled  bool
	PageEnabled bool
	Monitor     ChannelMonitorRuntime
}

func (s *SettingService) GetPublicTransitRuntime(ctx context.Context) PublicTransitRuntime {
	if s == nil || s.settingRepo == nil {
		return PublicTransitRuntime{}
	}
	vals, err := s.settingRepo.GetMultiple(ctx, []string{
		SettingKeyPublicTransitEnabled,
		SettingKeyPublicTransitPageEnabled,
		SettingKeyChannelMonitorMode,
		SettingKeyChannelMonitorEnabled,
	})
	if err != nil {
		return PublicTransitRuntime{APIEnabled: false, PageEnabled: false}
	}
	return PublicTransitRuntime{
		APIEnabled:  vals[SettingKeyPublicTransitEnabled] == "true",
		PageEnabled: publicTransitPageEnabledFromSettings(vals),
		Monitor: ChannelMonitorRuntime{
			Enabled: !isFalseSettingValue(vals[SettingKeyChannelMonitorEnabled]),
			Mode:    normalizeChannelMonitorMode(vals[SettingKeyChannelMonitorMode]),
		},
	}
}

func (s *PublicTransitService) Enabled(ctx context.Context) bool {
	if s == nil || s.settingService == nil {
		return false
	}
	return s.settingService.GetPublicTransitRuntime(ctx).APIEnabled
}

func (s *PublicTransitService) PageEnabled(ctx context.Context) bool {
	if s == nil || s.settingService == nil {
		return false
	}
	return s.settingService.GetPublicTransitRuntime(ctx).PageEnabled
}

func (s *PublicTransitService) cachedOrLoad(key string, load func() (any, error)) (any, error) {
	now := time.Now()
	s.cacheMu.RLock()
	if entry, ok := s.cache[key]; ok && now.Before(entry.expiresAt) {
		s.cacheMu.RUnlock()
		return entry.value, nil
	}
	s.cacheMu.RUnlock()

	val, err, _ := s.sf.Do(key, func() (any, error) {
		nowInner := time.Now()
		s.cacheMu.RLock()
		if entry, ok := s.cache[key]; ok && nowInner.Before(entry.expiresAt) {
			s.cacheMu.RUnlock()
			return entry.value, nil
		}
		s.cacheMu.RUnlock()

		loaded, loadErr := load()
		if loadErr != nil {
			return nil, loadErr
		}
		s.cacheMu.Lock()
		if s.cache == nil {
			s.cache = make(map[string]publicTransitCacheEntry, 8)
		}
		if len(s.cache) >= 64 {
			for k, v := range s.cache {
				if !nowInner.Before(v.expiresAt) {
					delete(s.cache, k)
				}
			}
			if len(s.cache) >= 64 {
				clear(s.cache)
			}
		}
		s.cache[key] = publicTransitCacheEntry{
			value:     loaded,
			expiresAt: nowInner.Add(publicTransitCacheTTL),
		}
		s.cacheMu.Unlock()
		return loaded, nil
	})
	return val, err
}

func publicTransitRuntimeCacheKey(prefix, baseURL, extra string, rt PublicTransitRuntime) string {
	return fmt.Sprintf("%s|%s|%s|page=%t|mon=%t|mode=%s", prefix, baseURL, extra, rt.PageEnabled, rt.Monitor.Enabled, rt.Monitor.Mode)
}

func (s *PublicTransitService) SnapshotAuto(ctx context.Context, baseURL, rawRange string) (any, error) {
	if s == nil || s.settingService == nil {
		return nil, infraerrors.NotFound("PUBLIC_TRANSIT_DISABLED", "public transit snapshot is disabled")
	}
	runtime := s.settingService.GetPublicTransitRuntime(ctx)
	if !runtime.APIEnabled {
		return nil, infraerrors.NotFound("PUBLIC_TRANSIT_DISABLED", "public transit snapshot is disabled")
	}
	if runtime.Monitor.PassiveAggregationAllowed() {
		period := string(normalizePublicTransitPassiveRange(rawRange))
		return s.cachedOrLoad(publicTransitRuntimeCacheKey("v2", baseURL, period, runtime), func() (any, error) {
			return s.snapshotV2(ctx, baseURL, period, runtime)
		})
	}
	return s.cachedOrLoad(publicTransitRuntimeCacheKey("v1", baseURL, "", runtime), func() (any, error) {
		return s.snapshot(ctx, baseURL, runtime)
	})
}

type PublicTransitDiscovery struct {
	SchemaVersion  string   `json:"schema_version"`
	System         string   `json:"system"`
	SnapshotURL    string   `json:"snapshot_url"`
	SnapshotV2URL  string   `json:"snapshot_v2_url,omitempty"`
	MonitoringMode string   `json:"monitoring_mode,omitempty"`
	Capabilities   []string `json:"capabilities,omitempty"`
	HomepageURL    string   `json:"homepage_url,omitempty"`
	GeneratedAt    string   `json:"generated_at"`
}

type PublicTransitSnapshot struct {
	SchemaVersion  string                        `json:"schema_version"`
	System         string                        `json:"system"`
	GeneratedAt    string                        `json:"generated_at"`
	MonitoringMode string                        `json:"monitoring_mode,omitempty"`
	Station        PublicTransitStation          `json:"station"`
	Billing        PublicTransitBilling          `json:"billing"`
	Groups         []PublicTransitGroup          `json:"groups"`
	Monitoring     []PublicTransitMonitor        `json:"monitoring"`
	Cache          PublicTransitCacheDisclosure  `json:"cache"`
	Disclosure     PublicTransitSourceDisclosure `json:"disclosure"`
	Limits         PublicTransitLimits           `json:"limits"`
	Completeness   PublicTransitCompleteness     `json:"completeness"`
	Endpoints      PublicTransitEndpoints        `json:"endpoints"`
}

type PublicTransitStation struct {
	Name        string `json:"name"`
	HomepageURL string `json:"homepage_url"`
	PriceURL    string `json:"price_url"`
	MonitorURL  string `json:"monitor_url"`
	SupportURL  string `json:"support_url,omitempty"`
	SystemType  string `json:"system_type"`
}

type PublicTransitBilling struct {
	Currency                 string  `json:"currency"`
	CreditCurrency           string  `json:"credit_currency"`
	RechargeRatio            string  `json:"recharge_ratio"`
	RechargeMultiplier       float64 `json:"recharge_multiplier"`
	RechargeMultiplierUnit   string  `json:"recharge_multiplier_unit"`
	MinimumTopUp             float64 `json:"minimum_top_up"`
	ModelBasisPrice          string  `json:"model_basis_price"`
	ModelPriceUnit           string  `json:"model_price_unit"`
	StandardizedPriceVersion string  `json:"standardized_price_version"`
}

type PublicTransitGroup struct {
	ID               int64                   `json:"-"`
	Name             string                  `json:"name"`
	Platform         string                  `json:"platform"`
	SubscriptionType string                  `json:"subscription_type,omitempty"`
	RateMultiplier   float64                 `json:"rate_multiplier"`
	IsExclusive      bool                    `json:"is_exclusive"`
	CacheUsage       PublicTransitCacheUsage `json:"cache_usage"`
	Models           []PublicTransitModel    `json:"models"`
}

type PublicTransitCacheUsage struct {
	Last24h PublicTransitCacheUsageWindow `json:"last_24h"`
	Last7d  PublicTransitCacheUsageWindow `json:"last_7d"`
	Total   PublicTransitCacheUsageWindow `json:"total"`
}

type PublicTransitCacheUsageWindow struct {
	Period              string  `json:"period"`
	InputTokens         int64   `json:"input_tokens"`
	CacheCreationTokens int64   `json:"cache_creation_tokens"`
	CacheReadTokens     int64   `json:"cache_read_tokens"`
	CacheHitRate        float64 `json:"cache_hit_rate"`
}

type PublicTransitModel struct {
	StandardModel     string                       `json:"standard_model"`
	RawModel          string                       `json:"raw_model"`
	Platform          string                       `json:"platform"`
	BillingMode       string                       `json:"billing_mode"`
	PriceSource       string                       `json:"price_source"`
	CatalogSource     string                       `json:"catalog_source"`
	Price             *PublicTransitModelPrice     `json:"price,omitempty"`
	Source            PublicTransitModelSource     `json:"source"`
	SupportedProtocol []string                     `json:"supported_protocols"`
	Intervals         []PublicTransitPriceInterval `json:"intervals,omitempty"`
}

type PublicTransitModelPrice struct {
	InputUSDPerToken       *float64            `json:"input_usd_per_token,omitempty"`
	OutputUSDPerToken      *float64            `json:"output_usd_per_token,omitempty"`
	CacheWriteUSDPerToken  *float64            `json:"cache_write_usd_per_token,omitempty"`
	CacheReadUSDPerToken   *float64            `json:"cache_read_usd_per_token,omitempty"`
	ImageOutputUSDPerToken *float64            `json:"image_output_usd_per_token,omitempty"`
	PerRequestUSD          *float64            `json:"per_request_usd,omitempty"`
	ImageSizePrices        map[string]*float64 `json:"image_size_prices,omitempty"`
}

type PublicTransitPriceInterval struct {
	MinTokens             int      `json:"min_tokens"`
	MaxTokens             *int     `json:"max_tokens,omitempty"`
	TierLabel             string   `json:"tier_label,omitempty"`
	InputUSDPerToken      *float64 `json:"input_usd_per_token,omitempty"`
	OutputUSDPerToken     *float64 `json:"output_usd_per_token,omitempty"`
	CacheWriteUSDPerToken *float64 `json:"cache_write_usd_per_token,omitempty"`
	CacheReadUSDPerToken  *float64 `json:"cache_read_usd_per_token,omitempty"`
	PerRequestUSD         *float64 `json:"per_request_usd,omitempty"`
}

type PublicTransitModelSource struct {
	UpstreamType    string `json:"upstream_type,omitempty"`
	AccountPoolType string `json:"account_pool_type,omitempty"`
	Disclosure      string `json:"disclosure"`
}

type PublicTransitMonitor struct {
	Name                string                          `json:"name"`
	Provider            string                          `json:"provider"`
	GroupName           string                          `json:"group_name,omitempty"`
	PrimaryModel        string                          `json:"primary_model"`
	PrimaryStatus       string                          `json:"primary_status"`
	Availability7d      float64                         `json:"availability_7d"`
	Availability15d     float64                         `json:"availability_15d"`
	Availability30d     float64                         `json:"availability_30d"`
	AvgLatency7dMs      *int                            `json:"avg_latency_7d_ms,omitempty"`
	LatestLatencyMs     *int                            `json:"latest_latency_ms,omitempty"`
	LatestPingLatencyMs *int                            `json:"latest_ping_latency_ms,omitempty"`
	LastCheckedAt       string                          `json:"last_checked_at,omitempty"`
	ExtraModels         []PublicTransitExtraModelStatus `json:"extra_models"`
	Models              []PublicTransitMonitorModel     `json:"models"`
	Timeline            []PublicTransitMonitorTimeline  `json:"timeline"`
}

type PublicTransitExtraModelStatus struct {
	Model     string `json:"model"`
	Status    string `json:"status"`
	LatencyMs *int   `json:"latency_ms,omitempty"`
}

type PublicTransitMonitorModel struct {
	Model           string  `json:"model"`
	LatestStatus    string  `json:"latest_status"`
	LatestLatencyMs *int    `json:"latest_latency_ms,omitempty"`
	Availability7d  float64 `json:"availability_7d"`
	Availability15d float64 `json:"availability_15d"`
	Availability30d float64 `json:"availability_30d"`
	AvgLatency7dMs  *int    `json:"avg_latency_7d_ms,omitempty"`
}

type PublicTransitMonitorTimeline struct {
	Status        string `json:"status"`
	LatencyMs     *int   `json:"latency_ms,omitempty"`
	PingLatencyMs *int   `json:"ping_latency_ms,omitempty"`
	CheckedAt     string `json:"checked_at"`
}

type PublicTransitCacheDisclosure struct {
	Supported     bool     `json:"supported"`
	WriteUnit     string   `json:"write_unit,omitempty"`
	ReadUnit      string   `json:"read_unit,omitempty"`
	HitRate       *float64 `json:"hit_rate,omitempty"`
	HitRatePeriod string   `json:"hit_rate_period,omitempty"`
}

type PublicTransitSourceDisclosure struct {
	UpstreamType    string `json:"upstream_type,omitempty"`
	AccountPoolType string `json:"account_pool_type,omitempty"`
	IsMixed         bool   `json:"is_mixed,omitempty"`
	IsReverse       bool   `json:"is_reverse,omitempty"`
	Note            string `json:"note"`
}

type PublicTransitLimits struct {
	Concurrency       string `json:"concurrency,omitempty"`
	RPM               string `json:"rpm,omitempty"`
	TPM               string `json:"tpm,omitempty"`
	DailyQuota        string `json:"daily_quota,omitempty"`
	OverLimitBehavior string `json:"over_limit_behavior,omitempty"`
	DynamicRateLimit  string `json:"dynamic_rate_limit,omitempty"`
}

type PublicTransitCompleteness struct {
	HasRechargeRatio    bool     `json:"has_recharge_ratio"`
	HasGroupMultipliers bool     `json:"has_group_multipliers"`
	HasModelPricing     bool     `json:"has_model_pricing"`
	HasMonitoring       bool     `json:"has_monitoring"`
	HasSourceDisclosure bool     `json:"has_source_disclosure"`
	Warnings            []string `json:"warnings"`
}

type PublicTransitEndpoints struct {
	DiscoveryURL  string `json:"discovery_url"`
	SnapshotURL   string `json:"snapshot_url"`
	SnapshotV2URL string `json:"snapshot_v2_url,omitempty"`
	PublicPageURL string `json:"public_page_url,omitempty"`
}

// ============================================================================
// 发现文档与 V1 快照组装
// ============================================================================

func (s *PublicTransitService) Discovery(ctx context.Context, baseURL string) (*PublicTransitDiscovery, error) {
	if s == nil || s.settingService == nil {
		return nil, infraerrors.NotFound("PUBLIC_TRANSIT_DISABLED", "public transit snapshot is disabled")
	}
	runtime := s.settingService.GetPublicTransitRuntime(ctx)
	if !runtime.APIEnabled {
		return nil, infraerrors.NotFound("PUBLIC_TRANSIT_DISABLED", "public transit snapshot is disabled")
	}
	now := time.Now().UTC().Format(time.RFC3339)
	monitorRuntime := runtime.Monitor
	capabilities := []string{}
	if monitorRuntime.ActiveProbesAllowed() {
		capabilities = append(capabilities, "active_monitoring")
	}
	if monitorRuntime.PassiveAggregationAllowed() {
		capabilities = append(capabilities, "passive_monitoring")
	}
	payload := &PublicTransitDiscovery{
		SchemaVersion:  PublicTransitSchemaVersion,
		System:         PublicTransitSystem,
		SnapshotURL:    absoluteURL(baseURL, PublicTransitSnapshotPath),
		SnapshotV2URL:  absoluteURL(baseURL, PublicTransitPassiveSnapshotPath),
		MonitoringMode: monitorRuntime.Mode,
		Capabilities:   capabilities,
		GeneratedAt:    now,
	}
	if runtime.PageEnabled {
		payload.HomepageURL = absoluteURL(baseURL, PublicTransitPagePath)
	}
	return payload, nil
}

func (s *PublicTransitService) Snapshot(ctx context.Context, baseURL string) (*PublicTransitSnapshot, error) {
	if s == nil || s.settingService == nil {
		return nil, infraerrors.NotFound("PUBLIC_TRANSIT_DISABLED", "public transit snapshot is disabled")
	}
	runtime := s.settingService.GetPublicTransitRuntime(ctx)
	if !runtime.APIEnabled {
		return nil, infraerrors.NotFound("PUBLIC_TRANSIT_DISABLED", "public transit snapshot is disabled")
	}
	val, err := s.cachedOrLoad(publicTransitRuntimeCacheKey("v1", baseURL, "", runtime), func() (any, error) {
		return s.snapshot(ctx, baseURL, runtime)
	})
	if err != nil {
		return nil, err
	}
	snap, _ := val.(*PublicTransitSnapshot)
	return snap, nil
}

func (s *PublicTransitService) snapshot(ctx context.Context, baseURL string, runtime PublicTransitRuntime) (*PublicTransitSnapshot, error) {
	if s.paymentConfig == nil || s.channelService == nil || s.groupRepo == nil {
		return nil, fmt.Errorf("public transit dependencies not initialized")
	}
	publicSettings, err := s.settingService.GetPublicSettings(ctx)
	if err != nil {
		return nil, fmt.Errorf("load public settings: %w", err)
	}
	paymentCfg, err := s.paymentConfig.GetPaymentConfig(ctx)
	if err != nil {
		return nil, fmt.Errorf("load payment config: %w", err)
	}
	channels, err := s.channelService.ListAvailable(ctx)
	if err != nil {
		return nil, fmt.Errorf("list public channels: %w", err)
	}
	configuredGroups, err := s.groupRepo.ListActive(ctx)
	if err != nil {
		return nil, fmt.Errorf("list public groups: %w", err)
	}

	monitorRuntime := runtime.Monitor
	monitorItems := []PublicTransitMonitor{}
	if monitorRuntime.ActiveProbesAllowed() && s.monitorService != nil {
		monitors, monErr := s.monitorService.ListUserView(ctx)
		if monErr != nil {
			return nil, fmt.Errorf("list public monitors: %w", monErr)
		}
		publicNames := make(map[string]bool)
		for _, group := range configuredGroups {
			if group.Status == StatusActive && !group.IsExclusive && publicTransitLabel(group.Name) {
				publicNames[group.Name] = true
			}
		}
		visible := make([]*UserMonitorView, 0, len(monitors))
		for _, item := range monitors {
			if item != nil && !isAdminOnlyPublicMonitor(item.Name, item.GroupName) && (item.GroupName == "" || publicNames[item.GroupName]) {
				visible = append(visible, item)
			}
		}
		monitorDetails, detErr := s.publicMonitorDetails(ctx, visible)
		if detErr != nil {
			return nil, fmt.Errorf("load public monitor details: %w", detErr)
		}
		monitorItems = buildPublicTransitMonitors(visible, monitorDetails)
	}

	now := time.Now().UTC().Format(time.RFC3339)
	cacheUsageByGroupID, err := s.publicGroupCacheUsage(ctx)
	if err != nil {
		return nil, fmt.Errorf("load public group cache usage: %w", err)
	}

	groups := buildPublicTransitGroups(configuredGroups, channels, cacheUsageByGroupID, publicPricingService(s.channelService))
	completeness := buildPublicTransitCompleteness(groups, monitorItems)

	station := PublicTransitStation{
		Name:        publicTransitStationName(publicSettings.SiteName),
		HomepageURL: absoluteURL(baseURL, "/home"),
		SystemType:  PublicTransitSystem,
	}
	endpoints := PublicTransitEndpoints{
		DiscoveryURL:  absoluteURL(baseURL, PublicTransitWellKnownPath),
		SnapshotURL:   absoluteURL(baseURL, PublicTransitSnapshotPath),
		SnapshotV2URL: absoluteURL(baseURL, PublicTransitPassiveSnapshotPath),
	}
	if runtime.PageEnabled {
		station.PriceURL = absoluteURL(baseURL, PublicTransitPagePath)
		station.MonitorURL = absoluteURL(baseURL, PublicTransitPagePath+"?view=monitoring")
		endpoints.PublicPageURL = absoluteURL(baseURL, PublicTransitPagePath)
	}

	return &PublicTransitSnapshot{
		SchemaVersion:  PublicTransitSchemaVersion,
		System:         PublicTransitSystem,
		GeneratedAt:    now,
		MonitoringMode: monitorRuntime.Mode,
		Station:        station,
		Billing: PublicTransitBilling{
			Currency:                 "CNY",
			CreditCurrency:           "USD",
			RechargeRatio:            fmt.Sprintf("1 CNY = %.8g USD balance", paymentCfg.BalanceRechargeMultiplier),
			RechargeMultiplier:       paymentCfg.BalanceRechargeMultiplier,
			RechargeMultiplierUnit:   "USD balance per 1 CNY",
			MinimumTopUp:             paymentCfg.MinAmount,
			ModelBasisPrice:          "USD per token/request from Sub2API channel pricing with LiteLLM fallback where configured",
			ModelPriceUnit:           "USD",
			StandardizedPriceVersion: PublicTransitSchemaVersion,
		},
		Groups:     groups,
		Monitoring: monitorItems,
		Cache: PublicTransitCacheDisclosure{
			Supported: hasCachePricing(groups),
			WriteUnit: "USD per token",
			ReadUnit:  "USD per token",
		},
		Disclosure: PublicTransitSourceDisclosure{Note: "Public pricing and availability aggregates only."},
		Limits: PublicTransitLimits{
			DynamicRateLimit: "see group RPM and station policy",
		},
		Completeness: completeness,
		Endpoints:    endpoints,
	}, nil
}

// ============================================================================
// 主动监控明细转换与完整度评估
// ============================================================================

func (s *PublicTransitService) publicMonitorDetails(ctx context.Context, views []*UserMonitorView) (map[int64]*UserMonitorDetail, error) {
	out := make(map[int64]*UserMonitorDetail, len(views))
	for _, v := range views {
		if v == nil || v.ID <= 0 {
			continue
		}
		detail, err := s.monitorService.GetUserDetail(ctx, v.ID)
		if err != nil {
			return nil, err
		}
		out[v.ID] = detail
	}
	return out, nil
}

func buildPublicTransitMonitors(views []*UserMonitorView, details map[int64]*UserMonitorDetail) []PublicTransitMonitor {
	out := make([]PublicTransitMonitor, 0, len(views))
	for _, v := range views {
		if v == nil || !publicTransitLabel(v.Provider) || !publicTransitLabel(v.PrimaryModel) || (v.GroupName != "" && !publicTransitLabel(v.GroupName)) {
			continue
		}
		extras := make([]PublicTransitExtraModelStatus, 0, len(v.ExtraModels))
		for _, e := range v.ExtraModels {
			if !publicTransitLabel(e.Model) {
				continue
			}
			extras = append(extras, PublicTransitExtraModelStatus(e))
		}
		models := buildPublicTransitMonitorModels(details[v.ID])
		timeline := buildPublicTransitMonitorTimeline(v.Timeline)
		item := PublicTransitMonitor{
			Name:                v.PrimaryModel,
			Provider:            v.Provider,
			GroupName:           v.GroupName,
			PrimaryModel:        v.PrimaryModel,
			PrimaryStatus:       v.PrimaryStatus,
			Availability7d:      v.Availability7d,
			LatestLatencyMs:     v.PrimaryLatencyMs,
			LatestPingLatencyMs: v.PrimaryPingLatencyMs,
			ExtraModels:         extras,
			Models:              models,
			Timeline:            timeline,
		}
		for _, m := range models {
			if m.Model != v.PrimaryModel {
				continue
			}
			item.Availability7d = m.Availability7d
			item.Availability15d = m.Availability15d
			item.Availability30d = m.Availability30d
			item.AvgLatency7dMs = m.AvgLatency7dMs
			break
		}
		if len(v.Timeline) > 0 {
			item.LastCheckedAt = v.Timeline[0].CheckedAt.UTC().Format(time.RFC3339)
		}
		out = append(out, item)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Provider == out[j].Provider {
			return strings.ToLower(out[i].PrimaryModel) < strings.ToLower(out[j].PrimaryModel)
		}
		return out[i].Provider < out[j].Provider
	})
	return out
}

func buildPublicTransitMonitorModels(detail *UserMonitorDetail) []PublicTransitMonitorModel {
	if detail == nil {
		return []PublicTransitMonitorModel{}
	}
	out := make([]PublicTransitMonitorModel, 0, len(detail.Models))
	for _, m := range detail.Models {
		if !publicTransitLabel(m.Model) {
			continue
		}
		out = append(out, PublicTransitMonitorModel(m))
	}
	return out
}

func buildPublicTransitMonitorTimeline(src []UserMonitorTimelinePoint) []PublicTransitMonitorTimeline {
	out := make([]PublicTransitMonitorTimeline, 0, len(src))
	for _, point := range src {
		out = append(out, PublicTransitMonitorTimeline{
			Status:        point.Status,
			LatencyMs:     point.LatencyMs,
			PingLatencyMs: point.PingLatencyMs,
			CheckedAt:     point.CheckedAt.UTC().Format(time.RFC3339),
		})
	}
	return out
}

func buildPublicTransitCompleteness(groups []PublicTransitGroup, monitors []PublicTransitMonitor) PublicTransitCompleteness {
	c := PublicTransitCompleteness{
		HasRechargeRatio:    true,
		HasSourceDisclosure: false,
		HasMonitoring:       len(monitors) > 0,
	}
	for _, g := range groups {
		if g.RateMultiplier > 0 {
			c.HasGroupMultipliers = true
		}
		for _, m := range g.Models {
			if m.Price != nil {
				c.HasModelPricing = true
				break
			}
		}
	}
	if !c.HasGroupMultipliers {
		c.Warnings = append(c.Warnings, "no public non-exclusive group multiplier found")
	}
	if !c.HasModelPricing {
		c.Warnings = append(c.Warnings, "no public model pricing found")
	}
	if !c.HasMonitoring {
		c.Warnings = append(c.Warnings, "no enabled channel monitor found")
	}
	return c
}

func hasCachePricing(groups []PublicTransitGroup) bool {
	for _, g := range groups {
		for _, m := range g.Models {
			if m.Price != nil && (m.Price.CacheReadUSDPerToken != nil || m.Price.CacheWriteUSDPerToken != nil) {
				return true
			}
			for _, iv := range m.Intervals {
				if iv.CacheReadUSDPerToken != nil || iv.CacheWriteUSDPerToken != nil {
					return true
				}
			}
		}
	}
	return false
}

func absoluteURL(baseURL, path string) string {
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if baseURL == "" {
		return path
	}
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	return baseURL + path
}
