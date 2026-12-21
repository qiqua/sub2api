/**
 * [INPUT]: 依赖 ../client 的 apiClient 发起带鉴权的鹈鹕作品展廊请求
 * [OUTPUT]: 导出 pelicanShowcaseAPI（列表、HTML 源码读取、手动触发与自动采样间隔设置）
 * [POS]: api/admin 的鹈鹕基准测试展廊客户端，同时支持用户端脱敏查询与管理端全量查询
 * [PROTOCOL]: Update this header on change, then check GEMINI.md
 */
import { apiClient } from '../client'

export interface PelicanShowcaseItem {
  id: string
  model: string
  title: string
  created_at: string
  duration_ms: number
  first_token_ms: number
  status: string
  group_id: number
  group_name: string
  account_id: number
  account_name: string
  account_plan: string
  account_iq: string
  html_file: string
  bytes: number
  render_url?: string
  html?: string
}

export interface PelicanShowcaseGroup {
  model: string
  items: PelicanShowcaseItem[]
}

export interface PelicanShowcaseListResponse {
  interval_minutes: number
  models: string[]
  next_model: string
  running: boolean
  running_model: string
  last_run_at: string
  last_model: string
  last_error: string
  total_count: number
  groups: PelicanShowcaseGroup[]
}

export interface PelicanTriggerResponse {
  accepted: boolean
  already_running: boolean
  model?: string
  running_model?: string
}

export interface PelicanSettingsResponse {
  interval_minutes: number
  updated_at: string
}

export const PELICAN_INTERVAL_OPTIONS = [
  { value: 30, labelKey: 'pelicanShowcase.intervals.m30' },
  { value: 60, labelKey: 'pelicanShowcase.intervals.h1' },
  { value: 120, labelKey: 'pelicanShowcase.intervals.h2' },
  { value: 360, labelKey: 'pelicanShowcase.intervals.h6' },
  { value: 10, labelKey: 'pelicanShowcase.intervals.m10' },
  { value: 0, labelKey: 'pelicanShowcase.intervals.paused' }
] as const

export async function listPelicanShowcase(params?: {
  per_model?: number
  include_html?: boolean
  asAdmin?: boolean
}): Promise<PelicanShowcaseListResponse> {
  const endpoint = params?.asAdmin ? '/admin/pelican-showcase' : '/pelican-showcase'
  const { data } = await apiClient.get<PelicanShowcaseListResponse>(endpoint, {
    params: {
      per_model: params?.per_model ?? 5,
      include_html: params?.include_html === false ? '0' : '1'
    }
  })
  return data
}

export async function getPelicanShowcaseHTML(
  id: string,
  asAdmin = false
): Promise<{ id: string; html: string }> {
  const prefix = asAdmin ? '/admin/pelican-showcase' : '/pelican-showcase'
  const { data } = await apiClient.get<{ id: string; html: string }>(
    `${prefix}/${encodeURIComponent(id)}/html`
  )
  return data
}

export async function triggerPelicanShowcase(model = ''): Promise<PelicanTriggerResponse> {
  const { data } = await apiClient.post<PelicanTriggerResponse>('/admin/pelican-showcase/trigger', {
    model
  })
  return data
}

export async function updatePelicanShowcaseSettings(
  intervalMinutes: number
): Promise<PelicanSettingsResponse> {
  const { data } = await apiClient.put<PelicanSettingsResponse>('/admin/pelican-showcase/settings', {
    interval_minutes: intervalMinutes
  })
  return data
}

export const pelicanShowcaseAPI = {
  list: listPelicanShowcase,
  getHTML: getPelicanShowcaseHTML,
  trigger: triggerPelicanShowcase,
  updateSettings: updatePelicanShowcaseSettings
}

export default pelicanShowcaseAPI
