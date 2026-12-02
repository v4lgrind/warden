<script setup lang="ts">
import { LoaderCircle } from 'lucide-vue-next'

withDefaults(
  defineProps<{
    variant?: 'primary' | 'secondary' | 'danger'
    loading?: boolean
    disabled?: boolean
    type?: 'button' | 'submit'
  }>(),
  { variant: 'secondary', loading: false, disabled: false, type: 'button' },
)
</script>

<template>
  <button
    :type="type"
    class="btn"
    :class="`btn-${variant}`"
    :disabled="disabled || loading"
    :aria-busy="loading || undefined"
  >
    <LoaderCircle v-if="loading" class="spin" :size="18" aria-hidden="true" />
    <slot />
  </button>
</template>

<style scoped>
.btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: var(--s-2);
  min-height: 44px;
  padding: 0 var(--s-5);
  border: 0;
  border-radius: var(--r-control);
  font: 700 var(--fs-md) / 1 var(--font);
  white-space: nowrap;
  cursor: pointer;
  transition:
    background-color var(--t-fast) var(--ease-out),
    transform var(--t-fast) var(--ease-out);
}
.btn:active:not(:disabled) {
  transform: scale(0.97);
}
.btn:disabled {
  cursor: not-allowed;
}
.btn-primary {
  background: var(--action);
  color: var(--on-action);
}
.btn-primary:hover:not(:disabled) {
  background: var(--action-hover);
}
.btn-primary:active:not(:disabled) {
  background: var(--action-press);
}
/* Disabled actions lose the colour entirely. */
.btn-primary:disabled,
.btn-secondary:disabled {
  background: var(--surface-sunk);
  color: var(--disabled-ink);
}
.btn-danger {
  background: var(--bad);
  color: var(--on-bad);
}
.btn-danger:hover:not(:disabled) {
  filter: brightness(0.92);
}
.btn-danger:disabled {
  background: var(--surface-sunk);
  color: var(--disabled-ink);
}
.btn-secondary {
  background: var(--surface-sunk);
  color: var(--ink);
}
.btn-secondary:hover:not(:disabled) {
  background: var(--surface-sunk-hover);
}
.spin {
  animation: spin 0.8s linear infinite;
}
@keyframes spin {
  to {
    transform: rotate(360deg);
  }
}
</style>
