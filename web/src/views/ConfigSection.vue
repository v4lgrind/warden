<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'
import { Search } from 'lucide-vue-next'
import { ApiError } from '@/api/client'
import { getConfig, getPaper, patchConfig, patchPaper, type ConfigField as Field } from '@/api/config'
import type { ServerSummary } from '@/domain/server'
import { useServersStore } from '@/stores/servers'
import { useConfigText, type ConfigKind } from '@/composables/configText'
import { useErrorText } from '@/composables/errors'
import { useAction } from '@/composables/action'
import ConfigField from '@/components/config/ConfigField.vue'
import SaveBar from '@/components/config/SaveBar.vue'
import RestartBanner from '@/components/config/RestartBanner.vue'
import FilesPanel from './FilesPanel.vue'
import WardenSettings from '@/components/config/WardenSettings.vue'

const props = defineProps<{ server: ServerSummary }>()
const emit = defineEmits<{ dirty: [boolean] }>()
const { t } = useI18n()
const text = useConfigText()
const errorText = useErrorText()
const store = useServersStore()
const restart = useAction()

// The restart banner names what is waiting: four labels, then "and N more".
const PENDING_SHOWN = 4
const pending = computed(() => {
  const labels = (props.server.pendingChanges ?? []).map((ref) => {
    const dot = ref.indexOf('.')
    const [kind, key] = [ref.slice(0, dot), ref.slice(dot + 1)]
    if (kind === 'warden') return t(`config.warden.changed.${key}`)
    if (kind === 'mods') return t('mods.changed', { name: key })
    return kind === 'props' || kind === 'paper' ? text.label(kind, key) : key
  })
  if (!labels.length) return ''
  const list = labels.slice(0, PENDING_SHOWN).join(', ')
  const rest = labels.length - PENDING_SHOWN
  return rest > 0 ? t('config.restart.more', { list, n: rest }, rest) : list
})

type Tab = 'server' | 'paper' | 'files' | 'warden'
const tabs = computed<Tab[]>(() =>
  props.server.type === 'paper' ? ['server', 'paper', 'files', 'warden'] : ['server', 'files', 'warden'],
)
// ?tab=warden opens a sub-tab directly (the crash notice's "Raise memory").
const route = useRoute()
const tab = ref<Tab>(tabs.value.includes(route.query.tab as Tab) ? (route.query.tab as Tab) : 'server')

const ORDER: Record<ConfigKind, string[]> = {
  props: ['gameplay', 'players', 'world', 'display', 'performance', 'resourcepack', 'network', 'management'],
  paper: ['spawning', 'performance', 'gameplay'],
}

interface State {
  fields: Field[]
  unknown: string[]
  original: Record<string, string>
  edited: Record<string, string>
  errors: Record<string, string>
  missing: boolean
  worldExists: boolean
  loaded: boolean
}
const blank = (): State => ({ fields: [], unknown: [], original: {}, edited: {}, errors: {}, missing: false, worldExists: false, loaded: false })
const state = reactive<Record<ConfigKind, State>>({ props: blank(), paper: blank() })
const kind = computed<ConfigKind>(() => (tab.value === 'paper' ? 'paper' : 'props'))
const current = computed(() => state[kind.value])

const search = ref('')
const advanced = ref(false)
const busy = ref(false)
const loadError = ref('')
const saved = ref(false)

function apply(k: ConfigKind, values: Record<string, string>, fields: Field[], unknown: string[] = [], missing = false, worldExists = false) {
  const s = state[k]
  s.fields = fields
  s.unknown = unknown
  s.missing = missing
  s.worldExists = worldExists
  s.original = { ...values }
  for (const f of fields) if (f.secret) s.original[f.key] = ''
  s.edited = { ...s.original }
  s.errors = {}
  s.loaded = true
}

async function load(k: ConfigKind) {
  loadError.value = ''
  try {
    if (k === 'props') {
      const c = await getConfig(props.server.id)
      apply('props', c.values, c.fields, c.unknown, c.missing, c.worldExists)
    } else {
      const p = await getPaper(props.server.id)
      apply('paper', p.values, p.fields)
    }
  } catch (e) {
    loadError.value = errorText(e)
  }
}
onMounted(() => load('props'))
watch(tab, (t) => {
  saved.value = false
  if (t === 'paper' && !state.paper.loaded) void load('paper')
})

const changes = computed(() => {
  const s = current.value
  const out: Record<string, string> = {}
  for (const [k, v] of Object.entries(s.edited)) if (v !== s.original[k]) out[k] = v
  return out
})
const changeCount = computed(() => Object.keys(changes.value).length)
watch(changeCount, (n) => {
  if (n > 0) saved.value = false
})

// Unsaved edits anywhere in the section (both forms and the file editor) keep
// the save bar in place of the phone's action rail.
const filesDirty = ref(false)
const edited = (s: State) => Object.entries(s.edited).some(([k, v]) => v !== s.original[k])
const wardenDirty = ref(false)
const dirty = computed(() => edited(state.props) || edited(state.paper) || filesDirty.value || wardenDirty.value)
watch(dirty, (d) => emit('dirty', d))
onBeforeUnmount(() => emit('dirty', false))

const q = computed(() => search.value.trim().toLowerCase())
const matches = (k: ConfigKind, key: string) =>
  !q.value || key.toLowerCase().includes(q.value) || text.label(k, key).toLowerCase().includes(q.value)

const groups = computed(() => {
  const k = kind.value
  const s = current.value
  const visible = s.fields.filter((f) => (advanced.value || !f.advanced || q.value) && matches(k, f.key))
  const out = ORDER[k]
    .map((c) => ({ id: c, title: text.category(c), fields: visible.filter((f) => f.category === c) }))
    .filter((g) => g.fields.length)
  if (k === 'props') {
    const others = s.unknown
      .filter((key) => (advanced.value || q.value) && matches(k, key))
      .map((key): Field => ({ key, type: 'string', default: '', category: 'other', advanced: true }))
    if (others.length) out.push({ id: 'other', title: t('config.other_keys'), fields: others })
  }
  return out
})

function cancel() {
  const s = current.value
  s.edited = { ...s.original }
  s.errors = {}
}

async function save() {
  const k = kind.value
  const s = state[k]
  busy.value = true
  s.errors = {}
  try {
    if (k === 'props') {
      const c = await patchConfig(props.server.id, changes.value)
      apply('props', c.values, c.fields, c.unknown, c.missing, c.worldExists)
    } else {
      const p = await patchPaper(props.server.id, changes.value)
      apply('paper', p.values, p.fields)
    }
    saved.value = true
    loadError.value = ''
    await store.refresh()
  } catch (e) {
    const prefix = k === 'props' ? 'props.' : 'paper.'
    if (e instanceof ApiError && e.field?.startsWith(prefix)) s.errors[e.field.slice(prefix.length)] = errorText(e)
    else loadError.value = errorText(e)
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <section class="config" data-test="config">
    <RestartBanner v-if="server.needsRestart" :pending="pending" :busy="restart.busy.value" @restart="restart.run(() => store.restart(server.id))" />
    <p v-if="restart.error.value" class="error" role="alert">{{ restart.error.value }}</p>

    <div class="toolbar">
      <div class="subtabs" role="tablist">
        <button
          v-for="tb in tabs"
          :key="tb"
          type="button"
          role="tab"
          :data-test="`config-tab-${tb}`"
          :aria-selected="tab === tb"
          @click="tab = tb"
        >
          {{ $t(`config.tabs.${tb}`) }}
        </button>
      </div>
      <label v-if="tab !== 'files' && tab !== 'warden'" class="search">
        <Search :size="18" aria-hidden="true" />
        <span class="visually-hidden">{{ $t('config.search') }}</span>
        <input v-model="search" type="search" data-test="config-search" :placeholder="$t('config.search')" />
      </label>
      <label v-if="tab !== 'files' && tab !== 'warden'" class="advanced">
        <input v-model="advanced" type="checkbox" data-test="show-advanced" />
        {{ $t('config.show_advanced') }}
      </label>
    </div>

    <FilesPanel v-if="tab === 'files'" :server="server" @dirty="filesDirty = $event" />
    <WardenSettings v-else-if="tab === 'warden'" :server="server" @dirty="wardenDirty = $event" />
    <template v-else>
    <p v-if="loadError" class="error" role="alert">{{ loadError }}</p>
    <p v-if="kind === 'props' && current.missing" class="note">{{ $t('config.missing') }}</p>
    <p v-if="saved && !changeCount" class="note ok" role="status">{{ $t('config.saved') }}</p>
    <p v-if="current.loaded && !groups.length" class="note">{{ $t('config.no_match') }}</p>

    <section v-for="g in groups" :key="g.id" class="group" :aria-labelledby="`grp-${g.id}`">
      <h2 :id="`grp-${g.id}`">{{ g.title }}</h2>
      <ConfigField
        v-for="f in g.fields"
        :key="f.key"
        v-model="current.edited[f.key]!"
        :field="f"
        :kind="kind"
        :changed="current.edited[f.key] !== current.original[f.key]"
        :fixed="!!f.worldgen && current.worldExists"
        :error="current.errors[f.key]"
      />
    </section>

    <SaveBar v-if="changeCount" :count="changeCount" :busy="busy" @cancel="cancel" @save="save" />
    </template>
  </section>
</template>

<style scoped>
.config {
  display: flex;
  flex-direction: column;
  gap: var(--s-5);
}
.toolbar {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--s-4);
}
.subtabs {
  display: flex;
  gap: var(--s-1);
  padding: 4px;
  border-radius: var(--r-pill);
  background: var(--surface);
  box-shadow: var(--shadow-card);
}
.subtabs button {
  min-height: 36px;
  padding: 0 var(--s-4);
  border: 0;
  border-radius: var(--r-pill);
  background: transparent;
  color: var(--ink-2);
  font: 700 var(--fs-sm) var(--font);
  cursor: pointer;
}
.subtabs button[aria-selected='true'] {
  background: var(--ink);
  color: var(--on-ink);
}
.search {
  display: flex;
  flex: 1;
  align-items: center;
  gap: var(--s-2);
  min-width: 220px;
  max-width: 420px;
  padding: 0 var(--s-4);
  border: 1px solid var(--line-strong);
  border-radius: var(--r-pill);
  background: var(--surface);
  color: var(--ink-2);
}
.search:focus-within {
  border-color: var(--action);
  outline: 3px solid var(--action-ring);
}
.search input {
  flex: 1;
  min-width: 0;
  min-height: 42px;
  border: 0;
  background: transparent;
  color: var(--ink);
  font: 500 var(--fs-md) var(--font);
  outline: none;
}
.advanced {
  display: inline-flex;
  align-items: center;
  gap: var(--s-2);
  font-weight: 700;
  cursor: pointer;
}
.advanced input {
  width: 18px;
  height: 18px;
  accent-color: var(--action);
}
.group {
  display: flex;
  flex-direction: column;
  gap: var(--s-1);
  padding: var(--s-4);
  border-radius: var(--r-card);
  background: var(--surface);
  box-shadow: var(--shadow-card);
}
.group h2 {
  padding: var(--s-2) var(--s-5) 0;
  font-size: var(--fs-lg);
  font-weight: 800;
}
.note {
  color: var(--ink-2);
}
.note.ok {
  color: var(--ok);
  font-weight: 700;
}
.error {
  color: var(--bad);
  font-weight: 700;
}
@media (max-width: 719px) {
  .config {
    padding-bottom: 80px;
  }
  .group {
    padding: var(--s-2);
  }
}
</style>
