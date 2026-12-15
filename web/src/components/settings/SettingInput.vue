<script setup lang="ts">
import { computed } from 'vue'
import type { WardenSettings } from '@/api/wardenSettings'

// One warden.yaml value: read-only when an environment variable forces it; a
// secret shows only whether it is set (null in the model clears it).
const model = defineModel<string | number | null>({ required: true })
const props = defineProps<{
  path: string
  label: string
  settings: WardenSettings
  type?: string
  secret?: boolean
  hint?: string
  placeholder?: string
  /** What to say when the secret is set (default: "Secret enregistré…"). */
  storedText?: string
}>()

const id = computed(() => `set-${props.path.replace(/[^a-z0-9]+/gi, '-')}`)
const env = computed(() => props.settings.locked[props.path])
const stored = computed(() => !!props.secret && !!props.settings.secrets[props.path] && model.value !== null)
const text = computed({
  get: () => (model.value === null ? '' : String(model.value)),
  set: (v: string) => {
    model.value = props.type === 'number' ? (v === '' ? '' : Number(v)) : v
  },
})
</script>

<template>
  <div class="setting" :data-test="`setting-${path}`">
    <label :for="id">{{ label }}</label>
    <div class="row">
      <input
        :id="id"
        v-model="text"
        :type="secret ? 'password' : (type ?? 'text')"
        :disabled="!!env"
        :placeholder="stored ? $t('settings.secret_placeholder') : placeholder"
        :autocomplete="secret ? 'new-password' : 'off'"
        spellcheck="false"
      />
      <button v-if="stored && !env" type="button" class="clear" data-test="secret-clear" @click="model = null">
        {{ $t('settings.secret_clear') }}
      </button>
    </div>
    <p v-if="env" class="note">{{ $t('settings.locked', { env }) }}</p>
    <p v-else-if="stored" class="note">{{ storedText ?? $t('settings.secret_stored') }}</p>
    <p v-else-if="secret && model === null && settings.secrets[path]" class="note">{{ $t('settings.secret_cleared') }}</p>
    <p v-else-if="hint" class="note">{{ hint }}</p>
  </div>
</template>

<style scoped>
.setting {
  display: flex;
  flex-direction: column;
  gap: var(--s-1);
  min-width: 0;
}
label {
  font-size: var(--fs-sm);
  font-weight: 700;
}
.row {
  display: flex;
  gap: var(--s-2);
}
input {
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
input:disabled {
  background: var(--surface-sunk);
  color: var(--ink-2);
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
.note {
  color: var(--ink-2);
  font-size: var(--fs-sm);
}
</style>
