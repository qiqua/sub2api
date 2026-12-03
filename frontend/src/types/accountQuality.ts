import type { QualityBPSPolicy } from '@/api/admin/qualityBPSPolicy'

export interface AccountQualityConfig {
  quiz_version: 'quiz-v1'
  action: 'observe' | 'model' | 'group' | 'pause' | 'enable_bps'
  failure_threshold: number
  pass_threshold: number
  auto_restore: boolean
  group_ids?: number[]
  selected_models?: string[]
  bps?: QualityBPSPolicy
}

export interface AccountQualityQuestion {
  id: string
  prompt: string
  output: string
  parsed: string
  verdict: string
  reason: string
  http_status: number
  truncated: boolean
}

export interface AccountQualityRun {
  id: number
  plan_id: number
  account_id: number
  plan_epoch: number
  account_epoch: number
  source: string
  requested_model: string
  resolved_model: string
  path: string
  quiz_version: string
  started_at: string
  finished_at: string | null
  verdict: string
  terminal_reason?: string
  questions: AccountQualityQuestion[] | null
}

export interface AccountQualityAction {
  id: number
  plan_id: number
  run_id: number
  account_id: number
  actor_id: number
  kind: string
  target: string
  operation: string
  reason: string
  source?: string
  conflict_fields?: string[]
  created_at: string
}

export interface AccountQualityHold {
  kind: string
  target: string
  plan_epoch: number
  account_epoch: number
  run_id: number
  conflict_reason?: string
}
