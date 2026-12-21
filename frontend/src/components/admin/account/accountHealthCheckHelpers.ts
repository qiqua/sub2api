/**
 * [INPUT]: 依赖 @/api/admin/accounts 的巡检配置与筛选契约类型
 * [OUTPUT]: 导出 sanitizeInspectionFilters、inspectionFiltersEqual、normalizeInspectionSettings 及分类/动作/时间格式化纯函数
 * [POS]: components/admin/account 的后台账号巡检纯逻辑辅助模块，供 AccountHealthCheckModal 复用
 * [PROTOCOL]: Update this header on change, then check GEMINI.md
 */
import type {
  AccountHealthCheckFilters,
  AccountInspectionFilters,
  AccountInspectionSettings
} from '@/api/admin/accounts'

export function clampNumber(value: number, min: number, max: number, fallback: number): number {
  if (!Number.isFinite(value)) return fallback
  return Math.min(max, Math.max(min, Math.floor(value)))
}

export function sanitizeInspectionFilters(filters: AccountHealthCheckFilters = {}): AccountInspectionFilters {
  return {
    platform: filters.platform || '',
    type: filters.type || '',
    status: filters.status || '',
    group: filters.group || '',
    search: filters.search || '',
    privacy_mode: filters.privacy_mode || '',
    usage_window: filters.usage_window || '',
    plan_type: filters.plan_type || '',
    iq_status: filters.iq_status || ''
  }
}

export function hasActiveInspectionFilters(filters?: AccountInspectionFilters): boolean {
  if (!filters) return false
  return Boolean(
    filters.platform ||
      filters.type ||
      filters.status ||
      filters.group ||
      filters.search ||
      filters.privacy_mode ||
      filters.usage_window ||
      filters.plan_type ||
      filters.iq_status
  )
}

export function inspectionFiltersEqual(
  left: AccountInspectionFilters = {},
  right: AccountInspectionFilters = {}
): boolean {
  return (
    (left.platform || '') === (right.platform || '') &&
    (left.type || '') === (right.type || '') &&
    (left.status || '') === (right.status || '') &&
    (left.group || '') === (right.group || '') &&
    (left.search || '') === (right.search || '') &&
    (left.privacy_mode || '') === (right.privacy_mode || '') &&
    (left.usage_window || '') === (right.usage_window || '') &&
    (left.plan_type || '') === (right.plan_type || '') &&
    (left.iq_status || '') === (right.iq_status || '')
  )
}

export function normalizeInspectionSettings(form: AccountInspectionSettings): AccountInspectionSettings {
  return {
    ...form,
    filters: sanitizeInspectionFilters(form.filters || {}),
    model_id: String(form.model_id || '').trim(),
    low_resource_mode: Boolean(form.low_resource_mode),
    batch_limit: clampNumber(form.batch_limit, 1, form.low_resource_mode ? 50 : 500, 50),
    concurrency: clampNumber(form.concurrency, 1, form.low_resource_mode ? 1 : 5, 1),
    batch_sleep_seconds: clampNumber(form.batch_sleep_seconds, form.low_resource_mode ? 30 : 1, 3600, 30),
    recheck_after_hours: clampNumber(form.recheck_after_hours, 0, 2160, 168),
    max_accounts_per_run: clampNumber(form.max_accounts_per_run, 1, 100000, 1000),
    auto_pause_consecutive_errors: clampNumber(form.auto_pause_consecutive_errors, 1, 100, 3),
    include_unschedulable: Boolean(form.include_unschedulable),
    delete_auth_invalid: Boolean(form.delete_auth_invalid),
    delete_auth_invalid_min_consecutive: clampNumber(form.delete_auth_invalid_min_consecutive, 1, 20, 1),
    delete_auth_invalid_after_hours: clampNumber(form.delete_auth_invalid_after_hours, 0, 2160, 0),
    delete_quota_exhausted: Boolean(form.delete_quota_exhausted),
    delete_quota_exhausted_min_consecutive: clampNumber(form.delete_quota_exhausted_min_consecutive, 1, 20, 1),
    delete_quota_exhausted_after_hours: clampNumber(form.delete_quota_exhausted_after_hours, 0, 2160, 168),
    delete_payment_required: Boolean(form.delete_payment_required),
    delete_payment_required_min_consecutive: clampNumber(form.delete_payment_required_min_consecutive, 1, 20, 1),
    delete_payment_required_after_hours: clampNumber(form.delete_payment_required_after_hours, 0, 2160, 168),
    delete_other_failure: Boolean(form.delete_other_failure),
    delete_other_failure_min_consecutive: clampNumber(form.delete_other_failure_min_consecutive, 1, 20, 3),
    delete_other_failure_after_hours: clampNumber(form.delete_other_failure_after_hours, 0, 2160, 168),
    disable_quota_exhausted: Boolean(form.disable_quota_exhausted),
    restore_auto_disabled: Boolean(form.restore_auto_disabled),
    cursor: Number(form.cursor || 0)
  }
}

export function formatInspectionCategoryLabel(category: string, httpStatus?: number): string {
  if (category === 'auth_invalid' && httpStatus === 401) return '401'
  switch (category) {
    case 'available':
      return '正常'
    case 'rate_limited':
      return '限流'
    case 'quota_exhausted':
      return '额度不足'
    case 'auth_invalid':
      return '认证失效'
    case 'payment_required':
      return '402'
    case 'proxy_error':
      return '代理/网络'
    case 'model_error':
      return '模型错误'
    case 'upstream_error':
      return '上游错误'
    case 'config_error':
      return '配置缺失'
    case 'unknown_error':
      return '未知'
    default:
      return category || '-'
  }
}

export function formatInspectionActionLabel(action: string): string {
  switch (action) {
    case 'delete':
      return '已删除'
    case 'retain':
      return '已保留'
    case 'delete_pending':
      return '待删除'
    case 'disable':
      return '已关闭'
    case 'restore':
      return '已恢复'
    default:
      return action
  }
}

export function inspectionCategoryPillClass(category: string): string {
  const base = 'rounded-full px-2.5 py-1 text-xs font-semibold'
  if (category === 'available') return `${base} bg-emerald-100 text-emerald-700 dark:bg-emerald-900/30 dark:bg-emerald-200`
  if (category === 'quota_exhausted' || category === 'rate_limited') return `${base} bg-amber-100 text-amber-700 dark:bg-amber-900/30 dark:text-amber-200`
  if (category === 'auth_invalid') return `${base} bg-rose-100 text-rose-700 dark:bg-rose-900/30 dark:bg-rose-200`
  if (category === 'payment_required') return `${base} bg-orange-100 text-orange-700 dark:bg-orange-900/30 dark:bg-orange-200`
  return `${base} bg-gray-100 text-gray-600 dark:bg-dark-700 dark:text-gray-200`
}

export function inspectionLogLineClass(level: string): string {
  if (level === 'error') return 'text-rose-300'
  if (level === 'warn') return 'text-amber-300'
  return 'text-emerald-100'
}

export function formatInspectionTime(value?: string): string {
  if (!value) return '-'
  const d = new Date(value)
  return Number.isNaN(d.getTime()) ? value : d.toLocaleString()
}

export function formatInspectionClock(value?: string): string {
  if (!value) return '--:--:--'
  const d = new Date(value)
  return Number.isNaN(d.getTime()) ? value : d.toLocaleTimeString(undefined, { hour12: false })
}
