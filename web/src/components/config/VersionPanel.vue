<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { api } from '@/api/client'
import { changeVersion, previewVersion, rollbackVersion, type VersionPreview, type VersionTarget } from '@/api/versions'
import type { ServerSummary } from '@/domain/server'
import { useErrorText } from '@/composables/errors'
import { useFormat } from '@/composables/format'
import { useServersStore } from '@/stores/servers'
import BaseButton from '../BaseButton.vue'
import InlineConfirm from '../InlineConfirm.vue'

// Changing version in steps: choose, read what will happen, confirm.
// Warden backs the world up first; "Revenir à" restores that backup.
const props = defineProps<{ server: ServerSummary }>()
const { t, locale } = useI18n()
const errorText = useErrorText()
const { dateTime } = useFormat()
const store = useServersStore()

const isPack = computed(() => props.server.type === 'modpack')
// CurseForge does not say a pack's Minecraft version without a key: asked, as at creation.
const isCurseForgePack = computed(() => isPack.value && props.server.pack?.source === 'curseforge')
const packMc = ref('')
const current = computed(() =>
  isPack.value && props.server.pack
    ? t('version.line_pack', { name: props.server.pack.name, version: props.server.pack.versionLabel })
    : t('version.line', { version: props.server.mcVersion }),
)

type Step = 'idle' | 'choose' | 'preview'
const step = ref<Step>('idle')
const choices = ref<string[]>([])
const target = ref('')
const preview = ref<VersionPreview | null>(null)
const busy = ref(false)
const error = ref('')
const confirmRollback = ref(false)

async function open() {
  step.value = 'choose'
  error.value = ''
  target.value = ''
  if (isPack.value && !isCurseForgePack.value) return
  try {
    if (isCurseForgePack.value) {
      const list = await api<{ versions: { id: string }[] }>('GET', '/api/versions')
      choices.value = list.versions.map((v) => v.id)
      packMc.value = props.server.mcVersion
      return
    }
    const path = props.server.type === 'vanilla' ? '/api/versions' : `/api/versions?type=${props.server.type}`
    const list = await api<{ versions: { id: string }[] }>('GET', path)
    choices.value = list.versions.map((v) => v.id).filter((id) => id !== props.server.mcVersion)
    target.value = choices.value[0] ?? ''
  } catch (e) {
    error.value = errorText(e)
  }
}

const body = (): VersionTarget => {
  if (isCurseForgePack.value) return { packVersion: target.value.trim(), mcVersion: packMc.value }
  return isPack.value ? { packVersion: target.value.trim() } : { mcVersion: target.value }
}
const ready = computed(() => (isPack.value ? target.value.trim() !== '' && (!isCurseForgePack.value || packMc.value !== '') : target.value !== ''))

async function run(f: () => Promise<void>) {
  busy.value = true
  error.value = ''
  try {
    await f()
  } catch (e) {
    error.value = errorText(e)
  } finally {
    busy.value = false
  }
}

const showPreview = () =>
  run(async () => {
    preview.value = await previewVersion(props.server.id, body())
    step.value = 'preview'
  })

const confirm = () =>
  run(async () => {
    await changeVersion(props.server.id, body())
    step.value = 'idle'
    preview.value = null
    await store.refresh()
  })

const rollback = () =>
  run(async () => {
    await rollbackVersion(props.server.id)
    confirmRollback.value = false
    step.value = 'idle'
    preview.value = null
    await store.refresh()
  })

const list = (names: string[]) => new Intl.ListFormat(locale.value, { type: 'conjunction' }).format(names)
// Mods the change switches off for lack of a version: the confirm button says how many.
const disabled = computed(() => (preview.value?.mods ?? []).filter((m) => m.status === 'none').length)
// A mod update has no version to name: "Revenir à" would name nothing.
const rollbackLabel = computed(() => {
  const c = props.server.versionChange
  if (!c) return ''
  return c.kind === 'mods' ? t('version.rollback_mods') : t('version.rollback', { version: c.from })
})
const rollbackQuestion = computed(() => {
  const c = props.server.versionChange
  if (!c) return ''
  const when = dateTime(c.at)
  return c.kind === 'mods' ? t('version.rollback_mods_question', { when }) : t('version.rollback_question', { when, version: c.from })
})
</script>

<template>
  <section class="version" aria-labelledby="version-title" data-test="version-panel">
    <h3 id="version-title" class="visually-hidden">{{ $t('version.title') }}</h3>
    <div class="line">
      <p data-test="version-line"><strong>{{ current }}</strong></p>
      <div class="buttons">
        <BaseButton v-if="step === 'idle'" data-test="version-change" @click="open">{{ $t('version.change') }}</BaseButton>
        <BaseButton v-if="server.versionChange && !confirmRollback" data-test="version-rollback" @click="confirmRollback = true">
          {{ rollbackLabel }}
        </BaseButton>
      </div>
    </div>
    <InlineConfirm
      v-if="confirmRollback && server.versionChange"
      data-test="version-rollback-confirm"
      :question="rollbackQuestion"
      :confirm="rollbackLabel"
      :busy="busy"
      danger
      @ok="rollback"
      @cancel="confirmRollback = false"
    />

    <div v-if="step === 'choose'" class="step">
      <div class="field">
        <template v-if="isPack">
          <label for="f-target-pack-version">{{ $t('version.pack_target') }}</label>
          <input id="f-target-pack-version" v-model="target" name="target-pack-version" autocomplete="off" spellcheck="false" />
          <p class="hint">{{ $t(isCurseForgePack ? 'version.pack_target_hint_cf' : 'version.pack_target_hint') }}</p>
        </template>
        <template v-else>
          <label for="f-target-version">{{ $t('version.target') }}</label>
          <select id="f-target-version" v-model="target" name="target-version">
            <option v-for="v in choices" :key="v" :value="v">{{ v }}</option>
          </select>
        </template>
      </div>
      <div v-if="isCurseForgePack" class="field">
        <label for="f-target-pack-mc">{{ $t('version.pack_mc') }}</label>
        <select id="f-target-pack-mc" v-model="packMc" name="target-pack-mcversion">
          <option v-for="v in choices" :key="v" :value="v">{{ v }}</option>
        </select>
        <p class="hint">{{ $t('version.pack_mc_hint') }}</p>
      </div>
      <div class="buttons">
        <BaseButton @click="step = 'idle'">{{ $t('confirm.cancel') }}</BaseButton>
        <BaseButton data-test="version-preview" :loading="busy" :disabled="!ready" @click="showPreview">
          {{ $t('version.see') }}
        </BaseButton>
      </div>
    </div>

    <div v-if="step === 'preview' && preview" class="step">
      <div class="summary" data-test="version-summary">
        <p class="lead">{{ $t('version.from_to', { from: preview.from, to: preview.to }) }}</p>
        <p>{{ $t('version.backup_first') }}</p>
      </div>
      <div v-if="preview.mods.length" class="compat" data-test="version-mods">
        <p class="compat-title">{{ $t('version.mods_title') }}</p>
        <ul>
          <li v-for="m in preview.mods" :key="m.entryId ?? m.file" :class="`is-${m.status}`" data-test="compat-line">
            {{ $t(`version.${m.file ? 'compat_file' : 'compat'}.${m.status}`, { name: m.name, from: m.from, to: m.to, mc: preview.to }) }}
          </li>
        </ul>
        <p v-if="preview.unreachable.length" class="hint" data-test="compat-unreachable">
          {{ $t('version.unreachable', { list: list(preview.unreachable.map((s) => $t(`mods.source.${s}`))) }, preview.unreachable.length) }}
        </p>
      </div>
      <div v-if="preview.downgrade" class="downgrade" role="alert" data-test="version-downgrade">
        <p><strong>{{ $t('version.downgrade') }}</strong></p>
        <p v-if="preview.rollbackTo">{{ $t('version.downgrade_rollback', { version: preview.rollbackTo }) }}</p>
      </div>
      <div class="buttons">
        <BaseButton @click="step = 'idle'">{{ $t('confirm.cancel') }}</BaseButton>
        <BaseButton v-if="preview.rollbackTo" data-test="version-rollback-instead" @click="confirmRollback = true">
          {{ $t('version.rollback', { version: preview.rollbackTo }) }}
        </BaseButton>
        <BaseButton variant="primary" data-test="version-confirm" :loading="busy" @click="confirm">
          {{
            disabled
              ? $t('version.confirm_disable', { version: preview.to, n: disabled }, disabled)
              : $t('version.confirm', { version: preview.to })
          }}
        </BaseButton>
      </div>
    </div>
    <p v-if="error" class="error" role="alert">{{ error }}</p>
  </section>
</template>

<style scoped>
.version {
  display: flex;
  flex-direction: column;
  gap: var(--s-3);
  padding-top: var(--s-5);
  border-top: 1px solid var(--line);
}
.line {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: var(--s-3);
}
.buttons {
  display: flex;
  flex-wrap: wrap;
  gap: var(--s-2);
}
.step {
  display: flex;
  flex-direction: column;
  gap: var(--s-3);
  padding: var(--s-4);
  border-radius: var(--r-control);
  background: var(--surface-sunk);
}
.field {
  display: flex;
  flex-direction: column;
  gap: 6px;
}
.field label {
  font-size: var(--fs-sm);
  font-weight: 700;
}
.field select,
.field input {
  min-height: 44px;
  padding: 0 var(--s-4);
  border: 1px solid var(--line-strong);
  border-radius: var(--r-control);
  background: var(--surface);
  color: var(--ink);
  font: 600 var(--fs-md) var(--font);
}
.field select:focus-visible,
.field input:focus-visible {
  border-color: var(--action);
  outline: 3px solid var(--action-ring);
  outline-offset: 0;
}
.summary {
  display: flex;
  flex-direction: column;
  gap: var(--s-1);
}
.lead {
  font-weight: 800;
}
.downgrade {
  padding: var(--s-3) var(--s-4);
  border-radius: var(--r-control);
  background: var(--bad-tint);
  color: var(--bad);
}
.hint {
  color: var(--ink-2);
  font-size: var(--fs-sm);
}
.compat {
  display: flex;
  flex-direction: column;
  gap: var(--s-2);
}
.compat-title {
  font-weight: 800;
}
.compat ul {
  display: flex;
  flex-direction: column;
  gap: var(--s-1);
  margin: 0;
  padding-left: var(--s-5);
}
.compat .is-locked_risky {
  color: var(--warn);
  font-weight: 700;
}
.compat .is-none {
  color: var(--bad);
  font-weight: 700;
}
.compat .is-unchecked,
.compat .is-unreachable,
.compat .is-locked {
  color: var(--ink-2);
}
.error {
  color: var(--bad);
  font-weight: 700;
}
</style>
