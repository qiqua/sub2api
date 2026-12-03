import type { Account } from '@/types'

export const excelBpsFlags = {
  openai_excel_bps: 'enabled',
  openai_excel_bps_all_models: 'allModels',
  openai_excel_bps_image: 'image',
  openai_excel_bps_search: 'search',
  openai_excel_bps_web_search_auto: 'autoSearch',
  openai_excel_bps_ignore_encrypted_content: 'ignoreEncrypted',
  openai_excel_bps_auto_disable_403: 'autoDisable',
  openai_excel_bps_auto_move_on_403: 'autoMove',
  openai_excel_bps_recovery_probe: 'recoveryProbe',
} as const

export type ExcelBpsFlag = keyof typeof excelBpsFlags
export type ExcelBpsPatch = Partial<Record<ExcelBpsFlag, boolean>> & {
  openai_excel_bps_models?: string[]
  openai_excel_bps_recovery_group_id?: number
  openai_excel_bps_403_target_group_id?: number
  openai_excel_bps_403_recovery_interval_minutes?: number
}

export function isExcelBpsEligible(account: Pick<Account, 'platform' | 'type' | 'parent_account_id' | 'credentials'>) {
  if (account.platform !== 'openai' || account.type !== 'oauth' || account.parent_account_id != null) return false
  const creds = account.credentials ?? {}
  if (String(creds.plan_type ?? '').trim().toLowerCase() === 'free') return false
  return [creds.auth_mode, creds.openai_auth_mode].every(mode =>
    !['agentidentity', 'personalaccesstoken'].includes(String(mode ?? '').trim().toLowerCase().replace(/_/g, ''))
  )
}
