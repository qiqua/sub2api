/**
 * [INPUT]: 依赖 @/api/publicTransit 与 @/api/channelMonitor 类型契约
 * [OUTPUT]: 导出公开资料披露页的价格/倍率/缓存统计格式化、全平台标签着色与探针视图转换纯函数
 * [POS]: views/public 的纯函数格式化与协议转换层，被 PublicTransitView 调用并支持独立单测
 * [PROTOCOL]: Update this header on change, then check GEMINI.md
 */
import type {
  PublicTransitCacheUsageWindow,
  PublicTransitGroup,
  PublicTransitModel,
  PublicTransitMonitor
} from '@/api/publicTransit'
import type { MonitorStatus, Provider, UserMonitorDetail, UserMonitorView } from '@/api/channelMonitor'

export function formatPrice(value?: number) {
  if (value == null || !Number.isFinite(value)) return '-'
  const abs = Math.abs(value)
  const fractionDigits = abs > 0 && abs < 0.000001 ? 10 : 8
  const normalized = value.toFixed(fractionDigits).replace(/\.?0+$/, '')
  return `$${normalized}`
}

export function formatCompactUsd(value: number) {
  const abs = Math.abs(value)
  const fractionDigits = abs >= 100 ? 2 : abs >= 1 ? 4 : 6
  const normalized = value.toFixed(fractionDigits).replace(/\.?0+$/, '')
  return `$${normalized}`
}

export function formatTokenPrice(value?: number) {
  if (value == null || !Number.isFinite(value)) return '-'
  return formatCompactUsd(value * 1_000_000)
}

export function formatModelTokenPrice(model: PublicTransitModel, value?: number) {
  if (model.billing_mode === 'per_request') return '-'
  return formatTokenPrice(value)
}

export function platformLabel(platform: string) {
  switch (platform) {
    case 'anthropic':
      return 'Anthropic'
    case 'openai':
      return 'OpenAI'
    case 'gemini':
      return 'Gemini'
    case 'antigravity':
      return 'Antigravity'
    case 'grok':
      return 'Grok'
    case 'deepseek':
      return 'DeepSeek'
    case 'kimi':
      return 'Kimi'
    case 'zhipu':
      return 'Zhipu GLM'
    case 'minimax':
      return 'MiniMax'
    case 'qwen':
      return 'Qwen'
    case 'opencode_go':
      return 'OpenCode Go'
    case 'ollama_cloud':
      return 'Ollama Cloud'
    case 'typesafe':
      return 'TypeSafe'
    case 'composite':
      return 'Composite'
    default:
      return platform
  }
}

export function platformIconShellClass(platform: string) {
  switch (platform) {
    case 'anthropic':
      return 'bg-orange-50 text-orange-600 ring-1 ring-orange-100 dark:bg-orange-950/30 dark:text-orange-300 dark:ring-orange-900/50'
    case 'openai':
      return 'bg-emerald-50 text-emerald-600 ring-1 ring-emerald-100 dark:bg-emerald-950/30 dark:text-emerald-300 dark:ring-emerald-900/50'
    case 'gemini':
    case 'deepseek':
      return 'bg-sky-50 text-sky-600 ring-1 ring-sky-100 dark:bg-sky-950/30 dark:text-sky-300 dark:ring-sky-900/50'
    case 'antigravity':
    case 'qwen':
    case 'composite':
      return 'bg-purple-50 text-purple-600 ring-1 ring-purple-100 dark:bg-purple-950/30 dark:text-purple-300 dark:ring-purple-900/50'
    case 'kimi':
    case 'zhipu':
    case 'ollama_cloud':
      return 'bg-indigo-50 text-indigo-600 ring-1 ring-indigo-100 dark:bg-indigo-950/30 dark:text-indigo-300 dark:ring-indigo-900/50'
    case 'minimax':
    case 'typesafe':
      return 'bg-amber-50 text-amber-600 ring-1 ring-amber-100 dark:bg-amber-950/30 dark:text-amber-300 dark:ring-amber-900/50'
    case 'grok':
    case 'opencode_go':
      return 'bg-slate-100 text-slate-700 ring-1 ring-slate-200 dark:bg-slate-800 dark:text-slate-200 dark:ring-slate-700'
    default:
      return 'bg-gray-100 text-gray-600 ring-1 ring-gray-200 dark:bg-dark-800 dark:text-dark-300 dark:ring-dark-700'
  }
}

export function platformTextClass(platform: string) {
  switch (platform) {
    case 'anthropic':
      return 'text-orange-600 dark:text-orange-300'
    case 'openai':
      return 'text-emerald-600 dark:text-emerald-300'
    case 'gemini':
    case 'deepseek':
      return 'text-sky-600 dark:text-sky-300'
    case 'antigravity':
    case 'qwen':
    case 'composite':
      return 'text-purple-600 dark:text-purple-300'
    case 'kimi':
    case 'zhipu':
    case 'ollama_cloud':
      return 'text-indigo-600 dark:text-indigo-300'
    case 'minimax':
    case 'typesafe':
      return 'text-amber-600 dark:text-amber-300'
    case 'grok':
    case 'opencode_go':
      return 'text-slate-600 dark:text-slate-300'
    default:
      return 'text-gray-500 dark:text-dark-400'
  }
}

export function formatPercent(value: number) {
  return `${value.toFixed(1)}%`
}

export function formatMultiplier(value: number) {
  if (!Number.isFinite(value)) return '-'
  const normalized = Number.isInteger(value) ? value.toFixed(0) : value.toFixed(3).replace(/\.?0+$/, '')
  return `${normalized}x`
}

export function multiplierBadgeClass(value: number) {
  if (!Number.isFinite(value)) {
    return 'bg-gray-100 text-gray-500 ring-gray-200 dark:bg-dark-800 dark:text-dark-300 dark:ring-dark-700'
  }
  if (value <= 0.25) {
    return 'bg-emerald-50 text-emerald-700 ring-emerald-200 dark:bg-emerald-950/40 dark:text-emerald-300 dark:ring-emerald-900/60'
  }
  if (value < 1) {
    return 'bg-teal-50 text-teal-700 ring-teal-200 dark:bg-teal-950/40 dark:text-teal-300 dark:ring-teal-900/60'
  }
  if (value === 1) {
    return 'bg-slate-50 text-slate-700 ring-slate-200 dark:bg-dark-800 dark:text-dark-200 dark:ring-dark-700'
  }
  if (value <= 2) {
    return 'bg-amber-50 text-amber-700 ring-amber-200 dark:bg-amber-950/40 dark:text-amber-300 dark:ring-amber-900/60'
  }
  return 'bg-rose-50 text-rose-700 ring-rose-200 dark:bg-rose-950/40 dark:text-rose-300 dark:ring-rose-900/60'
}

export function formatTokenCompact(value?: number) {
  const safe = value != null && Number.isFinite(value) ? value : 0
  if (safe >= 1_000_000_000) return `${(safe / 1_000_000_000).toFixed(1)}B`
  if (safe >= 1_000_000) return `${(safe / 1_000_000).toFixed(1)}M`
  if (safe >= 1_000) return `${(safe / 1_000).toFixed(1)}K`
  return String(safe)
}

export function cacheUsageRow(usage?: PublicTransitCacheUsageWindow) {
  return {
    rate: formatPercent(usage?.cache_hit_rate ?? 0),
    read: formatTokenCompact(usage?.cache_read_tokens),
    create: formatTokenCompact(usage?.cache_creation_tokens)
  }
}

export function totalCacheUsageRow(group: PublicTransitGroup) {
  return cacheUsageRow(group.cache_usage?.total)
}

export function cacheUsageBadgeClass(group: PublicTransitGroup) {
  const usage = group.cache_usage?.total
  const rate = usage?.cache_hit_rate ?? 0
  const hasCacheTokens = (usage?.cache_read_tokens ?? 0) > 0 || (usage?.cache_creation_tokens ?? 0) > 0
  if (!hasCacheTokens && rate <= 0) {
    return 'bg-gray-50 text-gray-500 ring-gray-100 dark:bg-dark-900 dark:text-dark-300 dark:ring-dark-800'
  }
  if (rate >= 80) {
    return 'bg-emerald-50 text-emerald-700 ring-emerald-200 dark:bg-emerald-950/35 dark:text-emerald-300 dark:ring-emerald-900/60'
  }
  if (rate >= 50) {
    return 'bg-sky-50 text-sky-700 ring-sky-200 dark:bg-sky-950/35 dark:text-sky-300 dark:ring-sky-900/60'
  }
  if (rate > 0) {
    return 'bg-amber-50 text-amber-700 ring-amber-200 dark:bg-amber-950/35 dark:text-amber-300 dark:ring-amber-900/60'
  }
  return 'bg-rose-50 text-rose-700 ring-rose-200 dark:bg-rose-950/35 dark:text-rose-300 dark:ring-rose-900/60'
}

export function formatDate(value: string) {
  if (!value) return '-'
  const parsed = new Date(value)
  if (Number.isNaN(parsed.getTime())) return value
  return new Intl.DateTimeFormat(undefined, {
    year: 'numeric',
    month: '2-digit',
    day: '2-digit',
    hour: '2-digit',
    minute: '2-digit'
  }).format(parsed)
}

export function normalizeStatus(status: string): MonitorStatus {
  if (status === 'operational' || status === 'degraded' || status === 'failed' || status === 'error') {
    return status
  }
  return 'error'
}

export function normalizeProvider(provider: string): Provider {
  if (provider === 'anthropic' || provider === 'gemini') return provider
  return 'openai'
}

export function publicMonitorToUserView(item: PublicTransitMonitor, id: number): UserMonitorView {
  return {
    id,
    name: item.name,
    provider: normalizeProvider(item.provider),
    group_name: item.group_name || '',
    primary_model: item.primary_model,
    primary_status: normalizeStatus(item.primary_status),
    primary_latency_ms: item.latest_latency_ms ?? null,
    primary_ping_latency_ms: item.latest_ping_latency_ms ?? null,
    availability_7d: item.availability_7d,
    extra_models: (item.extra_models || []).map((m) => ({
      model: m.model,
      status: normalizeStatus(m.status),
      latency_ms: m.latency_ms ?? null
    })),
    timeline: (item.timeline || []).map((point) => ({
      status: normalizeStatus(point.status),
      latency_ms: point.latency_ms ?? null,
      ping_latency_ms: point.ping_latency_ms ?? null,
      checked_at: point.checked_at
    }))
  }
}

export function publicMonitorToUserDetail(item: PublicTransitMonitor, id: number): UserMonitorDetail {
  const models = item.models?.length
    ? item.models
    : [
        {
          model: item.primary_model,
          latest_status: item.primary_status,
          latest_latency_ms: item.latest_latency_ms,
          availability_7d: item.availability_7d,
          availability_15d: item.availability_15d,
          availability_30d: item.availability_30d,
          avg_latency_7d_ms: item.avg_latency_7d_ms
        }
      ]
  return {
    id,
    name: item.name,
    provider: normalizeProvider(item.provider),
    group_name: item.group_name || '',
    models: models.map((m) => ({
      model: m.model,
      latest_status: normalizeStatus(m.latest_status),
      latest_latency_ms: m.latest_latency_ms ?? null,
      availability_7d: m.availability_7d,
      availability_15d: m.availability_15d,
      availability_30d: m.availability_30d,
      avg_latency_7d_ms: m.avg_latency_7d_ms ?? null
    }))
  }
}
