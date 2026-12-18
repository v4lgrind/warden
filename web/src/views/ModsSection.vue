<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { Search, Trash2 } from 'lucide-vue-next'
import {
  addMod,
  adoptFile,
  checkMods,
  curseForgePage,
  deleteFile,
  getMods,
  linkFile,
  previewUpdates,
  removeEntry,
  removePreview,
  searchMods,
  setEntryEnabled,
  setFileEnabled,
  unlinkFile,
  updateMods,
  type InstalledMod,
  type ModEntry,
  type ModOrigin,
  type ModSource,
  type ModsView,
  type SearchHit,
  type UpdatePlan,
} from '@/api/mods'
import type { ServerSummary } from '@/domain/server'
import { useErrorText } from '@/composables/errors'
import { useFormat } from '@/composables/format'
import { useServersStore } from '@/stores/servers'
import { useAction } from '@/composables/action'
import BaseButton from '@/components/BaseButton.vue'
import InlineConfirm from '@/components/InlineConfirm.vue'
import ModRow from '@/components/ModRow.vue'
import ModImport from '@/components/ModImport.vue'
import PackContent from '@/components/PackContent.vue'
import EntryRow from '@/components/EntryRow.vue'
import RestartBanner from '@/components/config/RestartBanner.vue'

const props = defineProps<{ server: ServerSummary }>()
const { t } = useI18n()
const errorText = useErrorText()
const { dateTime, number, relative, list } = useFormat()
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
// An import or a pack change also changes the restart banner.
const reload = () => Promise.all([load(), store.refresh()])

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

// ---- search (Modrinth or CurseForge, the last choice kept) ----
const SOURCE_KEY = 'warden.modSource'
const source = ref<ModSource>(localStorage.getItem(SOURCE_KEY) === 'curseforge' ? 'curseforge' : 'modrinth')
watch(source, (v) => {
  localStorage.setItem(SOURCE_KEY, v)
  hits.value = null
  if (query.value.trim()) void search()
})
const needsKey = computed(() => source.value === 'curseforge' && data.value !== null && !data.value.cfKey)
const plugins = computed(() => data.value?.folder === 'plugins')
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
    hits.value = await searchMods(props.server.id, q, source.value)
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
    await addMod(props.server.id, h.source === 'curseforge' ? `curseforge:${h.slug}` : h.slug, h.title)
    h.added = true
    await Promise.all([load(), store.refresh()])
  } catch (e) {
    searchError.value = errorText(e)
  } finally {
    adding.value = ''
  }
}

// ---- link a jar Warden does not know: the search, opened on its name ----
const linking = ref<InstalledMod | null>(null)
function startLink(m: InstalledMod) {
  linking.value = m
  query.value = m.name || m.file.replace(/\.jar(\.disabled)?$/, '')
  void search()
  document.getElementById('mods-add')?.scrollIntoView?.({ block: 'start' })
}
function stopLink() {
  linking.value = null
  hits.value = null
  query.value = ''
}
async function linkHit(h: SearchHit) {
  const m = linking.value
  if (!m) return
  adding.value = h.slug
  searchError.value = ''
  try {
    await linkFile(props.server.id, m.file, h.source, h.projectId)
    stopLink()
    await load()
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

// A pack mod the image could not get: looked for on Modrinth, in the search above.
function searchFor(name: string) {
  source.value = 'modrinth'
  query.value = name
  void search()
  document.getElementById('mods-add')?.scrollIntoView({ behavior: 'smooth', block: 'start' })
}

// ---- requested mods ----
const requested = computed(() => (data.value?.entries ?? []).filter((e) => e.kind !== 'dependency'))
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
const withDependents = (q: string, deps: string[]) =>
  deps.length ? `${q} ${t('mods.needed_by', { list: list(deps) }, deps.length)}` : q

// ---- updates ----
const updatable = computed(() => requested.value.filter((e) => e.update && !e.fixed && e.enabled))
const plan = ref<UpdatePlan | null>(null)
const planIds = ref<number[]>([])
const justUpdated = ref(false)
// Asks the server what the update changes (dependencies included), then confirms in place.
async function askUpdate(key: string, ids: number[]) {
  busy.value = key
  rowError.value = ''
  try {
    plan.value = await previewUpdates(props.server.id, ids)
    planIds.value = ids
    confirming.value = key
  } catch (e) {
    rowError.value = errorText(e)
  } finally {
    busy.value = ''
  }
}
const updateQuestion = computed(() => {
  const p = plan.value
  if (!p || !p.changes.length) return t('mods.update_nothing')
  const parts = [t('mods.update_question', { list: list(p.changes.map((c) => `${c.name} ${c.from} → ${c.to}`)) })]
  if (p.addedDeps.length) parts.push(t('mods.update_adds', { list: list(p.addedDeps) }))
  if (p.removedDeps.length) parts.push(t('mods.update_removes', { list: list(p.removedDeps) }))
  return parts.join(' ')
})
function applyUpdate(key: string) {
  act(key, async () => {
    const r = await updateMods(props.server.id, planIds.value)
    justUpdated.value = r.restartNeeded
  })
}
// A mod switched off for lack of a version: install the compatible one and switch it back on.
function reenable(e: ModEntry) {
  act(`e${e.id}`, async () => {
    await updateMods(props.server.id, [e.id])
    await setEntryEnabled(props.server.id, e.id, true)
  })
}
function restartNow() {
  restart.run(async () => {
    await store.restart(props.server.id)
    justUpdated.value = false
  })
}
const checking = ref(false)
async function checkNow() {
  checking.value = true
  rowError.value = ''
  try {
    await checkMods(props.server.id)
    await Promise.all([load(), store.refresh()])
  } catch (e) {
    rowError.value = errorText(e)
  } finally {
    checking.value = false
  }
}
// A recognised hand-copied jar: Warden takes it over at its new version.
const adoptQuestion = (m: InstalledMod) =>
  t('mods.adopt_question', { file: m.file, title: m.project?.title ?? '', version: m.project?.update?.label ?? '' })
const leaving = ref<string[]>([])
const removeQuestion = (e: ModEntry) => {
  const q = withDependents(t('mods.remove_question', { name: entryName(e) }), dependents(e))
  return leaving.value.length ? `${q} ${t('mods.remove_deps', { list: list(leaving.value) }, leaving.value.length)}` : q
}
// The trash button: which dependencies would leave with it, then the question.
async function askRemove(e: ModEntry) {
  leaving.value = []
  try {
    leaving.value = (await removePreview(props.server.id, e.id)).dependencies ?? []
  } catch {
    // The question still stands without the list.
  }
  confirming.value = `e${e.id}`
}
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
  // The pack card lists them, unless it could not read the pack.
  ORIGINS.filter((o) => !(o === 'pack' && data.value?.pack && !data.value.pack.unavailable))
    .map((origin) => ({ origin, mods: (data.value?.installed ?? []).filter((m) => m.origin === origin) }))
    .filter((g) => g.mods.length),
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
      <div v-if="justUpdated" class="restart-now" role="status" data-test="restart-now">
        <p>{{ $t('mods.restart_after') }}</p>
        <BaseButton variant="primary" :loading="restart.busy.value" @click="restartNow">{{ $t('mods.restart_now') }}</BaseButton>
      </div>
      <RestartBanner
        v-else-if="server.needsRestart && modsPending.length"
        :pending="modsPending.join(', ')"
        :busy="restart.busy.value"
        @restart="restart.run(() => store.restart(server.id))"
      />

      <section class="card add" aria-labelledby="mods-add">
        <h2 id="mods-add">{{ $t(data?.folder === 'plugins' ? 'mods.add_plugins' : 'mods.add') }}</h2>
        <fieldset class="sources">
          <legend>{{ $t('mods.source_label') }}</legend>
          <label v-for="src in ['modrinth', 'curseforge'] as const" :key="src" class="source">
            <input v-model="source" type="radio" name="mod-source" :value="src" :data-test="`source-${src}`" />
            <span>{{ $t(`mods.source.${src}`) }}</span>
          </label>
        </fieldset>
        <div v-if="linking" class="link-mode" data-test="link-mode">
          <p>{{ $t('mods.link_mode', { file: linking.file }) }}</p>
          <BaseButton @click="stopLink">{{ $t('mods.link_cancel') }}</BaseButton>
        </div>
        <p v-if="needsKey" class="no-key" data-test="cf-no-key">
          {{ $t('mods.cf_no_key') }}
          <RouterLink to="/settings#general">{{ $t('mods.cf_no_key_link') }}</RouterLink>
        </p>
        <form v-else class="field-row" data-test="mod-search" role="search" @submit.prevent="search">
          <label class="visually-hidden" for="mod-search">{{ $t('mods.search_label') }}</label>
          <Search :size="18" class="field-icon" aria-hidden="true" />
          <input
            id="mod-search"
            v-model="query"
            type="search"
            autocomplete="off"
            spellcheck="false"
            :placeholder="$t('mods.search_placeholder', { source: $t(`mods.source.${source}`) })"
            @input="typed"
          />
        </form>
        <p v-if="searchError" class="error" role="alert">{{ searchError }}</p>
        <ul v-if="hits && !needsKey" class="hits" :aria-busy="searching">
          <li v-for="h in hits" :key="h.projectId" data-test="search-hit">
            <img v-if="h.iconUrl" class="hit-icon" :src="h.iconUrl" alt="" loading="lazy" width="40" height="40" />
            <span v-else class="hit-icon placeholder" aria-hidden="true">{{ h.title.charAt(0) }}</span>
            <div class="hit-body">
              <p><strong>{{ h.title }}</strong> <span class="meta">{{ $t('mods.by', { authors: h.author }) }}</span></p>
              <p class="meta">{{ h.description }}</p>
              <p class="meta">{{ $t('mods.downloads', { n: number(h.downloads, 0) }) }}</p>
              <p v-if="!h.distributable" class="meta closed" data-test="hit-closed">
                {{ $t('mods.not_distributable') }}
                <a :href="curseForgePage(h.slug, plugins)" target="_blank" rel="noopener noreferrer">{{ $t('mods.open_page') }}</a>
              </p>
            </div>
            <BaseButton v-if="linking" data-test="link-hit" :loading="adding === h.slug" @click="linkHit(h)">{{ $t('mods.link_one') }}</BaseButton>
            <span v-else-if="h.added" class="added">{{ $t('mods.added') }}</span>
            <BaseButton v-else-if="h.distributable" data-test="add-hit" :loading="adding === h.slug" @click="addHit(h)">
              {{ $t('mods.add_one') }}
            </BaseButton>
          </li>
          <li v-if="!hits.length" class="meta no-hits" data-test="no-hits">{{ $t('mods.no_hits') }}</li>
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
        <ModImport :server-id="server.id" @changed="reload" />
      </section>

      <PackContent
        v-if="data?.pack"
        :server-id="server.id"
        :pack="data.pack"
        :installed="data.installed"
        :title="[server.pack?.name, server.pack?.versionLabel].filter(Boolean).join(' ')"
        :source="server.pack?.source"
        @changed="reload"
        @search="searchFor"
      />

      <p v-if="loadError" class="error" role="alert">{{ loadError }}</p>

      <section v-if="data" class="card" aria-labelledby="mods-requested">
        <div class="requested-head">
          <h2 id="mods-requested">{{ $t('mods.requested') }}</h2>
          <BaseButton
            v-if="updatable.length"
            variant="primary"
            data-test="update-all"
            :loading="busy === 'all'"
            @click="askUpdate('all', [])"
          >
            {{ $t('mods.update_all', { n: updatable.length }) }}
          </BaseButton>
        </div>
        <p class="meta">{{ $t('mods.requested_lead') }}</p>
        <p class="checked">
          <span class="meta" data-test="checked-at">
            {{ data.checkedAt ? $t('mods.checked_at', { when: relative(data.checkedAt) }) : $t('mods.never_checked') }}
          </span>
          <button type="button" class="text-btn" data-test="check-now" :disabled="checking" @click="checkNow">
            {{ $t('mods.check_now') }}
          </button>
        </p>
        <InlineConfirm
          v-if="confirming === 'all'"
          data-test="update-confirm"
          :question="updateQuestion"
          :confirm="$t('mods.update')"
          :busy="busy === 'all'"
          @ok="applyUpdate('all')"
          @cancel="confirming = ''"
        />
        <ul v-if="requested.length" class="entries">
          <li v-for="e in requested" :key="e.id" data-test="entry">
            <EntryRow
              :entry="e"
              :soon="notRunningYet(e)"
              :busy="busy === `u${e.id}` || busy === `e${e.id}`"
              @update="askUpdate(`u${e.id}`, [e.id])"
              @reenable="reenable(e)"
            >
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
                  @click="askRemove(e)"
                >
                  <Trash2 :size="18" aria-hidden="true" />
                </button>
            </EntryRow>
            <InlineConfirm
              v-if="confirming === `u${e.id}`"
              data-test="update-confirm"
              :question="updateQuestion"
              :confirm="$t('mods.update')"
              :busy="busy === `u${e.id}`"
              @ok="applyUpdate(`u${e.id}`)"
              @cancel="confirming = ''"
            />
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
            <ModRow
              v-for="m in g.mods"
              :key="m.file"
              :server-id="server.id"
              :mod="m"
              :busy="busy === `a${m.file}`"
              @link="startLink(m)"
              @unlink="act(`f${m.file}`, () => unlinkFile(server.id, m.file))"
              @adopt="confirming = `a${m.file}`"
            >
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
              v-if="confirming === `a${m.file}`"
              :question="adoptQuestion(m)"
              :confirm="$t('mods.update')"
              :busy="busy === `a${m.file}`"
              @ok="act(`a${m.file}`, () => adoptFile(server.id, m.file))"
              @cancel="confirming = ''"
            />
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
.sources {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--s-2);
  margin: 0;
  padding: 0;
  border: 0;
}
.sources legend {
  float: left;
  margin-right: var(--s-2);
  color: var(--ink-2);
  font-size: var(--fs-sm);
  font-weight: 700;
}
.source {
  position: relative;
}
.source input {
  position: absolute;
  opacity: 0;
}
.source span {
  display: inline-block;
  padding: var(--s-1) var(--s-3);
  border: 1px solid var(--line-strong);
  border-radius: 999px;
  font-size: var(--fs-sm);
  font-weight: 700;
  cursor: pointer;
}
.source input:checked + span {
  border-color: var(--ink);
  background: var(--ink);
  color: var(--surface);
}
.source input:focus-visible + span {
  outline: 3px solid var(--action-ring);
  outline-offset: 2px;
}
.link-mode,
.restart-now {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: var(--s-3);
  padding: var(--s-3) var(--s-4);
  border-radius: var(--r-control);
  background: var(--surface-sunk);
  font-weight: 700;
}
.restart-now {
  border-radius: var(--r-card);
  background: var(--warn-tint);
  color: var(--warn);
}
.no-key {
  font-weight: 700;
}
.no-key a,
.closed a {
  color: var(--action);
}
.requested-head {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: var(--s-3);
}
.checked {
  display: flex;
  flex-wrap: wrap;
  align-items: baseline;
  gap: var(--s-3);
}
.text-btn {
  padding: 0;
  border: 0;
  background: none;
  color: var(--action);
  font: 700 var(--fs-sm) var(--font);
  text-decoration: underline;
  text-underline-offset: 2px;
  cursor: pointer;
}
.text-btn:disabled {
  opacity: 0.55;
  cursor: default;
}
.text-btn:focus-visible {
  outline: 3px solid var(--action-ring);
  outline-offset: 2px;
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
.hits li.no-hits {
  display: block;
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
