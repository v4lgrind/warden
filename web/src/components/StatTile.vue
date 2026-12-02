<script setup lang="ts">
defineProps<{ label: string; value: string; hint?: string }>()
</script>

<template>
  <div class="tile">
    <p class="label">{{ label }}</p>
    <p class="value" data-test="stat-value">{{ value }}</p>
    <p v-if="hint" class="hint">{{ hint }}</p>
  </div>
</template>

<style scoped>
.tile {
  display: flex;
  flex-direction: column;
  gap: var(--s-1);
  padding: var(--s-5) var(--s-6);
  border-radius: var(--r-card);
  background: var(--surface);
  box-shadow: var(--shadow-card);
}
.label {
  color: var(--ink-2);
  font-size: var(--fs-sm);
  font-weight: 700;
}
.value {
  font-size: var(--fs-2xl);
  font-weight: 800;
  letter-spacing: -0.01em;
  white-space: nowrap;
}
.hint {
  color: var(--ink-2);
  font-size: var(--fs-sm);
}
</style>
