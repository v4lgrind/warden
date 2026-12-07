<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import {
  ACTIVITY_EVENTS,
  DEFAULT_EVENTS,
  PROBLEM_EVENTS,
  SECRET_FIELDS,
  testDestination,
  type Destination,
  type DestinationInput,
  type DestinationType,
  type TestResult,
} from '@/api/wardenSettings'
import { useSettingsError } from '@/composables/settingsError'
import BaseButton from '../BaseButton.vue'

// Adds or edits one notification destination, in its row. Secrets already
// stored stay empty: leaving them empty keeps them.
const props = defineProps<{ destination: Destination | null; secrets: Record<string, boolean> }>()
const emit = defineEmits<{ save: [DestinationInput]; cancel: [] }>()
const { t } = useI18n()
const errors = useSettingsError()

const TYPES: DestinationType[] = ['discord', 'ntfy', 'gotify', 'webhook']
const d = props.destination
const type = ref<DestinationType>(d?.type ?? 'discord')
const name = ref(d?.name ?? '')
const url = ref<string | null>(d?.url ?? '')
const topic = ref(d?.topic ?? '')
const token = ref<string | null>(d?.token ?? '')
const secret = ref<string | null>(d?.secret ?? '')
const events = ref<string[]>(d ? [...d.events] : [...DEFAULT_EVENTS])
const testing = ref(false)
const result = ref<TestResult | null>(null)
const testError = ref('')

const isSecret = (f: 'url' | 'token' | 'secret') => SECRET_FIELDS[type.value].includes(f)
// Stored only counts for the type it was stored with.
const stored = (f: 'url' | 'token' | 'secret') =>
  !!d && d.type === type.value && isSecret(f) && !!props.secrets[`notifications.destinations.${d.id}.${f}`]

const input = (): DestinationInput => ({
  id: d?.id ?? '',
  name: name.value.trim(),
  type: type.value,
  url: url.value === null ? null : url.value.trim(),
  topic: type.value === 'ntfy' ? topic.value.trim() : '',
  token: type.value === 'ntfy' || type.value === 'gotify' ? (token.value === null ? null : token.value.trim()) : '',
  secret: type.value === 'webhook' ? (secret.value === null ? null : secret.value.trim()) : '',
  events: [...events.value],
})

async function test() {
  testing.value = true
  result.value = null
  testError.value = ''
  try {
    result.value = await testDestination(input())
  } catch (e) {
    testError.value = errors.fromError(e)
  } finally {
    testing.value = false
  }
}

const resultText = computed(() => {
  const r = result.value
  if (!r) return ''
  if (r.ok) return t('settings.notify.test_ok')
  const reason = t(`journal.notify_reason.${r.reason ?? 'network'}`, { status: r.status ?? '' })
  return t('settings.notify.test_failed', { reason })
})
const urlLabel = computed(() => t(`settings.notify.url.${type.value}`))
const canSave = computed(() => name.value.trim() !== '' && (url.value !== '' || stored('url')) && events.value.length > 0)
</script>

<template>
  <form class="dest" data-test="dest-form" @submit.prevent="emit('save', input())">
    <div class="types" role="radiogroup" :aria-label="$t('settings.notify.type')">
      <button
        v-for="ty in TYPES"
        :key="ty"
        type="button"
        role="radio"
        :data-test="`dest-type-${ty}`"
        :aria-checked="type === ty"
        @click="type = ty"
      >
        {{ $t(`settings.notify.types.${ty}`) }}
      </button>
    </div>

    <div class="grid">
      <label class="field">
        <span>{{ $t('settings.notify.name') }}</span>
        <input v-model="name" data-test="dest-name" maxlength="60" autocomplete="off" :placeholder="$t('settings.notify.name_hint')" />
      </label>
      <label class="field wide">
        <span>{{ urlLabel }}</span>
        <span class="with-clear">
          <input
            :value="url ?? ''"
            data-test="dest-url"
            :type="isSecret('url') ? 'password' : 'url'"
            autocomplete="off"
            spellcheck="false"
            :placeholder="stored('url') && url !== null ? $t('settings.secret_placeholder') : $t(`settings.notify.url_hint.${type}`)"
            @input="url = ($event.target as HTMLInputElement).value"
          />
          <button v-if="stored('url') && url !== null" type="button" class="clear" @click="url = null">{{ $t('settings.secret_clear') }}</button>
        </span>
      </label>
      <label v-if="type === 'ntfy'" class="field">
        <span>{{ $t('settings.notify.topic') }}</span>
        <input v-model="topic" data-test="dest-topic" autocomplete="off" spellcheck="false" placeholder="warden" />
      </label>
      <label v-if="type === 'ntfy' || type === 'gotify'" class="field">
        <span>{{ type === 'ntfy' ? $t('settings.notify.token_optional') : $t('settings.notify.token') }}</span>
        <input
          :value="token ?? ''"
          data-test="dest-token"
          type="password"
          autocomplete="new-password"
          :placeholder="stored('token') && token !== null ? $t('settings.secret_placeholder') : ''"
          @input="token = ($event.target as HTMLInputElement).value"
        />
      </label>
      <label v-if="type === 'webhook'" class="field">
        <span>{{ $t('settings.notify.secret') }}</span>
        <input
          :value="secret ?? ''"
          data-test="dest-secret"
          type="password"
          autocomplete="new-password"
          :placeholder="stored('secret') && secret !== null ? $t('settings.secret_placeholder') : $t('settings.notify.secret_hint')"
          @input="secret = ($event.target as HTMLInputElement).value"
        />
      </label>
    </div>

    <fieldset v-for="group in [{ key: 'problems', list: PROBLEM_EVENTS }, { key: 'activity', list: ACTIVITY_EVENTS }]" :key="group.key" class="events">
      <legend>{{ $t(`settings.notify.groups.${group.key}`) }}</legend>
      <label v-for="ev in group.list" :key="ev" class="check">
        <input v-model="events" type="checkbox" :value="ev" :data-test="`event-${ev}`" />
        <span>{{ $t(`settings.notify.events.${ev}`) }}</span>
      </label>
    </fieldset>

    <p v-if="resultText || testError" class="result" :class="{ bad: result && !result.ok || testError }" role="status" data-test="dest-test-result">
      {{ resultText || testError }}
    </p>

    <div class="buttons">
      <BaseButton data-test="dest-test" :loading="testing" :disabled="url === '' && !stored('url')" @click="test">{{ $t('settings.notify.test') }}</BaseButton>
      <span class="spacer" />
      <BaseButton @click="emit('cancel')">{{ $t('confirm.cancel') }}</BaseButton>
      <BaseButton type="submit" variant="primary" :disabled="!canSave">{{ $t('settings.save') }}</BaseButton>
    </div>
  </form>
</template>

<style scoped>
.dest {
  display: flex;
  flex-direction: column;
  gap: var(--s-4);
  padding: var(--s-4) 0;
}
.types {
  display: flex;
  flex-wrap: wrap;
  align-self: flex-start;
  gap: var(--s-1);
  padding: 4px;
  border-radius: var(--r-pill);
  background: var(--surface-sunk);
}
.types button {
  padding: 6px 14px;
  border: 0;
  border-radius: var(--r-pill);
  background: transparent;
  color: var(--ink-2);
  font: inherit;
  font-weight: 700;
  cursor: pointer;
}
.types button[aria-checked='true'] {
  background: var(--ink);
  color: var(--on-ink);
}
.grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(220px, 1fr));
  gap: var(--s-4);
}
.field {
  display: flex;
  flex-direction: column;
  gap: var(--s-1);
  min-width: 0;
}
.field.wide {
  grid-column: 1 / -1;
}
.field > span:first-child,
legend {
  font-size: var(--fs-sm);
  font-weight: 700;
}
.with-clear {
  display: flex;
  gap: var(--s-2);
}
input:not([type='checkbox']) {
  flex: 1;
  min-width: 0;
  min-height: 44px;
  padding: 0 var(--s-3);
  border: 1px solid var(--line-strong);
  border-radius: var(--r-control);
  background: var(--surface);
  color: var(--ink);
  font: 500 var(--fs-md) var(--font);
}
input:focus-visible {
  border-color: var(--action);
  outline: 3px solid var(--action-ring);
  outline-offset: 0;
}
.clear {
  padding: 0 var(--s-3);
  border: 1px solid var(--line-strong);
  border-radius: var(--r-control);
  background: transparent;
  color: var(--ink-2);
  font: inherit;
  font-weight: 700;
  cursor: pointer;
}
.events {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(200px, 1fr));
  gap: var(--s-2);
  margin: 0;
  padding: 0;
  border: 0;
}
.events legend {
  margin-bottom: var(--s-2);
}
.check {
  display: flex;
  align-items: center;
  gap: var(--s-2);
}
.check input {
  width: 18px;
  height: 18px;
  accent-color: var(--action);
}
.result {
  font-weight: 700;
}
.result.bad {
  color: var(--bad);
}
.buttons {
  display: flex;
  flex-wrap: wrap;
  gap: var(--s-2);
}
.spacer {
  flex: 1;
}
</style>
