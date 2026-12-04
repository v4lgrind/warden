<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { ServerSummary } from '@/domain/server'

// "Fabric · 42 mods", "Paper · 12 plugins", "Modpack Cobblemon · 186 mods":
// the count is the one seen at the last start (nothing until then).
const props = defineProps<{ server: ServerSummary }>()
const { t } = useI18n()

const text = computed(() => {
  const m = props.server.mods
  if (!m) return ''
  const head = m.pack ? t('mods.summary.pack', { name: m.pack.name }) : t(`type.${m.loader}`)
  if (m.count === null) return m.pack ? head : ''
  const unit = m.loader === 'paper' && !m.pack ? 'mods.summary.plugins' : 'mods.summary.mods'
  return `${head} · ${t(unit, { n: m.count }, m.count)}`
})
</script>

<template>
  <p v-if="text" class="mods-summary" data-test="mods-summary">{{ text }}</p>
</template>

<style scoped>
.mods-summary {
  color: var(--ink-2);
  font-size: var(--fs-sm);
  font-weight: 700;
}
</style>
