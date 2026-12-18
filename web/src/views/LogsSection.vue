<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { ChevronDown, Search } from 'lucide-vue-next'
import type { ServerSummary } from '@/domain/server'
import { levelClass, listLogs, logsSeen, readLog, type LevelClass, type LogEntry, type LogFile } from '@/api/logs'
import { useErrorText } from '@/composables/errors'
import { useFormat } from '@/composables/format'
import { useServersStore } from '@/stores/servers'
import BaseButton from '@/components/BaseButton.vue'
import LogAlerts from '@/components/LogAlerts.vue'

// The server's log files: newest first, filtered by level, searched, and
// read from the end, older lines loading on demand.
const props = defineProps<{ server: ServerSummary }>()
const errorText = useErrorText()
const { relative } = useFormat()
const store = useServersStore()

const SEARCH_DELAY_MS = 300
// Lines of context kept after an error reached by "Next error".
const ERROR_CONTEXT = 50
const LEVELS: LevelClass[] = ['info', 'warn', 'error']

const files = ref<LogFile[]>([])
const file = ref('')
const levels = ref<LevelClass[]>([...LEVELS])
const search = ref('')
const query = ref('')
const entries = ref<LogEntry[]>([])
const hasMore = ref(false)
const errorLines = ref<number[]>([])
const focused = ref(0)
const loading = ref(false)
const error = ref('')
const list = ref<HTMLElement | null>(null)

const scrollToBottom = () => nextTick(() => list.value && (list.value.scrollTop = list.value.scrollHeight))

async function load(before = 0) {
  if (!file.value) return
  loading.value = true
  error.value = ''
  try {
    const page = await readLog(props.server.id, file.value, { levels: levels.value, q: query.value, before })
    entries.value = page.entries
    hasMore.value = page.hasMore
    errorLines.value = page.errorLines
  } catch (e) {
    error.value = errorText(e)
  } finally {
    loading.value = false
  }
}

async function loadOlder() {
  const first = entries.value[0]
  if (!first || !list.value) return
  const el = list.value
  const fromBottom = el.scrollHeight - el.scrollTop
  loading.value = true
  try {
    const page = await readLog(props.server.id, file.value, { levels: levels.value, q: query.value, before: first.n })
    entries.value = [...page.entries, ...entries.value]
    hasMore.value = page.hasMore
    // Keep the lines the reader was looking at in place.
    await nextTick()
    el.scrollTop = el.scrollHeight - fromBottom
  } catch (e) {
    error.value = errorText(e)
  } finally {
    loading.value = false
  }
}

async function reload() {
  focused.value = 0
  await load()
  await scrollToBottom()
}

onMounted(async () => {
  try {
    files.value = await listLogs(props.server.id)
    file.value = files.value[0]?.name ?? ''
    await reload()
  } catch (e) {
    error.value = errorText(e)
  }
  // Opening the tab is reading the logs: clear the card's badge.
  if (props.server.logAlert !== false) {
    await logsSeen(props.server.id).catch(() => undefined)
    await store.refresh()
  }
})

watch(file, (f, old) => old && void reload())

let searchTimer: ReturnType<typeof setTimeout> | undefined
watch(search, (s) => {
  clearTimeout(searchTimer)
  searchTimer = setTimeout(() => {
    query.value = s.trim()
    void reload()
  }, SEARCH_DELAY_MS)
})
onBeforeUnmount(() => clearTimeout(searchTimer))

function toggle(l: LevelClass) {
  const on = levels.value.includes(l)
  if (on && levels.value.length === 1) return // at least one level stays shown
  levels.value = on ? levels.value.filter((x) => x !== l) : LEVELS.filter((x) => x === l || levels.value.includes(x))
  void reload()
}

async function nextError() {
  const lines = errorLines.value
  if (!lines.length) return
  const target = lines.find((n) => n > focused.value) ?? lines[0]!
  if (!entries.value.some((e) => e.n === target)) {
    if (!levels.value.includes('error')) levels.value = LEVELS.filter((x) => x === 'error' || levels.value.includes(x))
    await load(target + ERROR_CONTEXT)
  }
  focused.value = target
  await nextTick()
  list.value?.querySelector(`[data-n="${target}"]`)?.scrollIntoView?.({ block: 'center' })
}

// NeoForge stamps a date too (03Dec2026 14:00:01.123): the file already says the day.
const shortTime = (t: string) => /\d\d:\d\d:\d\d/.exec(t)?.[0] ?? t

const errorCount = computed(() => errorLines.value.length)
// The lines on screen as the server wrote them, to try an alert pattern.
const rawLines = computed(() => entries.value.flatMap((e) => {
  const [first = '', ...rest] = e.text.split('\n')
  return [`[${e.time}] [${e.thread}/${e.level}]: ${first}`, ...rest]
}))
</script>

<template>
  <section class="logs" data-test="logs">
    <p v-if="error" class="error" role="alert">{{ error }}</p>
    <p v-if="!files.length && !loading && !error" class="note">{{ $t('logs.no_files') }}</p>

    <template v-if="files.length">
      <div class="toolbar">
        <label class="file">
          <span class="visually-hidden">{{ $t('logs.file') }}</span>
          <select v-model="file" data-test="log-file">
            <option v-for="f in files" :key="f.name" :value="f.name">
              {{ f.name === 'latest.log' ? $t('logs.latest') : `${f.name} · ${relative(f.modified)}` }}
            </option>
          </select>
          <ChevronDown :size="18" aria-hidden="true" />
        </label>
        <div class="levels" role="group" :aria-label="$t('logs.levels.label')">
          <button
            v-for="l in LEVELS"
            :key="l"
            type="button"
            :data-test="`level-${l}`"
            :aria-pressed="levels.includes(l)"
            @click="toggle(l)"
          >
            {{ $t(`logs.levels.${l}`) }}
          </button>
        </div>
        <label class="search">
          <Search :size="18" aria-hidden="true" />
          <span class="visually-hidden">{{ $t('logs.search') }}</span>
          <input v-model="search" type="search" data-test="log-search" :placeholder="$t('logs.search')" />
        </label>
        <BaseButton data-test="next-error" :disabled="!errorCount" @click="nextError">
          {{ errorCount ? $t('logs.next_error', { n: errorCount }, errorCount) : $t('logs.no_error') }}
        </BaseButton>
      </div>

      <div ref="list" class="well" :aria-busy="loading || undefined">
        <button v-if="hasMore" type="button" class="older" data-test="log-older" :disabled="loading" @click="loadOlder">
          {{ $t('logs.older') }}
        </button>
        <p v-if="!entries.length && !loading" class="note empty">{{ $t('logs.empty') }}</p>
        <ol>
          <li
            v-for="e in entries"
            :key="e.n"
            data-test="log-entry"
            :data-n="e.n"
            :class="[levelClass(e.level), { focused: focused === e.n }]"
          >
            <span class="time" :title="e.time">{{ shortTime(e.time) }}</span>
            <span v-if="levelClass(e.level) !== 'info'" class="level">{{ $t(`logs.levels.${levelClass(e.level)}`) }}</span>
            <span class="text">{{ e.text }}</span>
          </li>
        </ol>
      </div>
    </template>
    <LogAlerts :server-id="server.id" :lines="rawLines" />
  </section>
</template>

<style scoped>
.logs {
  display: flex;
  flex-direction: column;
  gap: var(--s-4);
}
.toolbar {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--s-3);
}
.file {
  position: relative;
  display: flex;
  align-items: center;
}
.file select {
  appearance: none;
  min-height: 44px;
  padding: 0 40px 0 var(--s-4);
  border: 1px solid var(--line-strong);
  border-radius: var(--r-control);
  background: var(--surface);
  color: var(--ink);
  font: inherit;
  font-weight: 700;
}
.file svg {
  position: absolute;
  right: 12px;
  pointer-events: none;
}
.levels {
  display: flex;
  gap: var(--s-1);
  padding: 4px;
  border-radius: var(--r-pill);
  background: var(--surface);
  box-shadow: var(--shadow-card);
}
.levels button {
  padding: 6px 14px;
  border: 0;
  border-radius: var(--r-pill);
  background: transparent;
  color: var(--ink-2);
  font: inherit;
  font-weight: 700;
  cursor: pointer;
}
.levels button[aria-pressed='true'] {
  background: var(--ink);
  color: var(--on-ink);
}
.search {
  display: flex;
  flex: 1;
  align-items: center;
  gap: var(--s-2);
  min-width: 200px;
  min-height: 44px;
  padding: 0 var(--s-4);
  border: 1px solid var(--line-strong);
  border-radius: var(--r-control);
  background: var(--surface);
  color: var(--ink-2);
}
.search input {
  flex: 1;
  min-width: 0;
  border: 0;
  background: transparent;
  color: var(--ink);
  font: inherit;
  outline: none;
}
.search:focus-within {
  outline: 3px solid var(--action-ring);
}
.well {
  height: min(560px, 65vh);
  overflow: auto;
  padding: var(--s-3) 0;
  border-radius: var(--r-card);
  background: var(--surface-sunk);
  font-family: var(--font-mono);
  font-size: var(--fs-sm);
}
.older {
  display: block;
  margin: 0 auto var(--s-2);
  padding: 6px 14px;
  border: 0;
  border-radius: var(--r-pill);
  background: var(--surface);
  color: var(--ink-2);
  font: inherit;
  font-family: var(--font);
  font-weight: 700;
  cursor: pointer;
}
ol {
  margin: 0;
  padding: 0;
  list-style: none;
}
li {
  display: flex;
  gap: var(--s-3);
  padding: 2px var(--s-5);
}
.time {
  flex: none;
  color: var(--ink-2);
}
.text {
  white-space: pre-wrap;
  tab-size: 2;
  overflow-wrap: anywhere;
}
.level {
  flex: none;
  font-family: var(--font);
  font-weight: 700;
}
li.warn .level {
  color: var(--warn);
}
li.error {
  background: var(--bad-tint);
}
li.error .level,
li.error .text {
  color: var(--bad);
}
li.focused {
  outline: 2px solid var(--ink);
  outline-offset: -2px;
}
.note {
  color: var(--ink-2);
}
.empty {
  padding: var(--s-4) var(--s-5);
  font-family: var(--font);
}
p.error {
  color: var(--bad);
  font-weight: 700;
}
@media (max-width: 719px) {
  /* File, then levels beside "Next error" and search last: whichever of the two
     the levels leave room for (EN or FR labels), the toolbar keeps to three rows. */
  .file,
  .file select {
    flex: 1 1 100%;
  }
  .levels button {
    padding: 6px 10px;
  }
  .search {
    order: 1;
    flex: 1 1 140px;
    min-width: 0;
  }
  .well {
    font-size: var(--fs-xs);
  }
  li {
    flex-wrap: wrap;
    gap: 0 var(--s-2);
    padding: 4px var(--s-4);
  }
  .text {
    flex-basis: 100%;
  }
}
</style>
