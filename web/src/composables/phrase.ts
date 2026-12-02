import { useI18n } from 'vue-i18n'
import type { Phrase } from '@/domain/server'
import { useFormat } from './format'

/** Turns a domain Phrase into a sentence in the current language. */
export function usePhrase() {
  const { t } = useI18n()
  const { number, relative } = useFormat()

  return (p: Phrase): string => {
    const params: Record<string, string | number> = { ...p.params }
    if (typeof params.tps === 'number') params.tps = number(params.tps)
    if (typeof params.since === 'string') params.since = relative(params.since)
    return t(p.key, params)
  }
}
