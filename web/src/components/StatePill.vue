<script setup lang="ts">
import type { ServerState } from '@/domain/server'

defineProps<{ state: ServerState }>()
</script>

<template>
  <span class="pill" :class="`pill-${state}`">
    <span class="dot" aria-hidden="true" />
    {{ $t(`state.${state}`) }}
  </span>
</template>

<style scoped>
.pill {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 4px 11px 4px 9px;
  border-radius: var(--r-pill);
  font-size: var(--fs-xs);
  font-weight: 700;
  background: var(--tint);
  color: var(--fg);
}
.dot {
  width: 7px;
  height: 7px;
  border-radius: 50%;
  background: currentColor;
}
.pill-online {
  --tint: var(--ok-tint);
  --fg: var(--ok);
}
.pill-starting,
.pill-stopping,
.pill-unresponsive {
  --tint: var(--warn-tint);
  --fg: var(--warn);
}
.pill-starting .dot,
.pill-stopping .dot {
  animation: pulse 1.2s var(--ease-out) infinite;
}
.pill-crashed {
  --tint: var(--bad-tint);
  --fg: var(--bad);
}
.pill-stopped {
  --tint: var(--idle-tint);
  --fg: var(--idle);
}
@keyframes pulse {
  50% {
    opacity: 0.35;
  }
}
</style>
