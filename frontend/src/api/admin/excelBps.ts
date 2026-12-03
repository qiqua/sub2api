import { apiClient } from '../client'

export interface ExcelBpsSettings {
  enabled: boolean
  auto_disable_403: boolean
  auto_move_on_403: boolean
  recovery_probe: boolean
  recovery_group_id: number
}

export interface ExcelBpsStatus {
  state: string
  ready: boolean
  reason: string
  history: { event: string; at: string }[]
  configured: boolean
  probe_allowed?: boolean
  authorize_allowed?: boolean
  preparation?: { plan_id?: number; awaiting_callback?: boolean }
}

const settingsPath = '/admin/excel-bps/settings'
const accountPath = (id: number) => `/admin/accounts/${id}/excel-bps`
export const excelBpsAPI = {
  async settings() { return (await apiClient.get<ExcelBpsSettings>(settingsPath)).data },
  async saveSettings(settings: ExcelBpsSettings) { return (await apiClient.put<ExcelBpsSettings>(settingsPath, settings)).data },
  async status(id: number) { return (await apiClient.get<ExcelBpsStatus>(accountPath(id))).data },
  async authorize(id: number) { return (await apiClient.post<{ url: string }>(`${accountPath(id)}/authorize`, { consent: true })).data },
  async complete(id: number, callback: { state: string; code: string }) { await apiClient.post(`${accountPath(id)}/complete`, callback) },
  async probe(id: number) { await apiClient.post(`${accountPath(id)}/probe`) },
  async revoke(id: number) { await apiClient.post(`${accountPath(id)}/revoke`) },
}

export function readExcelBpsCallback(input: string): { state: string; code: string } | null {
  try {
    const url = new URL(input.trim())
    const state = url.searchParams.getAll('state')
    const code = url.searchParams.getAll('code')
    if (!['https:', 'http:'].includes(url.protocol) || url.searchParams.has('error') || state.length !== 1 || code.length !== 1 || !state[0].trim() || !code[0].trim()) return null
    return { state: state[0], code: code[0] }
  } catch { return null }
}
