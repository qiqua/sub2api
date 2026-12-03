import { apiClient } from '../client'

export const importPlatforms = {
  openai: 'OpenAI', anthropic: 'Anthropic', gemini: 'Gemini', antigravity: 'Antigravity', grok: 'Grok'
} as const
export type ImportPlatform = keyof typeof importPlatforms

export interface OAuthImportPolicy {
  enabled: boolean
  group_ids: number[]
  concurrency: number | null
  priority: number | null
  load_factor: number | null
  rate_multiplier: number | null
  model_ids: string[]
  json_auto_schedule: boolean
  two_fa_auto_schedule: boolean
  bps_enabled: boolean
  bps_all_models: boolean
  bps_model_ids: string[]
  bps_image: boolean
  bps_search: boolean
}

export interface CompletedImport {
  session_id: string
  state: string
  code: string
  name: string
  proxy_id?: number
}

export interface CompletedImportResult {
  account_id: number
  created: boolean
  schedulable: boolean
  pause_reason?: string
}

const base = '/admin/oauth-import-config'
export async function getPolicy(platform: ImportPlatform) {
  const { data } = await apiClient.get<OAuthImportPolicy>(`${base}/${platform}`)
  return data
}

export async function patchPolicy(platform: ImportPlatform, patch: Partial<OAuthImportPolicy>) {
  const { data } = await apiClient.patch<OAuthImportPolicy>(`${base}/${platform}`, patch)
  return data
}

export async function completeOpenAIImport(input: CompletedImport) {
  const { data } = await apiClient.post<CompletedImportResult>(`${base}/completed/openai`, input)
  return data
}
