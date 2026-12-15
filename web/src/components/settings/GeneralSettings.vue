<script setup lang="ts">
import { computed, ref, toRef } from 'vue'
import { patchSettings, testCurseForgeKey, type CurseForgeKeyStatus, type WardenSettings } from '@/api/wardenSettings'
import { useSettingsDraft } from '@/composables/settingsDraft'
import { useSettingsError } from '@/composables/settingsError'
import BaseButton from '../BaseButton.vue'
import SettingInput from './SettingInput.vue'
import SettingsSection from './SettingsSection.vue'

// Warden's general settings: its public address, the ports it hands out,
// the default memory of new servers, how long the journal is kept, the
// CurseForge key (a secret: never shown back).
const props = defineProps<{ settings: WardenSettings }>()
const emit = defineEmits<{ saved: [WardenSettings] }>()
const errors = useSettingsError()

const TYPES = ['vanilla', 'paper', 'fabric', 'neoforge', 'modpack']
const CF_KEY = 'curseforge.api_key'
const KEYS = ['server.public_url', 'ports.min', 'ports.max', 'journal.retention_days', ...TYPES.map((t) => `defaults.memory_mb.${t}`), CF_KEY]
const { draft, changes } = useSettingsDraft(toRef(props, 'settings'), KEYS, [CF_KEY])
const busy = ref(false)
const error = ref('')
const count = computed(() => Object.keys(changes.value).length)

// "Tester la clé": the typed key, or else the stored one.
const testing = ref(false)
const tested = ref<CurseForgeKeyStatus | 'error' | null>(null)
async function testKey() {
  testing.value = true
  tested.value = null
  try {
    const typed = draft.value[CF_KEY]
    tested.value = (await testCurseForgeKey(typeof typed === 'string' && typed.trim() ? typed.trim() : undefined)).status
  } catch (e) {
    error.value = errors.fromError(e)
  } finally {
    testing.value = false
  }
}

async function save() {
  busy.value = true
  error.value = ''
  try {
    emit('saved', await patchSettings(changes.value))
  } catch (e) {
    error.value = errors.fromError(e)
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <SettingsSection id="general" :title="$t('settings.general.title')" :error="error">
    <SettingInput
      v-model="draft['server.public_url'] as string"
      path="server.public_url"
      :settings="settings"
      :label="$t('settings.general.public_url')"
      :hint="$t('settings.general.public_url_hint')"
      placeholder="https://warden.example.org"
    />
    <div class="grid">
      <SettingInput v-model="draft['ports.min'] as number" path="ports.min" type="number" :settings="settings" :label="$t('settings.general.ports_min')" />
      <SettingInput v-model="draft['ports.max'] as number" path="ports.max" type="number" :settings="settings" :label="$t('settings.general.ports_max')" />
      <SettingInput
        v-model="draft['journal.retention_days'] as number"
        path="journal.retention_days"
        type="number"
        :settings="settings"
        :label="$t('settings.general.retention')"
      />
    </div>
    <fieldset>
      <legend>{{ $t('settings.general.memory') }}</legend>
      <div class="grid">
        <SettingInput
          v-for="t in TYPES"
          :key="t"
          v-model="draft[`defaults.memory_mb.${t}`] as number"
          :path="`defaults.memory_mb.${t}`"
          type="number"
          :settings="settings"
          :label="$t(`settings.general.types.${t}`)"
        />
      </div>
    </fieldset>
    <fieldset class="curseforge">
      <legend>{{ $t('settings.general.curseforge.title') }}</legend>
      <SettingInput
        v-model="draft[CF_KEY] as string | null"
        :path="CF_KEY"
        :settings="settings"
        :label="$t('settings.general.curseforge.key')"
        :hint="$t('settings.general.curseforge.hint')"
        :stored-text="$t('settings.general.curseforge.stored')"
        secret
      />
      <div class="cf-row">
        <BaseButton data-test="cf-test" :loading="testing" @click="testKey">{{ $t('settings.general.curseforge.test') }}</BaseButton>
        <a data-test="cf-console" href="https://console.curseforge.com/" target="_blank" rel="noopener noreferrer">
          {{ $t('settings.general.curseforge.console') }}
        </a>
      </div>
      <p v-if="tested && tested !== 'error'" class="result" :class="`is-${tested}`" role="status" data-test="cf-test-result">
        {{ $t(`settings.general.curseforge.result.${tested}`) }}
      </p>
    </fieldset>
    <template #footer>
      <BaseButton data-test="general-save" variant="primary" :loading="busy" :disabled="!count" @click="save">{{ $t('settings.save') }}</BaseButton>
    </template>
  </SettingsSection>
</template>

<style scoped>
.grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(160px, 1fr));
  gap: var(--s-4);
}
fieldset {
  margin: 0;
  padding: 0;
  border: 0;
}
.curseforge {
  display: flex;
  flex-direction: column;
  gap: var(--s-2);
}
.cf-row {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--s-4);
}
.cf-row a {
  color: var(--action);
  font-size: var(--fs-sm);
  font-weight: 700;
}
.result {
  font-size: var(--fs-sm);
  font-weight: 700;
}
.result.is-ok {
  color: var(--ok);
}
.result.is-refused,
.result.is-unreachable {
  color: var(--bad);
}
legend {
  margin-bottom: var(--s-2);
  font-size: var(--fs-sm);
  font-weight: 700;
}
</style>
