import { computed, ref, watch, type Ref } from 'vue'
import type { WardenSettings } from '@/api/wardenSettings'

/**
 * Local copy of some settings keys and the changes to send: a secret is
 * sent only when typed (or null when cleared).
 */
export function useSettingsDraft(settings: Ref<WardenSettings>, keys: string[], secrets: string[] = []) {
  const initial = () => Object.fromEntries(keys.map((k) => [k, secrets.includes(k) ? '' : (settings.value.values[k] as unknown)]))
  const draft = ref<Record<string, unknown>>(initial())
  watch(settings, () => (draft.value = initial()))
  const changes = computed(() => {
    const out: Record<string, unknown> = {}
    for (const k of keys) {
      const v = draft.value[k]
      if (secrets.includes(k)) {
        if (v !== '') out[k] = v
      } else if (v !== settings.value.values[k]) {
        out[k] = typeof v === 'string' ? v.trim() : v
      }
    }
    return out
  })
  return { draft, changes, reset: () => (draft.value = initial()) }
}
