<script setup lang="ts">
// type="number" inputs hand back numbers through v-model
const model = defineModel<string | number>({ required: true })
defineProps<{
  name: string
  label: string
  type?: string
  autocomplete?: string
  hint?: string
  error?: string
}>()
</script>

<template>
  <div class="field">
    <label :for="`f-${name}`">{{ label }}</label>
    <input
      :id="`f-${name}`"
      v-model="model"
      :name="name"
      :type="type ?? 'text'"
      :autocomplete="autocomplete"
      :aria-invalid="error ? 'true' : undefined"
      :aria-describedby="error ? `e-${name}` : hint ? `h-${name}` : undefined"
    />
    <p v-if="error" :id="`e-${name}`" class="error" :data-test="`error-${name}`">{{ error }}</p>
    <p v-else-if="hint" :id="`h-${name}`" class="hint">{{ hint }}</p>
  </div>
</template>

<style scoped>
.field {
  display: flex;
  flex-direction: column;
  gap: 6px;
}
label {
  font-size: var(--fs-sm);
  font-weight: 700;
}
input {
  min-height: 44px;
  padding: 0 var(--s-4);
  border: 1px solid var(--line-strong);
  border-radius: var(--r-control);
  background: var(--surface);
  color: var(--ink);
  font: 500 var(--fs-md) var(--font);
  transition: border-color var(--t-fast) var(--ease-out);
}
input:hover {
  border-color: var(--ink-2);
}
input:focus-visible {
  border-color: var(--action);
  outline: 3px solid var(--action-ring);
  outline-offset: 0;
}
input[aria-invalid='true'] {
  border-color: var(--bad);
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
</style>
