<script setup lang="ts">
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import { ArrowLeft } from 'lucide-vue-next'
import { api, ApiError } from '@/api/client'
import type { PackInput } from '@/api/modpacks'
import { useServersStore } from '@/stores/servers'
import { useErrorText } from '@/composables/errors'
import BaseButton from '@/components/BaseButton.vue'
import PackPicker from '@/components/PackPicker.vue'
import TextField from '@/components/TextField.vue'
import ScheduleEditor from '@/components/ScheduleEditor.vue'
import ConfigField from '@/components/config/ConfigField.vue'
import { useConfigText } from '@/composables/configText'
import { WORLD_FIELDS, worldChanges } from '@/domain/world'
import { describeSchedule, weekday } from '@/domain/schedule'
import { usePhrase } from '@/composables/phrase'

interface VersionList {
  latest: string
  versions: { id: string; type: 'release' | 'snapshot' }[]
}
interface Defaults {
  memoryMb: Record<string, number>
  port: number
  backupSchedule: string
  backupKeep: number
  cfKey: boolean
}

const { t, locale } = useI18n()
const phrase = usePhrase()
const router = useRouter()
const store = useServersStore()
const errorText = useErrorText()
const configText = useConfigText()

const TYPES = ['vanilla', 'paper', 'fabric', 'neoforge'] as const
type ServerType = (typeof TYPES)[number]
// An empty server of a type, or a modpack (which brings its own loader and version).
const start = ref<'empty' | 'modpack'>('empty')
const fromPack = computed(() => start.value === 'modpack')
const effectiveType = computed(() => (fromPack.value ? 'modpack' : type.value))
const type = ref<ServerType>('vanilla')
const defaults = ref<Defaults | null>(null)
const name = ref('')
const version = ref('')
const versions = ref<VersionList['versions']>([])
const snapshots = ref(false)
const memoryGb = ref<string | number>('2')
const port = ref<string | number>('')
const eula = ref(false)
const errors = ref<Record<string, string>>({})
const formError = ref('')
const busy = ref(false)
const loading = ref(true)
// Automatic backups: on by default (every night at 4:00), changed here if wanted.
const backupSpec = ref('0 4 * * *')
const backupKeep = ref(7)
const editBackups = ref(false)
// World options: Minecraft's defaults unless changed here; fixed once generated.
const world = reactive<Record<string, string>>(Object.fromEntries(WORLD_FIELDS.map((f) => [f.key, f.default])))
const editWorld = ref(false)
const worldSummary = computed(() => {
  const parts = [configText.value('props', 'level-type', world['level-type'] ?? '')]
  if (world.hardcore === 'true') parts.push(t('create.world_hardcore'))
  if (world['generate-structures'] === 'false') parts.push(t('create.world_no_structures'))
  const seed = (world['level-seed'] ?? '').trim()
  parts.push(seed ? t('create.world_seed', { seed }) : t('create.world_seed_random'))
  return t('create.world_summary', { parts: parts.join(', ') })
})
const backupSummary = computed(() =>
  backupSpec.value === ''
    ? t('create.backups_off')
    : t(
        'create.backups_summary',
        {
          when: phrase(describeSchedule(backupSpec.value, (d) => weekday(locale.value, d))),
          keep: backupKeep.value,
        },
        backupKeep.value,
      ),
)

// Modpack: found, chosen and versioned in PackPicker, which says what is missing.
const pack = ref<PackInput | null>(null)
const packWhy = ref('')

const canSubmit = computed(
  () =>
    eula.value && name.value.trim() !== '' && (fromPack.value ? pack.value !== null : version.value !== '') && !busy.value,
)
// API field → form field
const FIELD: Record<string, string> = { memoryMb: 'memory', file: 'pack.upload' }

async function loadVersions() {
  try {
    // A CurseForge pack asks for its Minecraft version among the stable releases.
    const path =
      fromPack.value || type.value === 'vanilla'
        ? snapshots.value && !fromPack.value
          ? '/api/versions?snapshots=1'
          : '/api/versions'
        : `/api/versions?type=${type.value}`
    const list = await api<VersionList>('GET', path)
    versions.value = list.versions
    if (!fromPack.value && !list.versions.some((v) => v.id === version.value)) version.value = list.latest
  } catch (e) {
    formError.value = errorText(e)
  }
}

onMounted(async () => {
  try {
    const [, d] = await Promise.all([loadVersions(), api<Defaults>('GET', '/api/servers/defaults')])
    defaults.value = d
    memoryGb.value = String((d.memoryMb[effectiveType.value] ?? 2048) / 1024)
    port.value = String(d.port)
    backupSpec.value = d.backupSchedule ?? backupSpec.value
    backupKeep.value = d.backupKeep ?? backupKeep.value
  } catch (e) {
    formError.value = errorText(e)
  } finally {
    loading.value = false
  }
})
watch(snapshots, loadVersions)
watch(effectiveType, async (t) => {
  snapshots.value = false
  version.value = ''
  if (defaults.value) memoryGb.value = String((defaults.value.memoryMb[t] ?? 2048) / 1024)
  await loadVersions()
})

async function submit() {
  if (!canSubmit.value) return
  errors.value = {}
  formError.value = ''
  busy.value = true
  try {
    const modpack = fromPack.value
    const created = await store.create({
      name: name.value.trim(),
      type: effectiveType.value,
      version: modpack ? '' : version.value,
      ...(modpack && pack.value ? { pack: pack.value } : {}),
      memoryMb: Math.round(Number(String(memoryGb.value).replace(',', '.')) * 1024),
      port: Number(port.value),
      eula: eula.value,
      backupSchedule: backupSpec.value,
      backupKeep: backupKeep.value,
      ...(Object.keys(worldChanges(world)).length ? { world: worldChanges(world) } : {}),
    })
    await router.push(`/servers/${created.id}`)
  } catch (e) {
    if (e instanceof ApiError && e.field) {
      errors.value[FIELD[e.field] ?? e.field] = errorText(e)
      if (e.field.startsWith('world.')) editWorld.value = true
    } else formError.value = errorText(e)
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <main class="page">
    <RouterLink to="/" class="back">
      <ArrowLeft :size="18" aria-hidden="true" />
      {{ $t('nav.servers') }}
    </RouterLink>
    <form class="card" novalidate :aria-busy="loading" @submit.prevent="submit">
      <h1>{{ $t('create.title') }}</h1>
      <p class="lead">{{ $t('create.lead') }}</p>

      <fieldset class="segmented start" data-test="start">
        <legend class="visually-hidden">{{ $t('create.start.label') }}</legend>
        <label v-for="st in ['empty', 'modpack'] as const" :key="st" :class="{ on: start === st }">
          <input v-model="start" type="radio" name="start" :value="st" />
          {{ $t(`create.start.${st}`) }}
        </label>
      </fieldset>

      <div v-if="!fromPack" class="field">
        <p id="type-label" class="field-label">{{ $t('create.type') }}</p>
        <fieldset class="segmented type-choice" aria-labelledby="type-label">
          <label v-for="tp in TYPES" :key="tp" :class="{ on: type === tp }">
            <input v-model="type" type="radio" name="type" :value="tp" />
            {{ $t(`type.${tp}`) }}
          </label>
        </fieldset>
      </div>

      <TextField v-model="name" name="name" :label="$t('create.name')" :hint="$t('create.name_hint')" :error="errors.name" />

      <PackPicker
        v-if="fromPack"
        v-model="pack"
        v-model:why="packWhy"
        :cf-key="defaults?.cfKey ?? false"
        :mc-versions="versions"
        :errors="errors"
      />

      <div v-else class="field">
        <label for="f-version">{{ $t('create.version') }}</label>
        <div class="row">
          <select id="f-version" v-model="version" name="version" :aria-invalid="errors.version ? 'true' : undefined">
            <option v-for="v in versions" :key="v.id" :value="v.id">{{ v.id }}</option>
          </select>
          <label v-if="type === 'vanilla'" class="check">
            <input v-model="snapshots" type="checkbox" name="snapshots" />
            {{ $t('create.snapshots') }}
          </label>
        </div>
        <p v-if="errors.version" class="error" data-test="error-version">{{ errors.version }}</p>
        <p v-else class="hint">{{ $t('create.version_hint') }}</p>
      </div>

      <div class="pair">
        <TextField
          v-model="memoryGb"
          name="memory"
          type="number"
          :label="$t('create.memory')"
          :hint="$t(`create.memory_hints.${effectiveType}`)"
          :error="errors.memory"
        />
        <TextField
          v-model="port"
          name="port"
          type="number"
          :label="$t('create.port')"
          :hint="$t('create.port_hint')"
          :error="errors.port"
        />
      </div>

      <label class="check eula">
        <input v-model="eula" type="checkbox" name="eula" />
        <span>
          {{ $t('create.eula_before') }}
          <a href="https://aka.ms/MinecraftEULA" target="_blank" rel="noopener noreferrer">{{ $t('create.eula_link') }}</a>
          {{ $t('create.eula_after') }}
        </span>
      </label>
      <p v-if="errors.eula" class="error" data-test="error-eula">{{ errors.eula }}</p>

      <div class="block backups">
        <p class="summary" data-test="backup-summary">{{ backupSummary }}</p>
        <button type="button" class="edit" data-test="backup-edit" :aria-expanded="editBackups" @click="editBackups = !editBackups">
          {{ editBackups ? $t('create.backups_done') : $t('create.backups_edit') }}
        </button>
        <ScheduleEditor v-if="editBackups" v-model:spec="backupSpec" v-model:keep="backupKeep" class="editor" />
      </div>

      <div class="block world">
        <p class="summary" data-test="world-summary">{{ worldSummary }}</p>
        <button type="button" class="edit" data-test="world-edit" :aria-expanded="editWorld" @click="editWorld = !editWorld">
          {{ editWorld ? $t('create.backups_done') : $t('create.world_edit') }}
        </button>
        <div v-if="editWorld" class="editor">
          <p class="hint">{{ $t('create.world_hint') }}</p>
          <ConfigField
            v-for="f in WORLD_FIELDS"
            :key="f.key"
            v-model="world[f.key]!"
            :field="f"
            kind="props"
            :changed="false"
            :error="errors[`world.${f.key}`]"
          />
        </div>
      </div>

      <p v-if="formError" class="error" role="alert" data-test="form-error">{{ formError }}</p>
      <BaseButton type="submit" variant="primary" data-test="create-submit" :disabled="!canSubmit" :loading="busy">
        {{ $t('create.submit') }}
      </BaseButton>
      <p v-if="fromPack && packWhy" class="hint" data-test="create-why">{{ packWhy }}</p>
      <p v-else class="hint">{{ t('create.after') }}</p>
    </form>
  </main>
</template>

<style scoped>
.block {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: var(--s-3);
  padding: var(--s-4) var(--s-5);
  border-radius: var(--r-control);
  background: var(--surface-sunk);
}
.block .summary {
  font-weight: 700;
}
.block .edit {
  min-height: 40px;
  margin-right: calc(-1 * var(--s-3));
  padding: 0 var(--s-3);
  border: 0;
  border-radius: var(--r-control);
  background: transparent;
  color: var(--ink);
  font: inherit;
  font-weight: 700;
  text-decoration: underline;
  cursor: pointer;
}
.block .editor {
  flex-basis: 100%;
}
/* World options: the fields line up with the block's text, not indented twice. */
.world .editor {
  display: flex;
  flex-direction: column;
  gap: var(--s-2);
}
.world .editor :deep(.field) {
  padding-inline: 0;
}
/* The preset control is sunk too: lift it so it reads on the sunk block. */
.block .editor :deep(.presets) {
  background: var(--surface);
}
.page {
  display: flex;
  flex-direction: column;
  gap: var(--s-5);
  max-width: 680px;
  margin: 0 auto;
  padding: 0 var(--s-5) var(--s-12);
}
.back {
  display: inline-flex;
  align-items: center;
  gap: var(--s-1);
  align-self: flex-start;
  color: var(--ink-2);
  font-weight: 700;
  text-decoration: none;
}
.back:hover {
  color: var(--ink);
}
.card {
  display: flex;
  flex-direction: column;
  gap: var(--s-5);
  padding: var(--s-8);
  border-radius: var(--r-card);
  background: var(--surface);
  box-shadow: var(--shadow-card);
}
.card > :deep(.btn) {
  align-self: flex-start;
}
h1 {
  font-size: var(--fs-2xl);
  font-weight: 800;
}
.lead {
  margin-top: calc(-1 * var(--s-3));
  color: var(--ink-2);
}
.field {
  display: flex;
  flex-direction: column;
  gap: 6px;
}
.field > label {
  font-size: var(--fs-sm);
  font-weight: 700;
}
.row {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--s-4);
}
select {
  min-width: 180px;
  min-height: 44px;
  padding: 0 var(--s-4);
  border: 1px solid var(--line-strong);
  border-radius: var(--r-control);
  background: var(--surface);
  color: var(--ink);
  font: 600 var(--fs-md) var(--font);
}
select:focus-visible {
  border-color: var(--action);
  outline: 3px solid var(--action-ring);
  outline-offset: 0;
}
.segmented {
  display: inline-flex;
  width: fit-content;
  padding: 3px;
  border: 1px solid var(--line-strong);
  border-radius: var(--r-control);
}
.field-label {
  font-size: var(--fs-sm);
  font-weight: 700;
}
.segmented label {
  padding: var(--s-2) var(--s-4);
  border-radius: calc(var(--r-control) - 3px);
  font-weight: 700;
  cursor: pointer;
}
/* Four types do not fit one line on a phone: two by two. */
@media (max-width: 479px) {
  .type-choice {
    display: grid;
    grid-template-columns: 1fr 1fr;
    width: 100%;
  }
  .type-choice label {
    text-align: center;
  }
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
.pair {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: var(--s-4);
}
.check {
  display: inline-flex;
  align-items: flex-start;
  gap: var(--s-2);
  font-size: var(--fs-md);
  cursor: pointer;
}
.check input {
  width: 18px;
  height: 18px;
  margin-top: 3px;
  accent-color: var(--action);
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
@media (max-width: 719px) {
  .page {
    padding-bottom: calc(var(--bottom-bar-h) + var(--s-8));
  }
  .card {
    padding: var(--s-6);
  }
  .pair,
  .types {
    grid-template-columns: 1fr;
  }
}
</style>
