import { apiClient } from '../client'

export interface OAuth429Config {
  revision: number
  enabled: boolean
  min_samples: number
  error_percent: number
  rate_limit_percent: number
  limit_concurrency: boolean
  target_concurrency: number
  limit_models: boolean
  allowed_models: string[] | null
  remove_groups: boolean
  group_ids: number[] | null
}

export interface OAuth429Run {
  http_status?: number
  verdict: string
  started_at: string
  finished_at?: string
  retry_at?: string
}

export interface OAuth429ActionValues {
  concurrency?: number
  model_mapping?: Record<string, string>
  compact_model_mapping?: Record<string, string>
  schedulable?: boolean
  passthrough?: boolean
  passthrough_model_filter?: boolean
  group_ids?: number[]
}

export interface OAuth429HistoryItem {
  account_id: number
  account_epoch: number
  revision: number
  trigger_id: string
  model: string
  endpoint: string
  state: string
  reason?: string
  triggered_at: string
  window_start: string
  sample_count: number
  error_count: number
  limited_count: number
  runs: OAuth429Run[]
  actual_actions?: {
    before: OAuth429ActionValues
    after: OAuth429ActionValues
    selected_group_ids?: number[]
  }
}

const base = '/admin/oauth-429'

export const oauth429API = {
  async getConfig() {
    return (await apiClient.get<OAuth429Config>(`${base}/config`)).data
  },
  async saveConfig(config: OAuth429Config) {
    return (await apiClient.put<OAuth429Config>(`${base}/config`, config)).data
  },
  async history(limit: number, offset: number) {
    const { data } = await apiClient.get<{ items: OAuth429HistoryItem[] }>(`${base}/history`, { params: { limit, offset } })
    return data.items
  },
}
