import { useI18n } from 'vue-i18n'
import type { ServerSummary } from '@/domain/server'

/**
 * "Fabric 26.3 · 42 mods · port 25641", "Modpack Cobblemon 1.21.1 · 186 mods · port 25642":
 * the count is the one seen at the last start (left out until then, and for vanilla).
 */
export function useServerSubtitle() {
  const { t } = useI18n()
  return (s: ServerSummary): string => {
    const m = s.mods
    const head = m?.pack ? t('mods.summary.pack', { name: m.pack.name }) : t(`type.${s.type}`)
    const parts = [`${head} ${s.mcVersion}`]
    if (m && m.count !== null) {
      const unit = m.loader === 'paper' && !m.pack ? 'mods.summary.plugins' : 'mods.summary.mods'
      parts.push(t(unit, { n: m.count }, m.count))
    }
    parts.push(t('card.port', { port: s.port }))
    return parts.join(' · ')
  }
}
