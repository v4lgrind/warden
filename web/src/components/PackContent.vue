<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { Search } from 'lucide-vue-next'
import { importMod, setPackModEnabled, type InstalledMod, type PackMod, type PackView } from '@/api/mods'
import { useErrorText } from '@/composables/errors'
import BaseButton from './BaseButton.vue'
import InlineConfirm from './InlineConfirm.vue'

// Every mod of the server's modpack and what became of it: problems first, then
// the mods left out, then the rest folded away.
const props = defineProps<{ serverId: string; pack: PackView; installed: InstalledMod[] }>()
const emit = defineEmits<{ changed: [] }>()
const { t, locale } = useI18n()
const errorText = useErrorText()

const PROBLEMS = ['failed', 'missing', 'ready']
const problems = computed(() => props.pack.mods.filter((m) => PROBLEMS.includes(m.status)))
// Left out by slug without a CurseForge key: no pack line to show it on.
const excludedOnly = computed(() => props.pack.excluded.filter((x) => !props.pack.mods.some((m) => m.projectId === x.projectId)))
const excluded = computed(() => props.pack.mods.filter((m) => m.status === 'excluded'))
const rest = computed(() => props.pack.mods.filter((m) => m.status !== 'excluded' && !PROBLEMS.includes(m.status)))
const installedCount = computed(() => props.pack.mods.filter((m) => m.status === 'installed').length)

const query = ref('')
const shown = computed(() => {
  const q = query.value.trim().toLowerCase()
  return q ? rest.value.filter((m) => m.name.toLowerCase().includes(q) || m.fileName.toLowerCase().includes(q)) : rest.value
})

const busy = ref('')
const confirming = ref('')
const error = ref('')
async function act(key: string, f: () => Promise<unknown>) {
  busy.value = key
  error.value = ''
  try {
    await f()
    confirming.value = ''
    emit('changed')
  } catch (e) {
    error.value = errorText(e)
  } finally {
    busy.value = ''
  }
}
const setEnabled = (projectId: string, enabled: boolean) => act(projectId, () => setPackModEnabled(props.serverId, projectId, enabled))

const listOf = (names: string[]) => new Intl.ListFormat(locale.value, { type: 'conjunction' }).format(names)
function excludeQuestion(m: PackMod) {
  const q = t('mods.pack.exclude_question', { name: m.name })
  const deps = props.installed.find((i) => i.file === m.file)?.dependencyOf ?? []
  return deps.length ? `${q} ${t('mods.needed_by', { list: listOf(deps) }, deps.length)}` : q
}
// The exclusion goes straight through unless another mod needs this one.
function askExclude(m: PackMod) {
  if (props.installed.find((i) => i.file === m.file)?.dependencyOf.length) confirming.value = `x${m.projectId}`
  else void setEnabled(m.projectId, false)
}

async function upload(m: PackMod, ev: Event) {
  const input = ev.target as HTMLInputElement
  const file = input.files?.[0]
  input.value = ''
  if (file) await act(`f${m.projectId}`, () => importMod(props.serverId, file))
}

const slug = ref('')
async function excludeSlug() {
  const s = slug.value.trim().toLowerCase()
  if (!s) return
  await act('slug', () => setPackModEnabled(props.serverId, s, false))
  if (!error.value) slug.value = ''
}

const canExclude = (m: PackMod) => !m.bundled && m.projectId !== ''
</script>

<template>
  <section class="card pack" aria-labelledby="mods-pack" data-test="pack-content">
    <h2 id="mods-pack">{{ $t('mods.pack.title') }}</h2>
    <p v-if="pack.unavailable" class="meta" data-test="pack-unavailable">
      {{ $t(`mods.pack.unavailable.${pack.unavailable}`) }}
      <RouterLink v-if="pack.unavailable === 'cf_key'" to="/settings">{{ $t('mods.pack.settings') }}</RouterLink>
    </p>
    <p v-else class="meta" data-test="pack-count">{{ $t('mods.pack.count', { n: pack.mods.length, installed: installedCount }) }}</p>

    <ul v-if="problems.length" class="rows" data-test="pack-problems">
      <li v-for="m in problems" :key="m.projectId || m.fileName" class="row" :data-status="m.status" data-test="pack-row">
        <div class="body">
          <p class="name">
            <a v-if="m.pageUrl" :href="m.pageUrl" target="_blank" rel="noopener noreferrer">{{ m.name || m.fileName }}</a>
            <strong v-else>{{ m.name || m.fileName }}</strong>
            <span class="tag" :class="m.status">{{ $t(`mods.pack.status.${m.status}`) }}</span>
          </p>
          <p class="meta">{{ $t(`mods.pack.help.${m.status}`, { file: m.fileName }) }}</p>
        </div>
        <div v-if="m.status !== 'ready'" class="actions">
          <input
            :id="`pack-file-${m.projectId}`"
            class="file-input"
            type="file"
            accept=".jar,.zip"
            data-test="pack-import"
            @change="upload(m, $event)"
          />
          <label :for="`pack-file-${m.projectId}`" class="file-button" :aria-busy="busy === `f${m.projectId}`">
            {{ $t('mods.pack.import') }}
          </label>
          <BaseButton v-if="canExclude(m)" data-test="pack-exclude" :loading="busy === m.projectId" @click="askExclude(m)">
            {{ $t('mods.pack.exclude') }}
          </BaseButton>
        </div>
        <InlineConfirm
          v-if="canExclude(m) && confirming === `x${m.projectId}`"
          class="confirm"
          :question="excludeQuestion(m)"
          :confirm="$t('mods.pack.exclude')"
          :busy="busy === m.projectId"
          @ok="setEnabled(m.projectId, false)"
          @cancel="confirming = ''"
        />
      </li>
    </ul>

    <template v-if="excluded.length || excludedOnly.length">
      <h3>{{ $t('mods.pack.excluded', { n: excluded.length + excludedOnly.length }) }}</h3>
      <ul class="rows" data-test="pack-excluded">
        <li v-for="m in excluded" :key="m.projectId" class="row" data-status="excluded" data-test="pack-row">
          <div class="body">
            <p class="name">
              <a v-if="m.pageUrl" :href="m.pageUrl" target="_blank" rel="noopener noreferrer">{{ m.name }}</a>
              <strong v-else>{{ m.name }}</strong>
            </p>
            <p class="meta">{{ $t('mods.pack.help.excluded') }}</p>
          </div>
          <BaseButton data-test="pack-include" :loading="busy === m.projectId" @click="setEnabled(m.projectId, true)">
            {{ $t('mods.pack.include') }}
          </BaseButton>
        </li>
        <li v-for="x in excludedOnly" :key="x.projectId" class="row" data-status="excluded" data-test="pack-row">
          <div class="body">
            <p class="name">
              <strong>{{ x.name || x.projectId }}</strong>
            </p>
            <p class="meta">{{ $t('mods.pack.help.excluded') }}</p>
          </div>
          <BaseButton data-test="pack-include" :loading="busy === x.projectId" @click="setEnabled(x.projectId, true)">
            {{ $t('mods.pack.include') }}
          </BaseButton>
        </li>
      </ul>
    </template>

    <form v-if="pack.unavailable === 'cf_key'" class="field-row" data-test="pack-slug" @submit.prevent="excludeSlug">
      <label class="visually-hidden" for="pack-slug">{{ $t('mods.pack.slug_label') }}</label>
      <input id="pack-slug" v-model="slug" autocomplete="off" spellcheck="false" :placeholder="$t('mods.pack.slug_placeholder')" />
      <BaseButton type="submit" :loading="busy === 'slug'" :disabled="!slug.trim()">{{ $t('mods.pack.exclude') }}</BaseButton>
    </form>

    <details v-if="rest.length" class="rest" data-test="pack-rest">
      <summary>{{ $t('mods.pack.rest', { n: rest.length }) }}</summary>
      <div class="field-row search">
        <Search class="field-icon" :size="18" aria-hidden="true" />
        <label class="visually-hidden" for="pack-search">{{ $t('mods.pack.search') }}</label>
        <input id="pack-search" v-model="query" type="search" autocomplete="off" :placeholder="$t('mods.pack.search')" />
      </div>
      <ul class="rows">
        <li v-for="m in shown" :key="m.projectId || m.fileName" class="row" :data-status="m.status" data-test="pack-row">
          <div class="body">
            <p class="name">
              <a v-if="m.pageUrl" :href="m.pageUrl" target="_blank" rel="noopener noreferrer">{{ m.name || m.fileName }}</a>
              <strong v-else>{{ m.name || m.fileName }}</strong>
              <span v-if="m.status !== 'installed'" class="tag">{{ $t(`mods.pack.status.${m.status}`) }}</span>
              <span v-if="m.bundled" class="tag">{{ $t('mods.pack.bundled') }}</span>
            </p>
            <p class="meta">{{ m.file || m.fileName }}</p>
          </div>
          <button
            v-if="canExclude(m)"
            type="button"
            class="text-btn"
            data-test="pack-exclude"
            :disabled="busy === m.projectId"
            @click="askExclude(m)"
          >
            {{ $t('mods.pack.exclude') }}
          </button>
          <InlineConfirm
            v-if="canExclude(m) && confirming === `x${m.projectId}`"
            class="confirm"
            :question="excludeQuestion(m)"
            :confirm="$t('mods.pack.exclude')"
            :busy="busy === m.projectId"
            @ok="setEnabled(m.projectId, false)"
            @cancel="confirming = ''"
          />
        </li>
      </ul>
      <p v-if="!shown.length" class="meta">{{ $t('mods.pack.no_match') }}</p>
    </details>
    <p v-if="error" class="error" role="alert" data-test="pack-error">{{ error }}</p>
  </section>
</template>

<style scoped>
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
.meta a {
  color: var(--ink);
  font-weight: 700;
}
.rows {
  display: flex;
  flex-direction: column;
  margin: 0;
  padding: 0;
  list-style: none;
}
.row {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: var(--s-3);
  padding: var(--s-3) 0;
  border-top: 1px solid var(--line);
}
.row .confirm {
  flex-basis: 100%;
}
.body {
  flex: 1 1 16rem;
  display: flex;
  flex-direction: column;
  gap: 2px;
  min-width: 0;
  overflow-wrap: anywhere;
}
.name {
  display: flex;
  flex-wrap: wrap;
  align-items: baseline;
  gap: var(--s-2);
}
.name a {
  color: var(--ink);
  font-weight: 700;
}
.tag {
  padding: 0 var(--s-2);
  border-radius: var(--r-pill, 999px);
  background: var(--surface-sunk);
  color: var(--ink-2);
  font-size: var(--fs-sm);
  font-weight: 700;
}
.tag.failed,
.tag.missing {
  background: var(--bad-tint);
  color: var(--bad);
}
.tag.ready {
  background: var(--ok-tint);
  color: var(--ok);
}
.actions {
  display: flex;
  flex-wrap: wrap;
  justify-content: flex-end;
  gap: var(--s-2);
}
.file-input {
  position: absolute;
  width: 1px;
  height: 1px;
  opacity: 0;
}
.file-button {
  display: inline-flex;
  align-items: center;
  min-height: 44px;
  padding: 0 var(--s-5);
  border-radius: var(--r-control);
  background: var(--surface-sunk);
  color: var(--ink);
  font: 700 var(--fs-md) / 1 var(--font);
  cursor: pointer;
}
.file-button:hover {
  background: var(--surface-sunk-hover);
}
.file-input:focus-visible + .file-button {
  outline: 3px solid var(--action-ring);
  outline-offset: 2px;
}
.rest summary {
  width: fit-content;
  min-height: 44px;
  display: flex;
  align-items: center;
  font-weight: 700;
  cursor: pointer;
}
.field-row {
  position: relative;
  display: flex;
  gap: var(--s-2);
}
.search {
  margin-bottom: var(--s-2);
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
.search input {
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
.text-btn {
  min-height: 44px;
  padding: 0;
  border: 0;
  background: none;
  color: var(--action);
  font: 700 var(--fs-sm) var(--font);
  text-decoration: underline;
  text-underline-offset: 2px;
  cursor: pointer;
}
.text-btn:focus-visible {
  outline: 3px solid var(--action-ring);
  outline-offset: 2px;
}
.error {
  color: var(--bad);
  font-size: var(--fs-sm);
  font-weight: 700;
}
</style>
