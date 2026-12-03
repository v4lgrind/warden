<script setup lang="ts">
import { computed } from 'vue'
import { Lock } from 'lucide-vue-next'
import type { ConfigField } from '@/api/config'
import { useConfigText, type ConfigKind } from '@/composables/configText'
import MotdPreview from './MotdPreview.vue'

const props = defineProps<{ field: ConfigField; kind: ConfigKind; modelValue: string; error?: string; changed: boolean; fixed?: boolean }>()
const emit = defineEmits<{ 'update:modelValue': [string] }>()
const text = useConfigText()
const id = computed(() => `cfg-${props.kind}-${props.field.key.replace(/[^a-z0-9]+/gi, '-')}`)
const on = computed(() => props.modelValue === 'true')
const set = (v: string | number) => emit('update:modelValue', String(v))
// Read-only: managed by Warden, or a worldgen key of a world already generated.
const locked = computed(() => !!props.field.managed || !!props.fixed)
</script>

<template>
  <div class="field" :class="{ changed, disabled: locked }" :data-field="field.key">
    <div class="head">
      <label :for="id">{{ text.label(kind, field.key) }}</label>
      <code class="key">{{ field.key }}</code>
    </div>

    <button
      v-if="field.type === 'bool'"
      :id="id"
      type="button"
      role="switch"
      class="switch"
      :aria-checked="on"
      :disabled="locked"
      @click="set(on ? 'false' : 'true')"
    >
      <span class="thumb" />
    </button>
    <select
      v-else-if="field.type === 'enum'"
      :id="id"
      :value="modelValue"
      :disabled="locked"
      @change="set(($event.target as HTMLSelectElement).value)"
    >
      <option v-for="v in field.values" :key="v" :value="v">{{ text.value(kind, field.key, v) }}</option>
    </select>
    <input
      v-else-if="field.type === 'int' || field.type === 'number'"
      :id="id"
      type="number"
      inputmode="decimal"
      :min="field.min"
      :max="field.max"
      :step="field.type === 'number' ? 'any' : 1"
      :value="modelValue"
      :disabled="locked"
      :aria-invalid="error ? 'true' : undefined"
      @input="set(($event.target as HTMLInputElement).value)"
    />
    <input
      v-else
      :id="id"
      :type="field.secret ? 'password' : 'text'"
      :value="modelValue"
      :placeholder="field.secret ? $t('config.secret_placeholder') : undefined"
      :autocomplete="field.secret ? 'new-password' : 'off'"
      :disabled="locked"
      :aria-invalid="error ? 'true' : undefined"
      spellcheck="false"
      @input="set(($event.target as HTMLInputElement).value)"
    />

    <MotdPreview v-if="field.key === 'motd' && modelValue" :text="modelValue" />
    <p v-if="error" class="error" role="alert">{{ error }}</p>
    <p v-else-if="field.managed" class="managed"><Lock :size="14" aria-hidden="true" /> {{ $t('config.managed') }}</p>
    <p v-else-if="fixed" class="managed"><Lock :size="14" aria-hidden="true" /> {{ $t('config.world_fixed') }}</p>
    <p v-else class="help">
      {{ text.help(kind, field.key) }}
      <span v-if="field.worldgen" class="worldgen">{{ $t('config.worldgen') }}</span>
    </p>
  </div>
</template>

<style scoped>
.field {
  display: flex;
  flex-direction: column;
  gap: 6px;
  padding: var(--s-4) var(--s-5);
  border-radius: var(--r-control);
  transition: background-color var(--t-fast) var(--ease-out);
}
.field.changed {
  background: var(--ground);
}
.head {
  display: flex;
  flex-wrap: wrap;
  align-items: baseline;
  justify-content: space-between;
  gap: var(--s-2);
}
label {
  font-weight: 700;
}
.key {
  color: var(--ink-2);
  font-size: var(--fs-xs);
  overflow-wrap: anywhere;
}
input,
select {
  width: 100%;
  max-width: 420px;
  min-height: 44px;
  padding: 0 var(--s-4);
  border: 1px solid var(--line-strong);
  border-radius: var(--r-control);
  background: var(--surface);
  color: var(--ink);
  font: 500 var(--fs-md) var(--font);
}
input:focus-visible,
select:focus-visible {
  border-color: var(--action);
  outline: 3px solid var(--action-ring);
  outline-offset: 0;
}
input:disabled,
select:disabled {
  background: var(--ground);
  color: var(--ink-2);
  cursor: not-allowed;
}
input[aria-invalid='true'] {
  border-color: var(--bad);
}
.switch {
  position: relative;
  width: 52px;
  height: 30px;
  padding: 0;
  border: 0;
  border-radius: var(--r-pill);
  background: var(--surface-sunk-hover);
  cursor: pointer;
  transition: background-color var(--t-fast) var(--ease-out);
}
.switch[aria-checked='true'] {
  background: var(--ink);
}
.switch:disabled {
  cursor: not-allowed;
  opacity: 0.55;
}
.thumb {
  position: absolute;
  top: 3px;
  left: 3px;
  width: 24px;
  height: 24px;
  border-radius: 50%;
  background: var(--surface);
  transition: transform var(--t-fast) var(--ease-out);
}
.switch[aria-checked='true'] .thumb {
  transform: translateX(22px);
}
.help,
.managed {
  color: var(--ink-2);
  font-size: var(--fs-sm);
}
.managed {
  display: inline-flex;
  align-items: center;
  gap: 6px;
}
.worldgen {
  display: block;
  font-weight: 700;
}
.error {
  color: var(--bad);
  font-size: var(--fs-sm);
  font-weight: 700;
}
</style>
