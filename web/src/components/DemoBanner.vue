<script setup lang="ts">
import { Info } from 'lucide-vue-next'
</script>

<template>
  <div class="demo" role="note" data-test="demo-banner">
    <Info :size="16" aria-hidden="true" />
    <span>{{ $t('demo.banner') }}</span>
  </div>
</template>

<style scoped>
.demo {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: var(--s-2);
  padding: var(--s-2) var(--s-4);
  background: var(--surface-sunk);
  color: var(--ink-2);
  font-size: var(--fs-sm);
  text-align: center;
}
.demo svg {
  flex: none;
}
</style>
