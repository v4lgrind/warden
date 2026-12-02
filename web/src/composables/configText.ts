import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import fr from '@/i18n/config/fr.json'
import en from '@/i18n/config/en.json'

interface Entry {
  label: string
  help: string
  values?: Record<string, string>
}
interface Texts {
  props: Record<string, Entry>
  paper: Record<string, Entry>
  categories: Record<string, string>
}
const TEXTS: Record<string, Texts> = { fr, en }

export type ConfigKind = 'props' | 'paper'

/**
 * Labels for configuration keys. They live in flat files (i18n/config/*.json)
 * because keys such as "rcon.port" or "bukkit.yml:spawn-limits.monsters"
 * contain the dots vue-i18n would read as paths. Unknown keys show as-is.
 */
export function useConfigText() {
  const { locale } = useI18n()
  const texts = computed(() => TEXTS[locale.value] ?? TEXTS.en!)
  const entry = (kind: ConfigKind, key: string) => texts.value[kind][key]
  return {
    label: (kind: ConfigKind, key: string) => entry(kind, key)?.label ?? key,
    help: (kind: ConfigKind, key: string) => entry(kind, key)?.help ?? '',
    value: (kind: ConfigKind, key: string, v: string) => entry(kind, key)?.values?.[v] ?? v,
    category: (c: string) => texts.value.categories[c] ?? c,
  }
}
