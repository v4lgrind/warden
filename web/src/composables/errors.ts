import { useI18n } from 'vue-i18n'
import { ApiError } from '@/api/client'

/** Translates an API error code into a sentence, with a generic fallback. */
export function useErrorText() {
  const { t, te } = useI18n()
  return (e: unknown): string => {
    const code = e instanceof ApiError ? e.code : 'internal'
    return te(`errors.${code}`) ? t(`errors.${code}`) : t('errors.internal')
  }
}
