<script setup lang="ts">
import { computed, nextTick, ref, watchEffect } from 'vue'
import { useI18n } from 'vue-i18n'
import { Search, TriangleAlert } from 'lucide-vue-next'
import { ApiError } from '@/api/client'
import { getPackVersions, latestStable, searchPacks, type PackInput, type PackVersion } from '@/api/modpacks'
import type { ModSource, SearchHit } from '@/api/mods'
import { useErrorText } from '@/composables/errors'
import { useFormat } from '@/composables/format'
import BaseButton from './BaseButton.vue'
import PackFile from './PackFile.vue'
import TextField from './TextField.vue'

// Finding the modpack of a new server: search by name or paste a link, choose it, choose its version.
// CurseForge answers only with a key: without one, the link and Minecraft version are typed, unchecked.
const props = defineProps<{ cfKey: boolean; mcVersions: { id: string }[]; errors: Record<string, string> }>()
/** null until a modpack can be created from. */
const pack = defineModel<PackInput | null>({ required: true })
/** What is missing, as a sentence ("" when nothing is). */
const why = defineModel<string>('why', { required: true })

const { t } = useI18n()
const errorText = useErrorText()
const { number } = useFormat()

const source = ref<ModSource>('modrinth')
const keyMissing = ref(false)
const byHand = computed(() => source.value === 'curseforge' && (!props.cfKey || keyMissing.value))
function setSource(v: ModSource) {
  dropSearch()
  source.value = v
  hits.value = null
  error.value = ''
  down.value = false
  forget()
  if (query.value.trim() && !byHand.value) void search()
}

// ---- search ----
const SHOWN = 4
const query = ref('')
const hits = ref<SearchHit[] | null>(null)
const searched = ref('')
const linkVersion = ref('')
const showAll = ref(false)
const searching = ref(false)
const error = ref('')
/** The site did not answer: offer to try again. */
const down = ref(false)
let debounce: ReturnType<typeof setTimeout> | undefined
let asked = 0
let last = ''

function fail(e: unknown) {
  const code = e instanceof ApiError ? e.code : ''
  const site = { modrinth_unavailable: 'modrinth', mods_api_unreachable: 'curseforge' }[code]
  down.value = !!site || code === 'network'
  error.value = site ? t('create.pack.down', { source: t(`mods.source.${site}`) }) : errorText(e)
}

async function search() {
  clearTimeout(debounce)
  const q = query.value.trim()
  const key = `${source.value} ${q}`
  // Leaving the field fires "change": the same search again would redraw the list under the click.
  if (key === last && !down.value) return
  last = key
  const n = ++asked
  error.value = ''
  down.value = false
  showAll.value = false
  if (!q) {
    hits.value = null
    searching.value = false
    return
  }
  searching.value = true
  try {
    const found = await searchPacks(source.value, q)
    if (n !== asked) return
    hits.value = found.hits
    searched.value = q
    linkVersion.value = found.version
    if (found.hits[0]) source.value = found.hits[0].source // a link wins over the chosen site
    last = `${source.value} ${q}`
  } catch (e) {
    if (n !== asked) return
    hits.value = null
    if (e instanceof ApiError && e.code === 'curseforge_key_missing') {
      keyMissing.value = true
      source.value = 'curseforge'
      ref_.value = q
    } else fail(e)
  } finally {
    if (n === asked) searching.value = false
  }
}
/** The answer still on its way no longer matters. */
function dropSearch() {
  clearTimeout(debounce)
  if (searching.value) last = ''
  asked++
  searching.value = false
}
function typed() {
  clearTimeout(debounce)
  debounce = setTimeout(search, 300)
}

// ---- the chosen modpack and its versions ----
const chosen = ref<SearchHit | null>(null)
const versions = ref<PackVersion[] | null>(null)
const versionId = ref('')
const version = computed(() => versions.value?.find((v) => v.id === versionId.value))
const closed = computed(() => chosen.value !== null && !chosen.value.distributable)
const changeButton = ref<HTMLElement | null>(null)
const searchInput = ref<HTMLInputElement | null>(null)

async function pick(h: SearchHit) {
  dropSearch()
  forget()
  chosen.value = h
  void nextTick(() => changeButton.value?.querySelector('button')?.focus())
  await loadVersions()
}
async function loadVersions() {
  const h = chosen.value
  if (!h) return
  error.value = ''
  down.value = false
  try {
    const list = await getPackVersions(h.source, h.slug, linkVersion.value)
    if (chosen.value !== h) return
    versions.value = list
    const linked = linkVersion.value && list.find((v) => v.id === linkVersion.value || v.label === linkVersion.value)
    versionId.value = (linked || latestStable(list))?.id ?? ''
  } catch (e) {
    if (chosen.value === h) fail(e)
  }
}
function forget() {
  chosen.value = null
  versions.value = null
  versionId.value = ''
  upload.value = ''
  uploading.value = false
}
function change() {
  forget()
  error.value = ''
  down.value = false
  void search() // nothing to do unless the text changed since the list was drawn
  void nextTick(() => searchInput.value?.focus())
}
const warning = (h: SearchHit) => {
  if (!h.distributable) return t('create.pack.closed')
  return h.serverSide === 'unsupported' ? t('create.pack.client_only') : ''
}

const upload = ref('')
const uploading = ref(false)

// ---- CurseForge without a key ----
const ref_ = ref('')
const typedVersion = ref('')
const typedMc = ref('')

const result = computed<{ pack: PackInput | null; why: string }>(() => {
  const missing = (key: string) => ({ pack: null, why: t(`create.pack.why.${key}`) })
  if (uploading.value) return missing('uploading')
  const file = upload.value ? { upload: upload.value } : {}
  if (byHand.value) {
    if (!ref_.value.trim() || !typedMc.value) return missing('by_hand')
    const v = typedVersion.value.trim()
    return { pack: { source: 'curseforge', ref: ref_.value.trim(), mcVersion: typedMc.value, ...(v ? { version: v } : {}), ...file }, why: '' }
  }
  if (!chosen.value) return upload.value ? { pack: { source: source.value, ...file }, why: '' } : missing('pack')
  if (!version.value) return missing('version')
  if (closed.value && !upload.value) return missing('zip')
  const mc = chosen.value.source === 'curseforge' ? { mcVersion: version.value.mcVersion } : {}
  return { pack: { source: chosen.value.source, ref: chosen.value.slug, version: version.value.id, ...mc, ...file }, why: '' }
})
watchEffect(() => {
  pack.value = result.value.pack
  why.value = result.value.why
})
const refError = computed(() => error.value || props.errors['pack.ref'])
</script>

<template>
  <div class="picker">
    <div class="field">
      <p id="pack-source-label" class="label">{{ $t('create.pack.source') }}</p>
      <fieldset class="segmented" data-test="pack-source" aria-labelledby="pack-source-label">
        <label v-for="src in ['modrinth', 'curseforge'] as const" :key="src" :class="{ on: source === src }">
          <input type="radio" name="pack-source" :value="src" :checked="source === src" @change="setSource(src)" />
          {{ $t(`mods.source.${src}`) }}
        </label>
      </fieldset>
    </div>

    <template v-if="byHand">
      <p data-test="pack-no-key">
        {{ $t('mods.cf_no_key') }}
        <RouterLink to="/settings#general">{{ $t('mods.cf_no_key_link') }}</RouterLink>
      </p>
      <TextField
        v-model="ref_"
        name="pack-ref"
        autocomplete="off"
        :label="$t('create.pack.ref')"
        :hint="$t('create.pack.ref_hint')"
        :error="errors['pack.ref']"
      />
      <TextField
        v-model="typedVersion"
        name="pack-version"
        :label="$t('create.pack.version_optional')"
        :hint="$t('create.pack.version_hint')"
        :error="errors['pack.version']"
      />
      <div class="field">
        <label class="label" for="f-pack-mcversion">{{ $t('create.pack.mc_version') }}</label>
        <select
          id="f-pack-mcversion"
          v-model="typedMc"
          name="pack-mcversion"
          :aria-invalid="errors['pack.mcVersion'] ? 'true' : undefined"
        >
          <option value="" disabled>{{ $t('create.pack.mc_version_choose') }}</option>
          <option v-for="v in mcVersions" :key="v.id" :value="v.id">{{ v.id }}</option>
        </select>
        <p v-if="errors['pack.mcVersion']" class="error" data-test="error-pack-mcVersion">{{ errors['pack.mcVersion'] }}</p>
        <p v-else class="hint">{{ $t('create.pack.mc_version_hint') }}</p>
      </div>
    </template>

    <div v-else-if="chosen" class="field">
      <p class="label">{{ $t('create.pack.label') }}</p>
      <div class="chosen" data-test="pack-chosen">
        <div class="head">
          <img v-if="chosen.iconUrl" class="icon" :src="chosen.iconUrl" alt="" width="48" height="48" />
          <span v-else class="icon placeholder" aria-hidden="true">{{ chosen.title.charAt(0) }}</span>
          <div class="body">
            <p><strong>{{ chosen.title }}</strong></p>
            <p v-if="chosen.author" class="hint">{{ $t('mods.by', { authors: chosen.author }) }}</p>
            <p class="hint">{{ $t('mods.downloads', { n: number(chosen.downloads, 0) }) }}</p>
          </div>
          <span ref="changeButton" class="side">
            <BaseButton class="lifted" data-test="pack-change" @click="change">{{ $t('create.pack.change') }}</BaseButton>
          </span>
        </div>

        <div v-if="versions?.length" class="field">
          <label class="label" for="f-pack-version">{{ $t('create.pack.version') }}</label>
          <select
            id="f-pack-version"
            v-model="versionId"
            name="pack-version"
            :aria-invalid="errors['pack.version'] ? 'true' : undefined"
          >
            <option v-for="v in versions" :key="v.id" :value="v.id">
              {{ $t(v.type === 'release' ? 'version.pack_option' : 'version.pack_option_beta', { label: v.label, mc: v.mcVersion }) }}
            </option>
          </select>
          <p v-if="errors['pack.version']" class="error">{{ errors['pack.version'] }}</p>
        </div>
        <p v-else-if="versions" class="error">{{ $t('create.pack.no_versions') }}</p>
        <p v-else-if="!error" class="hint">{{ $t('create.pack.versions_loading') }}</p>
        <p v-if="refError" class="error" role="alert" data-test="error-pack-ref">{{ refError }}</p>
        <BaseButton v-if="error" class="lifted" data-test="pack-retry" @click="loadVersions">{{ $t('create.pack.retry') }}</BaseButton>

        <p v-if="!closed && chosen.serverSide === 'unsupported'" class="warn">
          <TriangleAlert :size="18" aria-hidden="true" />{{ $t('create.pack.client_only_chosen') }}
        </p>
        <template v-if="closed">
          <p class="warn"><TriangleAlert :size="18" aria-hidden="true" />{{ $t('create.pack.closed_chosen') }}</p>
          <ol class="steps">
            <li>
              <a
                :href="`https://www.curseforge.com/minecraft/modpacks/${chosen.slug}/files/${versionId}`"
                target="_blank"
                rel="noopener noreferrer"
                >{{ $t('create.pack.zip_download') }}</a
              >
            </li>
            <li>{{ $t('create.pack.zip_send') }}</li>
          </ol>
        </template>
        <!-- CurseForge needs to know which modpack a zip is: its file comes after the choice. -->
        <PackFile
          v-if="chosen.source === 'curseforge'"
          :key="chosen.slug"
          v-model="upload"
          v-model:uploading="uploading"
          source="curseforge"
          :required="closed"
          :error="errors['pack.upload']"
        />
      </div>
    </div>

    <div v-else class="field">
      <label class="label" for="f-pack-search">{{ $t('create.pack.label') }}</label>
      <div class="search">
        <Search :size="18" aria-hidden="true" />
        <input
          id="f-pack-search"
          ref="searchInput"
          v-model="query"
          type="search"
          name="pack-search"
          autocomplete="off"
          spellcheck="false"
          :placeholder="$t('create.pack.search_placeholder')"
          :aria-invalid="refError ? 'true' : undefined"
          @input="typed"
          @change="search"
          @keydown.enter.prevent="search"
        />
      </div>
      <div class="results" aria-live="polite" :aria-busy="searching">
        <p v-if="refError" class="error" data-test="error-pack-ref">{{ refError }}</p>
        <BaseButton v-if="down" data-test="pack-retry" @click="search">{{ $t('create.pack.retry') }}</BaseButton>
        <p v-else-if="searching && !hits" class="hint">{{ $t('create.pack.searching') }}</p>
        <p v-else-if="hits && !hits.length" class="hint" data-test="pack-none">
          {{ $t('create.pack.none', { source: $t(`mods.source.${source}`), q: searched }) }}
        </p>
        <p v-else-if="!hits && !refError" class="hint">{{ $t('create.pack.search_hint') }}</p>
        <ul v-if="hits?.length" class="hits">
          <li v-for="h in showAll ? hits : hits.slice(0, SHOWN)" :key="h.projectId" data-test="pack-hit">
            <img v-if="h.iconUrl" class="icon" :src="h.iconUrl" alt="" loading="lazy" width="48" height="48" />
            <span v-else class="icon placeholder" aria-hidden="true">{{ h.title.charAt(0) }}</span>
            <div class="body">
              <p>
                <strong>{{ h.title }}</strong> <span v-if="h.author" class="hint">{{ $t('mods.by', { authors: h.author }) }}</span>
              </p>
              <p class="hint clamp">{{ h.description }}</p>
              <p class="hint">{{ $t('mods.downloads', { n: number(h.downloads, 0) }) }}</p>
              <p v-if="warning(h)" class="warn"><TriangleAlert :size="18" aria-hidden="true" />{{ warning(h) }}</p>
            </div>
            <BaseButton class="side" data-test="pack-pick" :aria-label="$t('create.pack.pick_named', { name: h.title })" @click="pick(h)">
              {{ $t('create.pack.pick') }}
            </BaseButton>
          </li>
        </ul>
        <BaseButton v-if="hits && hits.length > SHOWN && !showAll" data-test="pack-more" @click="showAll = true">
          {{ $t('create.pack.more') }}
        </BaseButton>
      </div>
    </div>

    <PackFile
      v-if="byHand || (!chosen && source === 'modrinth')"
      :key="source"
      v-model="upload"
      v-model:uploading="uploading"
      :source="source"
      :required="false"
      :error="errors['pack.upload']"
    />
  </div>
</template>

<style scoped>
.picker {
  display: flex;
  flex-direction: column;
  gap: var(--s-5);
  container-type: inline-size;
}
.field,
.results {
  display: flex;
  flex-direction: column;
  gap: 6px;
  min-width: 0;
}
.results > :deep(.btn) {
  align-self: flex-start;
}
.label {
  font-size: var(--fs-sm);
  font-weight: 700;
}
.hint {
  color: var(--ink-2);
  font-size: var(--fs-sm);
}
.error {
  color: var(--bad);
  font-size: var(--fs-sm);
  font-weight: 700;
}
.warn {
  display: flex;
  gap: 6px;
  color: var(--warn);
  font-size: var(--fs-sm);
  font-weight: 700;
}
.warn svg {
  flex: none;
  margin-top: 1px;
}
.segmented {
  display: inline-flex;
  width: fit-content;
  padding: 3px;
  border: 1px solid var(--line-strong);
  border-radius: var(--r-control);
}
.segmented label {
  padding: var(--s-2) var(--s-4);
  border-radius: calc(var(--r-control) - 3px);
  font-weight: 700;
  cursor: pointer;
}
.segmented label.on {
  background: var(--ink);
  color: var(--surface);
}
.segmented label:has(input:focus-visible) {
  outline: 3px solid var(--action-ring);
}
.segmented input {
  position: absolute;
  opacity: 0;
  pointer-events: none;
}
.search {
  position: relative;
}
.search svg {
  position: absolute;
  top: 13px;
  left: var(--s-4);
  color: var(--ink-2);
}
.search input,
select {
  width: 100%;
  min-height: 44px;
  padding: 0 var(--s-4);
  border: 1px solid var(--line-strong);
  border-radius: var(--r-control);
  background: var(--surface);
  color: var(--ink);
  font: 500 var(--fs-md) var(--font);
}
.search input {
  padding-left: calc(var(--s-4) + 26px);
}
select {
  font-weight: 600;
}
.search input[aria-invalid='true'],
select[aria-invalid='true'] {
  border-color: var(--bad);
}
.search input:focus-visible,
select:focus-visible {
  border-color: var(--action);
  outline: 3px solid var(--action-ring);
  outline-offset: 0;
}
.hits {
  margin: 0;
  padding: 0;
  list-style: none;
}
.results[aria-busy='true'] .hits {
  opacity: 0.5;
}
.hits li,
.head {
  display: grid;
  grid-template-columns: 48px minmax(0, 1fr) auto;
  align-items: center;
  gap: var(--s-3);
}
.hits li {
  padding: var(--s-3) 0;
}
.hits li + li {
  border-top: 1px solid var(--line);
}
.icon {
  width: 48px;
  height: 48px;
  border-radius: var(--r-control);
  object-fit: cover;
}
.placeholder {
  display: grid;
  place-items: center;
  background: var(--surface-sunk-hover);
  color: var(--ink-2);
  font-weight: 800;
}
.body {
  min-width: 0;
  overflow-wrap: anywhere;
}
.clamp {
  display: -webkit-box;
  overflow: hidden;
  -webkit-box-orient: vertical;
  -webkit-line-clamp: 2;
  line-clamp: 2;
}
.chosen {
  display: flex;
  flex-direction: column;
  gap: var(--s-4);
  padding: var(--s-4);
  border-radius: var(--r-control);
  background: var(--surface-sunk);
}
/* On the sunk block, state text and secondary buttons need the contrast of ink and surface. */
.chosen .warn {
  color: var(--ink);
}
.chosen .lifted {
  align-self: flex-start;
  background: var(--surface);
}
.steps {
  display: flex;
  flex-direction: column;
  gap: var(--s-2);
  margin: 0;
  padding-left: var(--s-5);
}
@container (max-width: 480px) {
  .hits li {
    align-items: start;
  }
  .hits li,
  .head {
    grid-template-columns: 48px minmax(0, 1fr);
  }
  .side {
    grid-column: 2;
    justify-self: start;
  }
}
</style>
