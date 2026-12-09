import { useI18n } from 'vue-i18n'
import { ApiError } from '@/api/client'

/**
 * Translates a settings error: warden.yaml codes ("ports.range_invalid")
 * live under settings.errors, API codes under errors.
 */
export function useSettingsError() {
  const { t, te } = useI18n()
  const text = (code: string, env?: string) => {
    if (te(`settings.errors.${code}`)) return t(`settings.errors.${code}`, { env: env ?? '' })
    if (te(`errors.${code}`)) return t(`errors.${code}`)
    return t('errors.internal')
  }
  return {
    text,
    fromError: (e: unknown) => (e instanceof ApiError ? text(e.code) : t('errors.internal')),
  }
}
