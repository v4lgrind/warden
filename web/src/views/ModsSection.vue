<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { Search, Trash2 } from 'lucide-vue-next'
import {
  addMod,
  deleteFile,
  getMods,
  removeEntry,
  searchMods,
  setEntryEnabled,
  setFileEnabled,
  type InstalledMod,
  type ModEntry,
  type ModOrigin,
  type ModsView,
  type SearchHit,
} from '@/api/mods'
import type { ServerSummary } from '@/domain/server'
import { useErrorText } from '@/composables/errors'
import { useFormat } from '@/composables/format'
import { useServersStore } from '@/stores/servers'
import { useAction } from '@/composables/action'
import BaseButton from '@/components/BaseButton.vue'
import InlineConfirm from '@/components/InlineConfirm.vue'
import ModRow from '@/components/ModRow.vue'
import RestartBanner from '@/components/config/RestartBanner.vue'

const props = defineProps<{ server: ServerSummary }>()
const { t, locale } = useI18n()
const errorText = useErrorText()
const { dateTime, number } = useFormat()
const store = useServersStore()
const restart = useAction()

const moddable = computed(() => props.server.type !== 'vanilla')
const data = ref<ModsView | null>(null)
const loadError = ref('')

async function load() {
  try {
    data.value = await getMods(props.server.id)
    loadError.value = ''
  } catch (e) {
    loadError.value = errorText(e)
  }
}
onMounted(() => moddable.value && load())

// "Chercher <mod>" from the image failure notice opens this tab with ?q=.
const route = useRoute()
onMounted(() => {
  const q = route.query.q
  if (moddable.value && typeof q === 'string' && q.trim()) {
    query.value = q
    void search()
  }
})
// The image fetches the mods while the server starts: once it is online,
// "what runs" has changed.
watch(
  () => props.server.state,
  (now, before) => {
    if (moddable.value && now === 'online' && before !== 'online') void load()
  },
)

// ---- search (Modrinth) ----
const query = ref('')
const hits = ref<SearchHit[] | null>(null)
const searching = ref(false)
const searchError = ref('')
let debounce: ReturnType<typeof setTimeout> | undefined

async function search() {
  clearTimeout(debounce)
  const q = query.value.trim()
  if (!q) {
    hits.value = null
    return
  }
  searching.value = true
  searchError.value = ''
  try {
    hits.value = await searchMods(props.server.id, q)
  } catch (e) {
    searchError.value = errorText(e)
  } finally {
    searching.value = false
  }
}
function typed() {
  clearTimeout(debounce)
  debounce = setTimeout(search, 300)
}

const adding = ref('')
async function addHit(h: SearchHit) {
  adding.value = h.slug
  searchError.value = ''
  try {
    await addMod(props.server.id, h.slug, h.title)
    h.added = true
    await Promise.all([load(), store.refresh()])
  } catch (e) {
    searchError.value = errorText(e)
  } finally {
    adding.value = ''
  }
}

// ---- paste a link or an id ----
const pasted = ref('')
const pasteError = ref('')
const pasting = ref(false)
async function paste() {
  if (!pasted.value.trim()) return
  pasting.value = true
  pasteError.value = ''
  try {
    await addMod(props.server.id, pasted.value.trim())
    pasted.value = ''
    await Promise.all([load(), store.refresh()])
  } catch (e) {
    pasteError.value = errorText(e)
  } finally {
    pasting.value = false
  }
}

// ---- requested mods ----
const entryName = (e: ModEntry) => e.label || e.ref.split('/').pop()!.split(':')[0]
const notRunningYet = (e: ModEntry) =>
  e.enabled && (!data.value?.lastStart || new Date(e.addedAt) > new Date(data.value.lastStart))
const dependents = (e: ModEntry) => data.value?.installed.find((m) => m.entryId === e.id)?.dependencyOf ?? []

const confirming = ref<string>('')
const busy = ref('')
const rowError = ref('')
async function act(key: string, f: () => Promise<void>) {
  busy.value = key
  rowError.value = ''
  try {
    await f()
    confirming.value = ''
    await Promise.all([load(), store.refresh()])
  } catch (e) {
    rowError.value = errorText(e)
  } finally {
    busy.value = ''
  }
}
// "Lithium et Sodium Extra en dépendent." after the question, when others need it.
const withDependents = (q: string, deps: string[]) => {
  if (!deps.length) return q
  const list = new Intl.ListFormat(locale.value, { type: 'conjunction' }).format(deps)
  return `${q} ${t('mods.needed_by', { list }, deps.length)}`
}
const removeQuestion = (e: ModEntry) => withDependents(t('mods.remove_question', { name: entryName(e) }), dependents(e))
const disableQuestion = (e: ModEntry) => withDependents(t('mods.disable_question', { name: entryName(e) }), dependents(e))
// Switching off a mod others need is confirmed in the row; anything else applies at once.
function toggleEntry(e: ModEntry) {
  if (e.enabled && dependents(e).length) {
    confirming.value = `d${e.id}`
    return
  }
  act(`e${e.id}`, () => setEntryEnabled(props.server.id, e.id, !e.enabled))
}
function toggleFile(m: InstalledMod) {
  if (m.enabled && m.dependencyOf.length) {
    confirming.value = `g${m.file}`
    return
  }
  act(`f${m.file}`, () => setFileEnabled(props.server.id, m.file, !m.enabled))
}

// ---- what runs ----
const ORIGINS: ModOrigin[] = ['entry', 'dependency', 'pack', 'manual']
const groups = computed(() =>
  ORIGINS.map((origin) => ({ origin, mods: (data.value?.installed ?? []).filter((m) => m.origin === origin) })).filter(
    (g) => g.mods.length,
  ),
)
const fileQuestion = (m: InstalledMod) => withDependents(t('mods.delete_question', { name: m.name || m.file }), m.dependencyOf)
const fileDisableQuestion = (m: InstalledMod) => withDependents(t('mods.disable_question', { name: m.name || m.file }), m.dependencyOf)

const modsPending = computed(() =>
  (props.server.pendingChanges ?? []).filter((r) => r.startsWith('mods.')).map((r) => t('mods.changed', { name: r.slice(5) })),
)
</script>

<template>
  <section class="mods-section">
    <p v-if="!moddable" class="vanilla" data-test="mods-vanilla">{{ $t('mods.vanilla') }}</p>
    <template v-else>
      <RestartBanner
        v-if="server.needsRestart && modsPending.length"
        :pending="modsPending.join(', ')"
        :busy="restart.busy.value"
        @restart="restart.run(() => store.restart(server.id))"
      />

      <section class="card add" aria-labelledby="mods-add">
        <h2 id="mods-add">{{ $t(data?.folder === 'plugins' ? 'mods.add_plugins' : 'mods.add') }}</h2>
        <form class="field-row" data-test="mod-search" role="search" @submit.prevent="search">
          <label class="visually-hidden" for="mod-search">{{ $t('mods.search_label') }}</label>
          <Search :size="18" class="field-icon" aria-hidden="true" />
          <input
            id="mod-search"
            v-model="query"
            type="search"
            autocomplete="off"
            spellcheck="false"
            :placeholder="$t('mods.search_placeholder')"
            @input="typed"
          />
        </form>
        <p v-if="searchError" class="error" role="alert">{{ searchError }}</p>
        <ul v-if="hits" class="hits" :aria-busy="searching">
          <li v-for="h in hits" :key="h.projectId" data-test="search-hit">
            <img v-if="h.iconUrl" class="hit-icon" :src="h.iconUrl" alt="" loading="lazy" width="40" height="40" />
            <span v-else class="hit-icon placeholder" aria-hidden="true">{{ h.title.charAt(0) }}</span>
            <div class="hit-body">
              <p><strong>{{ h.title }}</strong> <span class="meta">{{ $t('mods.by', { authors: h.author }) }}</span></p>
              <p class="meta">{{ h.description }}</p>
              <p class="meta">{{ $t('mods.downloads', { n: number(h.downloads, 0) }) }}</p>
            </div>
            <span v-if="h.added" class="added">{{ $t('mods.added') }}</span>
            <BaseButton v-else data-test="add-hit" :loading="adding === h.slug" @click="addHit(h)">{{ $t('mods.add_one') }}</BaseButton>
          </li>
          <li v-if="!hits.length" class="meta">{{ $t('mods.no_hits') }}</li>
        </ul>

        <form class="field-row paste" data-test="mod-paste" @submit.prevent="paste">
          <label class="visually-hidden" for="mod-paste">{{ $t('mods.paste_label') }}</label>
          <input
            id="mod-paste"
            v-model="pasted"
            autocomplete="off"
            spellcheck="false"
            :placeholder="$t('mods.paste_placeholder')"
            :aria-invalid="!!pasteError"
            aria-describedby="paste-help"
          />
          <BaseButton type="submit" :loading="pasting" :disabled="!pasted.trim()">{{ $t('mods.add_one') }}</BaseButton>
        </form>
        <p v-if="pasteError" class="error" role="alert" data-test="paste-error">{{ pasteError }}</p>
        <p id="paste-help" class="meta" data-test="cf-deps">{{ $t('mods.cf_deps') }}</p>
      </section>

      <p v-if="loadError" class="error" role="alert">{{ loadError }}</p>

      <section v-if="data" class="card" aria-labelledby="mods-requested">
        <h2 id="mods-requested">{{ $t('mods.requested') }}</h2>
        <p class="meta">{{ $t('mods.requested_lead') }}</p>
        <ul v-if="data.entries.length" class="entries">
          <li v-for="e in data.entries" :key="e.id" data-test="entry" :class="{ off: !e.enabled }">
            <div class="entry-main">
              <p class="entry-name">
                <a v-if="e.pageUrl" :href="e.pageUrl" target="_blank" rel="noopener noreferrer"><strong>{{ entryName(e) }}</strong></a>
                <strong v-else>{{ entryName(e) }}</strong>
                <span class="tag">{{ $t(`mods.source.${e.source}`) }}</span>
                <span v-if="e.fixed" class="tag" :title="$t('mods.fixed_help')">{{ $t('mods.fixed') }}</span>
                <span v-if="notRunningYet(e)" class="tag soon">{{ $t('mods.next_start') }}</span>
              </p>
              <div class="entry-actions">
                <button
                  type="button"
                  role="switch"
                  class="switch"
                  data-test="entry-toggle"
                  :aria-checked="e.enabled"
                  :aria-label="$t('mods.toggle', { name: entryName(e) })"
                  :disabled="busy === `e${e.id}`"
                  @click="toggleEntry(e)"
                />
                <button
                  type="button"
                  class="icon-btn"
                  data-test="entry-remove"
                  :aria-label="$t('mods.remove', { name: entryName(e) })"
                  @click="confirming = `e${e.id}`"
                >
                  <Trash2 :size="18" aria-hidden="true" />
                </button>
              </div>
            </div>
            <InlineConfirm
              v-if="confirming === `e${e.id}`"
              :question="removeQuestion(e)"
              :confirm="$t('mods.remove_ok')"
              :busy="busy === `e${e.id}`"
              danger
              @ok="act(`e${e.id}`, () => removeEntry(server.id, e.id))"
              @cancel="confirming = ''"
            />
            <InlineConfirm
              v-if="confirming === `d${e.id}`"
              :question="disableQuestion(e)"
              :confirm="$t('mods.disable_ok')"
              :busy="busy === `e${e.id}`"
              @ok="act(`e${e.id}`, () => setEntryEnabled(server.id, e.id, false))"
              @cancel="confirming = ''"
            />
          </li>
        </ul>
        <p v-else class="meta">{{ $t('mods.none_requested') }}</p>
        <p v-if="data.pending" class="pending" data-test="mods-pending">{{ $t('mods.pending', { n: data.pending }, data.pending) }}</p>
        <p v-if="rowError" class="error" role="alert">{{ rowError }}</p>
      </section>

      <section v-if="data" class="card" aria-labelledby="mods-running">
        <h2 id="mods-running">{{ $t('mods.running') }}</h2>
        <p class="meta" data-test="last-start">
          {{ data.lastStart ? $t('mods.last_start', { when: dateTime(data.lastStart) }) : $t('mods.never_started') }}
        </p>
        <div v-for="g in groups" :key="g.origin" class="group" :data-group="g.origin">
          <h3>{{ $t(`mods.origin.${g.origin}`, { n: g.mods.length }) }}</h3>
          <ul class="rows">
            <ModRow v-for="m in g.mods" :key="m.file" :server-id="server.id" :mod="m">
              <template v-if="m.origin === 'manual'">
                <button
                  type="button"
                  role="switch"
                  class="switch"
                  data-test="file-toggle"
                  :aria-checked="m.enabled"
                  :aria-label="$t('mods.toggle', { name: m.name || m.file })"
                  :disabled="busy === `f${m.file}`"
                  @click="toggleFile(m)"
                />
                <button
                  type="button"
                  class="icon-btn"
                  data-test="file-delete"
                  :aria-label="$t('mods.delete', { name: m.name || m.file })"
                  @click="confirming = `f${m.file}`"
                >
                  <Trash2 :size="18" aria-hidden="true" />
                </button>
              </template>
            </ModRow>
          </ul>
          <template v-for="m in g.mods" :key="`c-${m.file}`">
            <InlineConfirm
              v-if="confirming === `f${m.file}`"
              :question="fileQuestion(m)"
              :confirm="$t('mods.delete_ok')"
              :busy="busy === `f${m.file}`"
              danger
              @ok="act(`f${m.file}`, () => deleteFile(server.id, m.file))"
              @cancel="confirming = ''"
            />
            <InlineConfirm
              v-if="confirming === `g${m.file}`"
              :question="fileDisableQuestion(m)"
              :confirm="$t('mods.disable_ok')"
              :busy="busy === `f${m.file}`"
              @ok="act(`f${m.file}`, () => setFileEnabled(server.id, m.file, false))"
              @cancel="confirming = ''"
            />
          </template>
        </div>
        <p v-if="!groups.length" class="meta">{{ $t('mods.none_installed') }}</p>
      </section>
    </template>
  </section>
</template>

<style scoped>
.mods-section {
  display: flex;
  flex-direction: column;
  gap: var(--s-5);
}
.vanilla {
  color: var(--ink-2);
  font-weight: 700;
}
.card {
  display: flex;
  flex-direction: column;
  gap: var(--s-3);
  padding: var(--s-6);
  border-radius: var(--r-card);
  background: var(--surface);
  box-shadow: var(--shadow-card);
}
h2 {
  font-size: var(--fs-lg);
  font-weight: 800;
}
h3 {
  margin-top: var(--s-3);
  color: var(--ink-2);
  font-size: var(--fs-sm);
  font-weight: 800;
}
.meta {
  color: var(--ink-2);
  font-size: var(--fs-sm);
}
.field-row {
  position: relative;
  display: flex;
  gap: var(--s-2);
}
.field-row input {
  flex: 1;
  min-width: 0;
  min-height: 44px;
  padding: 0 var(--s-4);
  border: 1px solid var(--line-strong);
  border-radius: var(--r-control);
  background: var(--surface);
  color: var(--ink);
  font: 500 var(--fs-md) var(--font);
}
.field-row input[type='search'] {
  padding-left: calc(var(--s-4) + 24px);
}
.field-icon {
  position: absolute;
  top: 13px;
  left: var(--s-4);
  color: var(--ink-2);
}
.field-row input:focus-visible {
  border-color: var(--action);
  outline: 3px solid var(--action-ring);
  outline-offset: 0;
}
.paste {
  margin-top: var(--s-2);
}
.hits,
.entries,
.rows {
  display: flex;
  flex-direction: column;
  margin: 0;
  padding: 0;
  list-style: none;
}
.hits li {
  display: grid;
  grid-template-columns: 40px 1fr auto;
  align-items: center;
  gap: var(--s-3);
  padding: var(--s-3) 0;
  border-top: 1px solid var(--line);
}
.hit-icon {
  width: 40px;
  height: 40px;
  border-radius: var(--r-control);
  object-fit: cover;
}
.placeholder {
  display: grid;
  place-items: center;
  background: var(--surface-sunk);
  color: var(--ink-2);
  font-weight: 800;
}
.hit-body {
  min-width: 0;
  overflow-wrap: anywhere;
}
.added {
  color: var(--ok, var(--ink-2));
  font-weight: 700;
}
.entries li {
  display: flex;
  flex-direction: column;
  gap: var(--s-2);
  padding: var(--s-3) 0;
  border-top: 1px solid var(--line);
}
.entries li.off .entry-name {
  opacity: 0.55;
}
.entry-main {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--s-3);
}
.entry-name {
  display: flex;
  flex-wrap: wrap;
  align-items: baseline;
  gap: var(--s-2);
  min-width: 0;
  overflow-wrap: anywhere;
}
.entry-name a {
  color: inherit;
}
.entry-actions {
  display: flex;
  flex: none;
  align-items: center;
  gap: var(--s-2);
}
.tag {
  padding: 0 var(--s-2);
  border-radius: 999px;
  background: var(--surface-sunk);
  color: var(--ink-2);
  font-size: var(--fs-sm);
  font-weight: 700;
}
.tag.soon {
  color: var(--ink);
}
.switch {
  position: relative;
  width: 44px;
  height: 26px;
  border: 0;
  border-radius: 999px;
  background: var(--line-strong);
  cursor: pointer;
}
.switch::after {
  position: absolute;
  top: 3px;
  left: 3px;
  width: 20px;
  height: 20px;
  border-radius: 50%;
  background: var(--surface);
  content: '';
  transition: transform 0.15s ease;
}
.switch[aria-checked='true'] {
  background: var(--ink);
}
.switch[aria-checked='true']::after {
  transform: translateX(18px);
}
.switch:focus-visible,
.icon-btn:focus-visible {
  outline: 3px solid var(--action-ring);
  outline-offset: 2px;
}
.icon-btn {
  display: grid;
  place-items: center;
  width: 36px;
  height: 36px;
  border: 0;
  border-radius: 50%;
  background: transparent;
  color: var(--ink-2);
  cursor: pointer;
}
.icon-btn:hover {
  background: var(--surface-sunk);
  color: var(--bad);
}
.pending {
  font-weight: 700;
}
.error {
  color: var(--bad);
  font-size: var(--fs-sm);
  font-weight: 700;
}
@media (prefers-reduced-motion: reduce) {
  .switch::after {
    transition: none;
  }
}
</style>
