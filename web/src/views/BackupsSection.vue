<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { Download, HardDrive, RotateCcw, Trash2 } from 'lucide-vue-next'
import type { ServerSummary } from '@/domain/server'
import {
  DISK_LOW,
  deleteBackup,
  downloadUrl,
  getBackups,
  putSchedule,
  restoreBackup,
  startBackup,
  type ServerBackups,
} from '@/api/backups'
import { useErrorText } from '@/composables/errors'
import { useFormat } from '@/composables/format'
import BaseButton from '@/components/BaseButton.vue'
import InlineConfirm from '@/components/InlineConfirm.vue'
import ScheduleEditor from '@/components/ScheduleEditor.vue'

// A server's backups: back up now, the automatic schedule, and the list with
// download, restore and delete (both confirmed inside their row).
const props = defineProps<{ server: ServerSummary }>()
const { t } = useI18n()
const errorText = useErrorText()
const { bytes, dateTime } = useFormat()

const POLL_MS = 2000

const data = ref<ServerBackups | null>(null)
const error = ref('')
const note = ref('')
const starting = ref(false)
const spec = ref('')
const keep = ref(7)
const savingSchedule = ref(false)
const scheduleSaved = ref(false)
const confirming = ref<{ id: number; what: 'restore' | 'delete' } | null>(null)
const acting = ref(false)

let timer: ReturnType<typeof setTimeout> | undefined
async function load() {
  clearTimeout(timer)
  try {
    const d = await getBackups(props.server.id)
    const first = data.value === null
    data.value = d
    if (first) {
      spec.value = d.schedule.spec
      keep.value = d.schedule.keep
    }
    error.value = ''
  } catch (e) {
    error.value = errorText(e)
  }
  if (data.value?.running) timer = setTimeout(load, POLL_MS)
}
onMounted(load)
onBeforeUnmount(() => clearTimeout(timer))

const scheduleChanged = computed(() => !!data.value && (spec.value !== data.value.schedule.spec || keep.value !== data.value.schedule.keep))

async function backupNow() {
  starting.value = true
  error.value = ''
  try {
    await startBackup(props.server.id, note.value.trim())
    note.value = ''
    if (data.value) data.value.running = true
    timer = setTimeout(load, POLL_MS)
  } catch (e) {
    error.value = errorText(e)
  } finally {
    starting.value = false
  }
}

async function saveSchedule() {
  savingSchedule.value = true
  error.value = ''
  try {
    await putSchedule(props.server.id, spec.value, keep.value)
    data.value = null // take the new next runs as the reference
    await load()
    scheduleSaved.value = true
  } catch (e) {
    error.value = errorText(e)
  } finally {
    savingSchedule.value = false
  }
}

async function confirmAction() {
  const c = confirming.value
  if (!c) return
  acting.value = true
  error.value = ''
  try {
    if (c.what === 'restore') await restoreBackup(props.server.id, c.id)
    else await deleteBackup(props.server.id, c.id)
    confirming.value = null
    await load()
    if (c.what === 'restore' && data.value) {
      data.value.running = true
      timer = setTimeout(load, POLL_MS)
    }
  } catch (e) {
    error.value = errorText(e)
  } finally {
    acting.value = false
  }
}

const diskLow = computed(() => {
  const d = data.value?.disk
  return !!d && d.totalBytes > 0 && d.freeBytes / d.totalBytes < DISK_LOW
})
const kindLabel = (k: string) => t(`backups.kind.${k}`)
</script>

<template>
  <section class="backups" data-test="backups">
    <p v-if="error" class="error" role="alert">{{ error }}</p>

    <section class="card now">
      <h2>{{ $t('backups.now_title') }}</h2>
      <p v-if="data?.running" class="running" role="status" data-test="backup-running">{{ $t('backups.running') }}</p>
      <form v-else class="now-form" @submit.prevent="backupNow">
        <label class="note">
          <span class="visually-hidden">{{ $t('backups.note') }}</span>
          <input v-model="note" data-test="backup-note" maxlength="200" :placeholder="$t('backups.note_placeholder')" />
        </label>
        <BaseButton type="submit" variant="primary" data-test="backup-now" :loading="starting">{{ $t('backups.now') }}</BaseButton>
      </form>
    </section>

    <section class="card">
      <h2>{{ $t('backups.schedule_title') }}</h2>
      <ScheduleEditor v-if="data" v-model:spec="spec" v-model:keep="keep" :next-runs="scheduleChanged ? [] : data.schedule.nextRuns" />
      <div v-if="scheduleChanged" class="save">
        <BaseButton variant="primary" data-test="schedule-save" :loading="savingSchedule" @click="saveSchedule">
          {{ $t('backups.schedule_save') }}
        </BaseButton>
      </div>
      <p v-else-if="scheduleSaved" class="ok" role="status">{{ $t('config.saved') }}</p>
    </section>

    <section class="card">
      <div class="list-head">
        <h2>{{ $t('backups.list_title') }}</h2>
        <p v-if="data" class="disk" :class="{ low: diskLow }">
          <HardDrive :size="16" aria-hidden="true" />
          <span v-if="diskLow" data-test="disk-warning">{{ $t('backups.disk_low', { free: bytes(data.disk.freeBytes) }) }}</span>
          <span v-else>{{ $t('backups.disk', { free: bytes(data.disk.freeBytes), total: bytes(data.disk.totalBytes) }) }}</span>
        </p>
      </div>
      <p v-if="data && !data.items.length" class="empty">{{ $t('backups.empty') }}</p>
      <ul v-if="data?.items.length" class="rows">
        <li v-for="b in data.items" :key="b.id" data-test="backup-row" :data-id="b.id">
          <InlineConfirm
            v-if="confirming?.id === b.id"
            :question="$t(confirming.what === 'restore' ? 'backups.restore_question' : 'backups.delete_question')"
            :confirm="$t(confirming.what === 'restore' ? 'backups.restore' : 'backups.delete')"
            :danger="confirming.what === 'delete'"
            :busy="acting"
            @ok="confirmAction"
            @cancel="confirming = null"
          />
          <template v-else>
            <div class="what">
              <p class="when">
                {{ dateTime(b.createdAt) }}
                <span class="tag" :class="`tag-${b.kind}`">{{ kindLabel(b.kind) }}</span>
              </p>
              <p class="meta">
                {{ bytes(b.sizeBytes) }}<template v-if="b.note"> · {{ b.note }}</template>
              </p>
            </div>
            <div class="row-actions">
              <a class="link" :href="downloadUrl(b.id)" :title="$t('backups.download')" download>
                <Download :size="16" aria-hidden="true" />
                <span class="label">{{ $t('backups.download') }}</span>
              </a>
              <button
                type="button"
                class="link"
                data-test="restore"
                :title="$t('backups.restore')"
                :disabled="data.running"
                @click="confirming = { id: b.id, what: 'restore' }"
              >
                <RotateCcw :size="16" aria-hidden="true" />
                <span class="label">{{ $t('backups.restore') }}</span>
              </button>
              <button
                type="button"
                class="link danger"
                data-test="delete"
                :title="$t('backups.delete')"
                :disabled="data.running"
                @click="confirming = { id: b.id, what: 'delete' }"
              >
                <Trash2 :size="16" aria-hidden="true" />
                <span class="label">{{ $t('backups.delete') }}</span>
              </button>
            </div>
          </template>
        </li>
      </ul>
    </section>
  </section>
</template>

<style scoped>
.backups {
  display: flex;
  flex-direction: column;
  gap: var(--s-5);
}
.card {
  display: flex;
  flex-direction: column;
  gap: var(--s-4);
  padding: var(--s-6) var(--s-8);
  border-radius: var(--r-card);
  background: var(--surface);
  box-shadow: var(--shadow-card);
}
h2 {
  font-size: var(--fs-lg);
  font-weight: 800;
}
.now-form {
  display: flex;
  flex-wrap: wrap;
  gap: var(--s-3);
}
.note {
  flex: 1;
  min-width: 220px;
}
.note input {
  width: 100%;
  min-height: 44px;
  padding: 0 var(--s-4);
  border: 1px solid var(--line-strong);
  border-radius: var(--r-control);
  background: var(--surface);
  color: var(--ink);
  font: inherit;
}
.running {
  color: var(--warn);
  font-weight: 700;
}
.save {
  display: flex;
}
.ok {
  color: var(--ok);
  font-weight: 700;
}
.list-head {
  display: flex;
  flex-wrap: wrap;
  align-items: baseline;
  justify-content: space-between;
  gap: var(--s-3);
}
.disk {
  display: inline-flex;
  align-items: center;
  gap: var(--s-2);
  color: var(--ink-2);
  font-size: var(--fs-sm);
  font-weight: 600;
}
.disk.low {
  color: var(--bad);
  font-weight: 700;
}
.empty {
  color: var(--ink-2);
}
.rows {
  margin: 0;
  padding: 0;
  list-style: none;
}
.rows li {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: var(--s-3);
  min-height: 64px;
  padding: var(--s-3) 0;
  border-top: 1px solid var(--line);
}
.rows li:first-child {
  border-top: 0;
}
.when {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--s-2);
  font-weight: 700;
}
.meta {
  color: var(--ink-2);
  font-size: var(--fs-sm);
  overflow-wrap: anywhere;
}
.tag {
  padding: 2px 9px;
  border-radius: var(--r-pill);
  background: var(--surface-sunk);
  color: var(--ink-2);
  font-size: var(--fs-xs);
  font-weight: 700;
}
.row-actions {
  display: flex;
  flex-wrap: wrap;
  gap: var(--s-1);
}
/* Phone: icons only, one line per backup; the label stays for screen readers. */
@media (max-width: 719px) {
  .row-actions {
    flex-wrap: nowrap;
  }
  .row-actions .link {
    justify-content: center;
    min-width: 44px;
    min-height: 44px;
    padding: 0;
  }
  .row-actions .label {
    position: absolute;
    width: 1px;
    height: 1px;
    overflow: hidden;
    clip-path: inset(50%);
    white-space: nowrap;
  }
}
.link {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  min-height: 40px;
  padding: 0 var(--s-3);
  border: 0;
  border-radius: var(--r-control);
  background: transparent;
  color: var(--ink);
  font: inherit;
  font-weight: 700;
  text-decoration: none;
  cursor: pointer;
}
.link:hover {
  background: var(--ground);
}
.link:disabled {
  color: var(--ink-2);
  cursor: default;
}
.link.danger {
  color: var(--bad);
}
.error {
  color: var(--bad);
  font-weight: 700;
}
@media (max-width: 719px) {
  .card {
    padding: var(--s-5);
  }
}
</style>
