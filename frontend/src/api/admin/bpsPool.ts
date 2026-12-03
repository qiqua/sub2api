import { apiClient } from '../client'
import type { PaginatedResponse } from '@/types'

export interface BPSPoolConfig {
  mode: 'fixed' | 'lease' | 'per_request'
  proxy_ids: number[]
  lease_seconds: number
}

export interface BPSPoolMember {
  proxy_id: number
  name: string
  status: string
  inflight: number
  checked_at?: string
  expires_at?: string
}

export interface BPSPoolView {
  config: BPSPoolConfig | null
  members: BPSPoolMember[]
}

export interface BPSProxyOption {
  id: number
  name: string
}

const path = (accountId: number) => `/admin/accounts/${accountId}/bps-pool`

export const bpsPoolAPI = {
  async get(accountId: number) {
    const { data } = await apiClient.get<BPSPoolView>(path(accountId))
    return data
  },
  async options(accountId: number, page: number, search: string) {
    const { data } = await apiClient.get<PaginatedResponse<BPSProxyOption>>(`${path(accountId)}/options`, {
      params: { page, page_size: 50, search },
    })
    return data
  },
  async save(accountId: number, config: BPSPoolConfig) {
    const { data } = await apiClient.put<BPSPoolView>(path(accountId), config)
    return data
  },
  async remove(accountId: number) {
    await apiClient.delete(path(accountId))
  },
  async probe(accountId: number, proxyId: number) {
    const { data } = await apiClient.post<BPSPoolView>(`${path(accountId)}/probe/${proxyId}`)
    return data
  },
}
