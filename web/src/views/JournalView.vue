<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { getJournal, type ActionItem, type EventItem, type JournalSource } from '@/api/journal'
import { describeCause } from '@/domain/server'
import { usePhrase } from '@/composables/phrase'
import { useErrorText } from '@/composables/errors'
import { useFormat } from '@/composables/format'
import { useServersStore } from '@/stores/servers'
import BaseButton from '@/components/BaseButton.vue'

// What happened, in sentences: the servers' events, or the admin's actions.
const { t, te } = useI18n()
const phrase = usePhrase()
const errorText = useErrorText()
const { dateTime, bytes } = useFormat()
const store = useServersStore()

const source = ref<JournalSource>('events')
const server = ref('')
const items = ref<(ActionItem | EventItem)[]>([])
const next = ref<number | null>(null)
const loading = ref(false)
const error = ref('')

async function load(more = false) {
  loading.value = true
  error.value = ''
  try {
    const page = await getJournal(source.value, server.value, more ? (next.value ?? 0) : 0)
    items.value = more ? [...items.value, ...page.items] : page.items
    next.value = page.next
  } catch (e) {
    error.value = errorText(e)
  } finally {
    loading.value = false
  }
}
onMounted(() => load())
watch([source, server], () => load())

const nameOf = (id: string | null) => (id ? (store.byId(id)?.name ?? id) : '')
const str = (v: unknown) => (typeof v === 'string' || typeof v === 'number' ? v : '')

// Events whose phrase speaks of a failure or a warning take that tone.
const BAD = new Set(['crash', 'gave_up', 'backup_failed', 'restore_failed', 'log_error', 'save_on_failed', 'image_failed', 'version_failed'])
const WARN = new Set(['lag', 'slow_start', 'log_startup_error', 'crash_report', 'log_pattern', 'notify_failed', 'task_failed'])

const rows = computed(() =>
  items.value.map((it) => {
    if ('kind' in it) {
      const d = it.details ?? {}
      const params = {
        server: nameOf(it.server),
        cause: typeof d.cause === 'string' ? phrase(describeCause(d.cause)) : '',
        kind: te(`backups.kind.${str(d.kind)}`) ? t(`backups.kind.${str(d.kind)}`) : '',
        reason: te(`errors.${str(d.reason)}`) ? t(`errors.${str(d.reason)}`) : '',
        what: t(te(`journal.backup_what.${str(d.kind)}`) ? `journal.backup_what.${str(d.kind)}` : 'journal.backup_what.other'),
        size: typeof d.sizeBytes === 'number' ? ` (${bytes(d.sizeBytes)})` : '',
        from: str(d.from),
        to: str(d.to),
        subject: str(d.subject),
        pattern: str(d.name) || str(d.pattern),
        line: str(d.line),
        more: typeof d.suppressed === 'number' && d.suppressed > 0 ? t('journal.pattern_more', { n: d.suppressed }) : '',
        destination: str(d.destination),
        command: str(d.command),
        task_error: te(`journal.task_error.${str(d.error)}`) ? t(`journal.task_error.${str(d.error)}`) : str(d.error),
        reason_notify: te(`journal.notify_reason.${str(d.reason)}`) ? t(`journal.notify_reason.${str(d.reason)}`, { status: str(d.status) }) : str(d.reason),
      }
      const kind = it.kind === 'task_done' && d.action === 'restart' ? 'task_done_restart' : it.kind
      const key = te(`journal.event.${kind}`) ? `journal.event.${kind}` : 'journal.event_unknown'
      return { id: it.id, at: it.at, text: t(key, { ...params, name: it.kind }), tone: BAD.has(it.kind) ? 'bad' : WARN.has(it.kind) ? 'warn' : '' }
    }
    const key = te(`journal.action.${it.action}`) ? `journal.action.${it.action}` : 'journal.action_unknown'
    return { id: it.id, at: it.at, text: t(key, { target: nameOf(it.target), name: it.action }), tone: it.action === 'auth.login_failed' || it.action === 'auth.oidc_refused' ? 'warn' : '' }
  }),
)
</script>

<template>
  <main class="page">
    <h1>{{ $t('nav.journal') }}</h1>
    <div class="toolbar">
      <div class="sources" role="radiogroup" :aria-label="$t('journal.source_label')">
        <button
          v-for="s in ['events', 'actions'] as const"
          :key="s"
          type="button"
          role="radio"
          :data-test="`source-${s}`"
          :aria-checked="source === s"
          @click="source = s"
        >
          {{ $t(`journal.source.${s}`) }}
        </button>
      </div>
      <label class="server">
        <span class="visually-hidden">{{ $t('journal.server_label') }}</span>
        <select v-model="server" data-test="journal-server">
          <option value="">{{ $t('journal.all_servers') }}</option>
          <option v-for="s in store.servers" :key="s.id" :value="s.id">{{ s.name }}</option>
        </select>
      </label>
    </div>
    <p v-if="error" class="error" role="alert">{{ error }}</p>

    <section class="card">
      <p v-if="!rows.length && !loading" class="empty">{{ $t('journal.empty') }}</p>
      <ol class="rows">
        <li v-for="r in rows" :key="r.id" data-test="journal-row" :class="r.tone">
          <time :datetime="r.at">{{ dateTime(r.at) }}</time>
          <span class="text">{{ r.text }}</span>
        </li>
      </ol>
      <BaseButton v-if="next !== null" class="more" data-test="journal-more" :loading="loading" @click="load(true)">
        {{ $t('journal.more') }}
      </BaseButton>
    </section>
  </main>
</template>

<style scoped>
.page {
  display: flex;
  flex-direction: column;
  gap: var(--s-5);
  max-width: var(--content-max);
  margin: 0 auto;
  padding: 0 var(--s-12) var(--s-12);
}
h1 {
  font-size: var(--fs-3xl);
  font-weight: 800;
  letter-spacing: -0.015em;
}
.toolbar {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--s-3);
}
.sources {
  display: flex;
  gap: var(--s-1);
  padding: 5px;
  border-radius: var(--r-pill);
  background: var(--surface);
  box-shadow: var(--shadow-card);
}
.sources button {
  padding: 8px 16px;
  border: 0;
  border-radius: var(--r-pill);
  background: transparent;
  color: var(--ink-2);
  font: inherit;
  font-weight: 700;
  cursor: pointer;
}
.sources button[aria-checked='true'] {
  background: var(--ink);
  color: var(--on-ink);
}
.server select {
  min-height: 44px;
  padding: 0 var(--s-4);
  border: 1px solid var(--line-strong);
  border-radius: var(--r-control);
  background: var(--surface);
  color: var(--ink);
  font: inherit;
  font-weight: 700;
}
.card {
  display: flex;
  flex-direction: column;
  gap: var(--s-3);
  padding: var(--s-6) var(--s-8);
  border-radius: var(--r-card);
  background: var(--surface);
  box-shadow: var(--shadow-card);
}
.rows {
  margin: 0;
  padding: 0;
  list-style: none;
}
.rows li {
  display: flex;
  gap: var(--s-4);
  padding: var(--s-3) 0;
  border-top: 1px solid var(--line);
}
.rows li:first-child {
  border-top: 0;
}
time {
  flex: none;
  width: 11em;
  color: var(--ink-2);
  font-size: var(--fs-sm);
  font-weight: 600;
}
.text {
  font-weight: 600;
}
li.bad .text {
  color: var(--bad);
  font-weight: 700;
}
li.warn .text {
  color: var(--warn);
  font-weight: 700;
}
.more {
  align-self: flex-start;
}
.empty {
  color: var(--ink-2);
}
.error {
  color: var(--bad);
  font-weight: 700;
}
@media (max-width: 719px) {
  .page {
    padding: 0 var(--s-5) calc(var(--bottom-bar-h) + var(--s-8));
  }
  .card {
    padding: var(--s-5);
  }
  .rows li {
    flex-direction: column;
    gap: 2px;
  }
}
</style>
