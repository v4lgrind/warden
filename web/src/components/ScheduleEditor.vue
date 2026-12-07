<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useFormat } from '@/composables/format'
import { EVERY_6H, parseSchedule, weekday, type Preset } from '@/domain/schedule'

// Picks when automatic backups run: a few presets cover nearly everyone, a
// raw cron field covers the rest. A spec a preset recognises selects it.
const spec = defineModel<string>('spec', { required: true })
// keep is left out for a scheduled task: only backups are kept.
const keep = defineModel<number>('keep')
const props = withDefaults(defineProps<{ nextRuns?: string[]; presets?: Preset[] }>(), {
  nextRuns: () => [],
  presets: () => ['off', 'every6h', 'nightly', 'weekly', 'advanced'],
})
const { t, locale } = useI18n()
const { dateTime } = useFormat()

const parsed = computed(() => parseSchedule(spec.value))
// "Advanced" stays chosen while its text happens to match a preset.
const forcedAdvanced = ref(false)
const preset = computed<Preset>(() => (forcedAdvanced.value ? 'advanced' : parsed.value.preset))
const hour = ref(parsed.value.hour)
const day = ref(parsed.value.day)
watch(parsed, (p) => {
  if (p.preset === 'nightly' || p.preset === 'weekly') hour.value = p.hour
  if (p.preset === 'weekly') day.value = p.day
})

function build(p: Preset): string {
  switch (p) {
    case 'off':
      return ''
    case 'every6h':
      return EVERY_6H
    case 'nightly':
      return `0 ${hour.value} * * *`
    case 'weekly':
      return `0 ${hour.value} * * ${day.value}`
    default:
      return spec.value
  }
}

function choose(p: Preset) {
  forcedAdvanced.value = p === 'advanced'
  if (p !== 'advanced') spec.value = build(p)
}
function setHour(v: string) {
  hour.value = Number(v)
  spec.value = build(preset.value)
}
function setDay(v: string) {
  day.value = Number(v)
  spec.value = build(preset.value)
}

const hours = Array.from({ length: 24 }, (_, h) => h)
// Sunday first, as cron counts (0 = Sunday).
const days = computed(() => Array.from({ length: 7 }, (_, d) => weekday(locale.value, d)))
const keepText = computed({
  get: () => String(keep.value ?? ''),
  set: (v: string) => {
    const n = Number(v)
    if (Number.isInteger(n) && n > 0) keep.value = n
  },
})
const hourLabel = (h: number) => t('schedule.hour', { h })
</script>

<template>
  <div class="schedule" data-test="schedule-editor">
    <div class="presets" role="radiogroup" data-test="preset" :aria-label="$t('schedule.label')">
      <button
        v-for="p in props.presets"
        :key="p"
        type="button"
        role="radio"
        :data-value="p"
        :aria-checked="preset === p"
        @click="choose(p)"
      >
        {{ $t(`schedule.presets.${p}`) }}
      </button>
    </div>

    <div v-if="preset !== 'off'" class="row">
    <div v-if="preset === 'nightly' || preset === 'weekly'" class="when">
      <label v-if="preset === 'weekly'">
        <span>{{ $t('schedule.day') }}</span>
        <select data-test="day" :value="String(day)" @change="setDay(($event.target as HTMLSelectElement).value)">
          <option v-for="(name, d) in days" :key="d" :value="String(d)">{{ name }}</option>
        </select>
      </label>
      <label>
        <span>{{ $t('schedule.at') }}</span>
        <select data-test="hour" :value="String(hour)" @change="setHour(($event.target as HTMLSelectElement).value)">
          <option v-for="h in hours" :key="h" :value="String(h)">{{ hourLabel(h) }}</option>
        </select>
      </label>
    </div>

    <label v-if="preset === 'advanced'" class="cron">
      <span>{{ $t('schedule.cron') }}</span>
      <input v-model="spec" data-test="cron" spellcheck="false" autocomplete="off" placeholder="0 4 * * *" />
      <span class="hint">{{ $t('schedule.cron_hint') }}</span>
    </label>

    <label v-if="keep !== undefined" class="keep">
      <span>{{ $t('schedule.keep') }}</span>
      <input v-model="keepText" data-test="keep" type="number" min="1" max="100" />
    </label>
    </div>

    <p v-if="preset !== 'off' && nextRuns?.length" class="next" data-test="next-runs">
      {{ $t('schedule.next', { list: nextRuns.map(dateTime).join(' · ') }) }}
    </p>
  </div>
</template>

<style scoped>
.schedule {
  display: flex;
  flex-direction: column;
  gap: var(--s-4);
}
.presets {
  display: flex;
  gap: var(--s-1);
  align-self: flex-start;
  max-width: 100%;
  overflow-x: auto;
  scrollbar-width: none;
  padding: 4px;
  border-radius: var(--r-pill);
  background: var(--surface-sunk);
}
.presets button {
  flex: none;
  white-space: nowrap;
  padding: 6px 14px;
  border: 0;
  border-radius: var(--r-pill);
  background: transparent;
  color: var(--ink-2);
  font: inherit;
  font-weight: 700;
  cursor: pointer;
}
.presets button[aria-checked='true'] {
  background: var(--ink);
  color: var(--on-ink);
}
.row {
  display: flex;
  flex-wrap: wrap;
  align-items: flex-start;
  gap: var(--s-4) var(--s-6);
}
.cron {
  flex: 1;
  min-width: 240px;
}
.when {
  display: flex;
  flex-wrap: wrap;
  gap: var(--s-4);
}
label {
  display: flex;
  flex-direction: column;
  gap: 6px;
  font-size: var(--fs-sm);
  font-weight: 700;
}
select,
input {
  min-height: 44px;
  padding: 0 var(--s-3);
  border: 1px solid var(--line-strong);
  border-radius: var(--r-control);
  background: var(--surface);
  color: var(--ink);
  font: inherit;
  font-weight: 600;
}
.cron input {
  font-family: var(--font-mono);
}
.keep input {
  width: 110px;
}
.hint,
.next {
  color: var(--ink-2);
  font-size: var(--fs-sm);
  font-weight: 600;
}
</style>
