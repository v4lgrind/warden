<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { Pencil, Plus, X } from 'lucide-vue-next'
import { DEFAULT_EVENTS, patchSettings, type Destination, type DestinationInput, type WardenSettings } from '@/api/wardenSettings'
import { useSettingsError } from '@/composables/settingsError'
import BaseButton from '../BaseButton.vue'
import InlineConfirm from '../InlineConfirm.vue'
import DestinationForm from './DestinationForm.vue'
import SettingsSection from './SettingsSection.vue'

// Where Warden sends its notifications, and in which language.
const props = defineProps<{ settings: WardenSettings }>()
const emit = defineEmits<{ saved: [WardenSettings] }>()
const { t } = useI18n()
const errors = useSettingsError()

const editing = ref<string | 'new' | null>(null)
const removing = ref<string | null>(null)
const busy = ref(false)
const error = ref('')

const destinations = computed(() => props.settings.values['notifications.destinations'])
const language = computed(() => String(props.settings.values['notifications.language'] || 'fr'))
const languageLocked = computed(() => props.settings.locked['notifications.language'])

// Stored destinations go back as they are: their secrets "" are kept.
const asInput = (x: Destination): DestinationInput => ({ ...x })

async function saveList(list: DestinationInput[]) {
  busy.value = true
  error.value = ''
  try {
    emit('saved', await patchSettings({ 'notifications.destinations': list }))
    editing.value = null
    removing.value = null
  } catch (e) {
    error.value = errors.fromError(e)
  } finally {
    busy.value = false
  }
}

function saveOne(dest: DestinationInput) {
  const list = destinations.value.map((x) => (x.id === dest.id ? dest : asInput(x)))
  if (editing.value === 'new') list.push(dest)
  void saveList(list)
}

const remove = (id: string) => saveList(destinations.value.filter((x) => x.id !== id).map(asInput))

async function setLanguage(lang: string) {
  busy.value = true
  error.value = ''
  try {
    emit('saved', await patchSettings({ 'notifications.language': lang }))
  } catch (e) {
    error.value = errors.fromError(e)
  } finally {
    busy.value = false
  }
}

const summary = (x: Destination) => {
  const problemsOnly = x.events.length === DEFAULT_EVENTS.length && DEFAULT_EVENTS.every((e) => x.events.includes(e))
  return problemsOnly ? t('settings.notify.summary_problems') : t('settings.notify.summary_count', { n: x.events.length }, x.events.length)
}
</script>

<template>
  <SettingsSection id="notifications" :title="$t('settings.notify.title')" :lead="$t('settings.notify.lead')" :error="error">
    <label class="lang">
      <span>{{ $t('settings.notify.language') }}</span>
      <select :value="language" :disabled="!!languageLocked || busy" data-test="notify-language" @change="setLanguage(($event.target as HTMLSelectElement).value)">
        <option value="fr">Français</option>
        <option value="en">English</option>
      </select>
      <span v-if="languageLocked" class="note">{{ $t('settings.locked', { env: languageLocked }) }}</span>
    </label>

    <p v-if="!destinations.length && editing !== 'new'" class="note">{{ $t('settings.notify.empty') }}</p>
    <ul v-if="destinations.length" class="list">
      <li v-for="x in destinations" :key="x.id" data-test="destination">
        <DestinationForm v-if="editing === x.id" :destination="x" :secrets="settings.secrets" @save="saveOne" @cancel="editing = null" />
        <InlineConfirm
          v-else-if="removing === x.id"
          danger
          :busy="busy"
          :question="$t('settings.notify.remove_question', { name: x.name })"
          :confirm="$t('settings.notify.remove')"
          @cancel="removing = null"
          @ok="remove(x.id)"
        />
        <div v-else class="row">
          <span class="what">
            <strong>{{ x.name }}</strong>
            <span class="meta">{{ $t(`settings.notify.types.${x.type}`) }} · {{ summary(x) }}</span>
          </span>
          <button type="button" class="icon" data-test="dest-edit" :aria-label="$t('settings.notify.edit', { name: x.name })" @click="editing = x.id">
            <Pencil :size="18" aria-hidden="true" />
          </button>
          <button type="button" class="icon" data-test="dest-remove" :aria-label="$t('settings.notify.remove')" @click="removing = x.id">
            <X :size="18" aria-hidden="true" />
          </button>
        </div>
      </li>
    </ul>
    <DestinationForm v-if="editing === 'new'" :destination="null" :secrets="settings.secrets" @save="saveOne" @cancel="editing = null" />

    <template #footer>
      <BaseButton v-if="editing === null" data-test="dest-add" @click="editing = 'new'">
        <Plus :size="18" aria-hidden="true" />
        {{ $t('settings.notify.add') }}
      </BaseButton>
    </template>
  </SettingsSection>
</template>

<style scoped>
.lang {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--s-3);
  font-size: var(--fs-sm);
  font-weight: 700;
}
.lang select {
  min-height: 44px;
  padding: 0 var(--s-3);
  border: 1px solid var(--line-strong);
  border-radius: var(--r-control);
  background: var(--surface);
  color: var(--ink);
  font: 500 var(--fs-md) var(--font);
}
.list {
  display: flex;
  flex-direction: column;
  margin: 0;
  padding: 0;
  list-style: none;
}
.list li {
  border-top: 1px solid var(--line);
}
.row {
  display: flex;
  align-items: center;
  gap: var(--s-2);
  padding: var(--s-3) 0;
}
.what {
  display: flex;
  flex: 1;
  flex-direction: column;
  min-width: 0;
}
.meta,
.note {
  color: var(--ink-2);
  font-size: var(--fs-sm);
  font-weight: 500;
}
.icon {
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
.icon:hover {
  background: var(--surface-sunk);
  color: var(--ink);
}
</style>
