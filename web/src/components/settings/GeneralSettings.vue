<script setup lang="ts">
import { computed, ref, toRef } from 'vue'
import { patchSettings, type WardenSettings } from '@/api/wardenSettings'
import { useSettingsDraft } from '@/composables/settingsDraft'
import { useSettingsError } from '@/composables/settingsError'
import BaseButton from '../BaseButton.vue'
import SettingInput from './SettingInput.vue'
import SettingsSection from './SettingsSection.vue'

// Warden's general settings: its public address, the ports it hands out,
// the default memory of new servers, how long the journal is kept.
const props = defineProps<{ settings: WardenSettings }>()
const emit = defineEmits<{ saved: [WardenSettings] }>()
const errors = useSettingsError()

const TYPES = ['vanilla', 'paper', 'fabric', 'neoforge', 'modpack']
const KEYS = ['server.public_url', 'ports.min', 'ports.max', 'journal.retention_days', ...TYPES.map((t) => `defaults.memory_mb.${t}`)]
const { draft, changes } = useSettingsDraft(toRef(props, 'settings'), KEYS)
const busy = ref(false)
const error = ref('')
const count = computed(() => Object.keys(changes.value).length)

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
legend {
  margin-bottom: var(--s-2);
  font-size: var(--fs-sm);
  font-weight: 700;
}
</style>
