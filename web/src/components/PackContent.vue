<script setup lang="ts">
import { computed, nextTick, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { Search } from 'lucide-vue-next'
import { importMod, setPackModEnabled, type InstalledMod, type PackMod, type PackView } from '@/api/mods'
import { useErrorText } from '@/composables/errors'
import { useFormat } from '@/composables/format'
import BaseButton from './BaseButton.vue'
import InlineConfirm from './InlineConfirm.vue'

// Every mod of the server's modpack and what became of it: problems first, then
// the mods left out, then the rest folded away.
const props = defineProps<{ serverId: string; pack: PackView; installed: InstalledMod[]; title?: string; source?: string }>()
const emit = defineEmits<{ changed: []; search: [name: string] }>()
const { t } = useI18n()
const { list } = useFormat()
const errorText = useErrorText()

const PROBLEMS = ['failed', 'missing', 'ready']
const problems = computed(() => props.pack.mods.filter((m) => PROBLEMS.includes(m.status)))
// Left out by slug without a CurseForge key: no pack line to show it on.
const excludedOnly = computed(() => props.pack.excluded.filter((x) => !props.pack.mods.some((m) => exKey(m) === exKey(x))))
const excluded = computed(() => props.pack.mods.filter((m) => m.status === 'excluded'))
const rest = computed(() => props.pack.mods.filter((m) => m.status !== 'excluded' && !PROBLEMS.includes(m.status)))
const installedCount = computed(() => props.pack.mods.filter((m) => m.status === 'installed').length)

const query = ref('')
const shown = computed(() => {
  const q = query.value.trim().toLowerCase()
  return q ? rest.value.filter((m) => m.name.toLowerCase().includes(q) || m.fileName.toLowerCase().includes(q)) : rest.value
})

/** A row's key: its project, else its file (jars carried in the zip, files hosted elsewhere). */
const keyOf = (m: PackMod) => m.projectId || `file:${m.fileName}`
/** What an exclusion names: the project, or the file of a jar carried in the zip. */
const exKey = (m: { projectId: string; fileName?: string; bundled?: boolean }) => (m.bundled ? (m.fileName ?? '') : m.projectId)
const canExclude = (m: PackMod) => exKey(m) !== ''
const dependents = (m: PackMod) => (m.file ? (props.installed.find((i) => i.file === m.file)?.dependencyOf ?? []) : [])
const idOf = (m: PackMod) => `pack-file-${problems.value.indexOf(m)}`

// The import went through but did not fill the gap: told on the row like an error.
class Mismatch extends Error {}

// One action at a time; its message shows on its row ("" for the card).
const busy = ref('')
const confirming = ref('')
const message = ref<{ row: string; text: string; error: boolean } | null>(null)
const heading = ref<HTMLElement | null>(null)
async function act(row: string, key: string, f: () => Promise<string | void>) {
  if (busy.value) return
  busy.value = key
  message.value = null
  try {
    const done = await f()
    if (confirming.value === key) confirming.value = ''
    if (done) message.value = { row, text: done, error: false }
    emit('changed')
    // The row moves to another list: keep the keyboard on the card.
    await nextTick()
    heading.value?.focus()
  } catch (e) {
    message.value = { row, text: e instanceof Mismatch ? e.message : errorText(e), error: true }
    if (e instanceof Mismatch) emit('changed')
  } finally {
    busy.value = ''
  }
}
const setEnabled = (m: Parameters<typeof exKey>[0], row: string, enabled: boolean) =>
  act(row, `e${exKey(m)}`, () => setPackModEnabled(props.serverId, exKey(m), enabled))
const messageFor = (row: string) => (message.value?.row === row ? message.value : null)

function excludeQuestion(m: PackMod) {
  const deps = dependents(m)
  const q = t('mods.pack.exclude_question', { name: m.name })
  return deps.length ? `${q} ${t('mods.needed_by', { list: list(deps) }, deps.length)} ${t('mods.pack.may_not_start')}` : q
}
// The exclusion goes straight through unless another mod needs this one.
function askExclude(m: PackMod) {
  if (dependents(m).length) confirming.value = `e${exKey(m)}`
  else void setEnabled(m, keyOf(m), false)
}

// A file for a mod the image could not get: it only helps if it is that file.
async function upload(m: PackMod, ev: Event) {
  const input = ev.target as HTMLInputElement
  const file = input.files?.[0]
  input.value = ''
  if (!file) return
  await act(keyOf(m), `f${keyOf(m)}`, async () => {
    const got = await importMod(props.serverId, file)
    const filled = got.find((g) => g.folder === 'downloads' && g.file === m.fileName)
    if (filled) return t('mods.pack.filled', { file: filled.file })
    throw new Mismatch(t('mods.pack.not_filled', { files: list(got.map((g) => g.file)), file: m.fileName }))
  })
}

const slug = ref('')
async function excludeSlug() {
  const s = slug.value.trim().toLowerCase()
  if (!s) return
  await act('', `e${s}`, () => setPackModEnabled(props.serverId, s, false))
  if (!message.value?.error) slug.value = ''
}
</script>

<template>
  <section class="card pack" aria-labelledby="mods-pack" data-test="pack-content">
    <h2 id="mods-pack" ref="heading" tabindex="-1">{{ title ? $t('mods.pack.title_of', { title }) : $t('mods.pack.title') }}</h2>
    <p v-if="pack.unavailable" class="meta" data-test="pack-unavailable">
      {{ $t(`mods.pack.unavailable.${pack.unavailable}`) }}
      <RouterLink v-if="pack.unavailable === 'cf_key'" to="/settings">{{ $t('mods.pack.settings') }}</RouterLink>
    </p>
    <p v-else class="meta" data-test="pack-count">{{ $t('mods.pack.count', { n: pack.mods.length, installed: installedCount }) }}</p>

    <template v-if="problems.length">
      <h3>{{ $t('mods.pack.problems', { n: problems.length }) }}</h3>
      <ul class="rows" data-test="pack-problems">
        <li v-for="m in problems" :key="keyOf(m)" class="row" :data-status="m.status" data-test="pack-row">
          <div class="body">
            <p class="name">
              <a v-if="m.pageUrl" :href="m.pageUrl" target="_blank" rel="noopener noreferrer">{{ m.name || m.fileName }}</a>
              <strong v-else>{{ m.name || m.fileName }}</strong>
              <span class="tag" :class="m.status">{{ $t(`mods.pack.status.${m.status}`) }}</span>
            </p>
            <p class="meta">{{ $t(`mods.pack.help.${m.status}`, { file: m.fileName }) }}</p>
            <p v-if="!canExclude(m)" class="meta">{{ $t('mods.pack.not_excludable') }}</p>
            <button
              v-if="m.status !== 'ready' && m.name"
              type="button"
              class="text-btn"
              data-test="pack-search"
              @click="emit('search', m.name)"
            >
              {{ $t('mods.pack.search_modrinth', { name: m.name }) }}
            </button>
          </div>
          <div class="actions">
            <!-- Only the image of a CurseForge pack takes a file from downloads/. -->
            <template v-if="m.status !== 'ready' && source === 'curseforge'">
              <input
                :id="idOf(m)"
                class="file-input"
                type="file"
                accept=".jar,.zip"
                data-test="pack-import"
                :disabled="!!busy"
                @change="upload(m, $event)"
              />
              <label :for="idOf(m)" class="file-button">
                {{ busy === `f${keyOf(m)}` ? $t('mods.import.sending') : $t('mods.pack.import') }}
              </label>
            </template>
            <BaseButton
              v-if="canExclude(m)"
              data-test="pack-exclude"
              :loading="busy === `e${exKey(m)}`"
              :disabled="!!busy"
              @click="askExclude(m)"
            >
              {{ $t('mods.pack.exclude') }}
            </BaseButton>
          </div>
          <InlineConfirm
            v-if="canExclude(m) && confirming === `e${exKey(m)}`"
            class="confirm"
            :question="excludeQuestion(m)"
            :confirm="$t('mods.pack.exclude')"
            :busy="busy === `e${exKey(m)}`"
            @ok="setEnabled(m, keyOf(m), false)"
            @cancel="confirming = ''"
          />
          <p
            v-if="messageFor(keyOf(m))"
            class="note"
            :class="{ error: messageFor(keyOf(m))?.error }"
            role="status"
            data-test="pack-message"
          >
            {{ messageFor(keyOf(m))?.text }}
          </p>
        </li>
      </ul>
    </template>

    <template v-if="excluded.length || excludedOnly.length">
      <h3>{{ $t('mods.pack.excluded', { n: excluded.length + excludedOnly.length }) }}</h3>
      <ul class="rows" data-test="pack-excluded">
        <li v-for="x in [...excluded, ...excludedOnly]" :key="exKey(x)" class="row" data-status="excluded" data-test="pack-row">
          <div class="body">
            <p class="name">
              <a v-if="'pageUrl' in x && x.pageUrl" :href="x.pageUrl" target="_blank" rel="noopener noreferrer">{{ x.name }}</a>
              <strong v-else>{{ x.name || exKey(x) }}</strong>
            </p>
            <p class="meta">{{ $t('mods.pack.help.excluded') }}</p>
          </div>
          <BaseButton data-test="pack-include" :loading="busy === `e${exKey(x)}`" :disabled="!!busy" @click="setEnabled(x, exKey(x), true)">
            {{ $t('mods.pack.include') }}
          </BaseButton>
          <p v-if="messageFor(exKey(x))" class="note error" role="status">{{ messageFor(exKey(x))?.text }}</p>
        </li>
      </ul>
    </template>

    <form v-if="pack.unavailable === 'cf_key'" class="field-row" data-test="pack-slug" @submit.prevent="excludeSlug">
      <label class="visually-hidden" for="pack-slug">{{ $t('mods.pack.slug_label') }}</label>
      <input id="pack-slug" v-model="slug" autocomplete="off" spellcheck="false" :placeholder="$t('mods.pack.slug_placeholder')" />
      <BaseButton type="submit" :loading="!!busy && busy === `e${slug.trim().toLowerCase()}`" :disabled="!slug.trim() || !!busy">
        {{ $t('mods.pack.exclude') }}
      </BaseButton>
    </form>

    <details v-if="rest.length" class="rest" data-test="pack-rest">
      <summary>{{ $t('mods.pack.rest', { n: rest.length }, rest.length) }}</summary>
      <div class="field-row search">
        <Search class="field-icon" :size="18" aria-hidden="true" />
        <label class="visually-hidden" for="pack-search">{{ $t('mods.pack.search') }}</label>
        <input id="pack-search" v-model="query" type="search" autocomplete="off" :placeholder="$t('mods.pack.search')" />
      </div>
      <ul class="rows">
        <li v-for="m in shown" :key="keyOf(m)" class="row" :data-status="m.status" data-test="pack-row">
          <div class="body">
            <p class="name">
              <a v-if="m.pageUrl" :href="m.pageUrl" target="_blank" rel="noopener noreferrer">{{ m.name || m.fileName }}</a>
              <strong v-else>{{ m.name || m.fileName }}</strong>
              <span v-if="m.status !== 'installed'" class="tag">{{ $t(`mods.pack.status.${m.status}`) }}</span>
              <span v-if="m.bundled" class="tag">{{ $t('mods.pack.bundled') }}</span>
            </p>
            <p class="meta">{{ m.file || m.fileName }}</p>
            <p v-if="dependents(m).length" class="meta" data-test="pack-needed-by">
              {{ $t('mods.dependency_of', { list: list(dependents(m)) }) }}
            </p>
          </div>
          <button v-if="canExclude(m)" type="button" class="text-btn" data-test="pack-exclude" :disabled="!!busy" @click="askExclude(m)">
            {{ $t('mods.pack.exclude') }}
          </button>
          <InlineConfirm
            v-if="canExclude(m) && confirming === `e${exKey(m)}`"
            class="confirm"
            :question="excludeQuestion(m)"
            :confirm="$t('mods.pack.exclude')"
            :busy="busy === `e${exKey(m)}`"
            @ok="setEnabled(m, keyOf(m), false)"
            @cancel="confirming = ''"
          />
          <p v-if="messageFor(keyOf(m))" class="note error" role="status">{{ messageFor(keyOf(m))?.text }}</p>
        </li>
      </ul>
      <p v-if="!shown.length" class="meta">{{ $t('mods.pack.no_match') }}</p>
    </details>
    <p v-if="messageFor('')" class="note" :class="{ error: messageFor('')?.error }" role="alert" data-test="pack-error">
      {{ messageFor('')?.text }}
    </p>
  </section>
</template>

<style scoped>
h2 {
  font-size: var(--fs-lg);
  font-weight: 800;
}
h2:focus {
  outline: none;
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
.row .confirm,
.row .note {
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
.rest summary {
  width: fit-content;
  padding: var(--s-3) 0;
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
.note {
  color: var(--ok);
  font-size: var(--fs-sm);
  font-weight: 700;
}
.note.error {
  color: var(--bad);
}
</style>
