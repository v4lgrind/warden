<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import type { ServerSummary } from '@/domain/server'
import { openVitals, type Vitals } from '@/api/vitals'
import { useFormat } from '@/composables/format'

// Live vitals of an online server, in the cards' voice: the players numeral,
// then the main thread, TPS, CPU and memory as spoken readouts.
const props = defineProps<{ server: ServerSummary }>()
const { t, locale } = useI18n()
const { number, gigabytes } = useFormat()
const live = ref<Vitals | null>(null)

// A tick above 40 ms (of the 50 ms budget) is when lag starts to show.
const TICK_WARN_MS = 40
const MEMORY_HIGH = 0.9

let close: (() => void) | undefined
onMounted(() => (close = openVitals(props.server.id, (v) => (live.value = v))))
onBeforeUnmount(() => close?.())

const players = computed(() => live.value?.players ?? props.server.players)
const memory = computed(() => {
  const v = live.value
  if (v && v.memUsedMb !== null && v.memLimitMb !== null) return { usedMb: v.memUsedMb, limitMb: v.memLimitMb }
  return props.server.memory
})
const memoryRatio = computed(() => (memory.value ? Math.min(1, memory.value.usedMb / memory.value.limitMb) : 0))

const na = computed(() => t('vitals.na'))
const tick = computed(() => {
  const v = live.value
  if (!v || v.tickAvgMs === null) return null
  const target = v.tickTargetMs ?? 50
  return { avg: v.tickAvgMs, target, p95: v.tickP95Ms, ratio: Math.min(1, v.tickAvgMs / target), warn: v.tickAvgMs > TICK_WARN_MS }
})
const cpu = computed(() => {
  const v = live.value
  if (!v || v.cpuCores === null) return na.value
  // An idle server rounds to "0 cores": say "less than 0.1" instead.
  if (v.cpuCores < 0.05) return t('vitals.cpu_idle', { total: v.onlineCpus })
  // French counts 0 to 1.9 in the singular; English only exactly 1.
  const singular = locale.value.startsWith('fr') ? v.cpuCores < 2 : v.cpuCores === 1
  return t('vitals.cpu_cores', { cores: number(v.cpuCores, 1), total: v.onlineCpus }, singular ? 1 : 2)
})
</script>

<template>
  <section class="vitals" data-test="vitals" aria-labelledby="vitals-title">
    <h2 id="vitals-title" class="visually-hidden">{{ $t('vitals.title') }}</h2>
    <div v-if="players" class="who">
      <p class="players">
        <span class="big">{{ players.online }}</span>
        <span>{{ $t('card.players', { max: players.max }, players.online) }}</span>
      </p>
      <p v-if="players.names?.length" class="meta names" data-test="player-names">
        <template v-for="(n, i) in players.names" :key="n"
          ><RouterLink :to="{ path: `/servers/${server.id}/players`, query: { player: n } }" data-test="player-link">{{ n }}</RouterLink
          ><span v-if="i < players.names.length - 1">, </span></template
        >
      </p>
    </div>

    <div class="readouts">
      <div class="readout" :class="{ warn: tick?.warn }" data-test="vital-tick">
        <p class="label">{{ $t('vitals.tick') }}</p>
        <template v-if="tick">
          <p class="value">{{ $t('vitals.tick_value', { avg: number(tick.avg, 1), target: number(tick.target, 0) }) }}</p>
          <div class="meter" aria-hidden="true"><i :style="{ width: `${tick.ratio * 100}%` }" /></div>
          <p v-if="tick.p95 !== null" class="meta">{{ $t('vitals.tick_p95', { v: number(tick.p95, 1) }) }}</p>
        </template>
        <p v-else class="value na">{{ na }}</p>
      </div>
      <div class="readout" data-test="vital-tps">
        <p class="label">{{ $t('vitals.tps') }}</p>
        <p class="value" :class="{ na: live?.tps == null }">{{ live?.tps == null ? na : number(live.tps, 1) }}</p>
      </div>
      <div class="readout" data-test="vital-cpu">
        <p class="label">{{ $t('vitals.cpu_label') }}</p>
        <p class="value" :class="{ na: live?.cpuCores == null }">{{ cpu }}</p>
      </div>
      <div class="readout">
        <p class="label">{{ $t('vitals.memory_label') }}</p>
        <template v-if="memory">
          <p class="value" data-test="memory">
            {{ $t('vitals.memory_value', { used: gigabytes(memory.usedMb), limit: gigabytes(memory.limitMb) }) }}
          </p>
          <div
            class="meter"
            :class="{ high: memoryRatio >= MEMORY_HIGH }"
            role="meter"
            :aria-label="$t('card.memory_label')"
            :aria-valuenow="memory.usedMb"
            aria-valuemin="0"
            :aria-valuemax="memory.limitMb"
          >
            <i :style="{ width: `${memoryRatio * 100}%` }" />
          </div>
        </template>
        <p v-else class="value na">{{ na }}</p>
      </div>
    </div>
  </section>
</template>

<style scoped>
.vitals {
  display: grid;
  grid-template-columns: auto 1fr;
  align-items: start;
  gap: var(--s-8);
  padding: var(--s-6) var(--s-8);
  border-radius: var(--r-card);
  background: var(--surface);
  box-shadow: var(--shadow-card);
}
.who {
  display: flex;
  flex-direction: column;
  gap: var(--s-2);
  max-width: 220px;
}
.players {
  display: flex;
  align-items: baseline;
  gap: var(--s-2);
  color: var(--ink-2);
  font-weight: 600;
}
.big {
  color: var(--ink);
  font-size: var(--fs-num);
  font-weight: 800;
  line-height: 1;
  letter-spacing: -0.02em;
}
.readouts {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(150px, 1fr));
  gap: var(--s-6);
}
.readout {
  display: flex;
  flex-direction: column;
  gap: var(--s-2);
}
.label,
.meta {
  color: var(--ink-2);
  font-size: var(--fs-sm);
}
.label {
  font-weight: 700;
}
.value {
  font-weight: 700;
}
.value.na {
  color: var(--ink-2);
  font-weight: 600;
}
.readout.warn .value {
  color: var(--warn);
}
.meter {
  height: 8px;
  border-radius: var(--r-pill);
  background: var(--meter-track);
  overflow: hidden;
}
.meter i {
  display: block;
  height: 100%;
  border-radius: inherit;
  background: var(--ink);
  transition: width 400ms var(--ease-out);
}
.readout.warn .meter i {
  background: var(--warn);
}
.meter.high i {
  background: var(--bad);
}
@media (max-width: 899px) {
  .vitals {
    grid-template-columns: 1fr;
    gap: var(--s-5);
  }
}
</style>
