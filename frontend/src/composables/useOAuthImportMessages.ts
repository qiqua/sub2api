import { useI18n } from 'vue-i18n'

export function useOAuthImportMessages() {
  const { t, te } = useI18n()
  const pauseReason = (reason: string) => te(`admin.oauthImport.pauseReasons.${reason}`) ? t(`admin.oauthImport.pauseReasons.${reason}`) : reason
  return { t, pauseReason }
}
