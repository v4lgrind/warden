<script setup lang="ts">
import { computed } from 'vue'

// A player's mark without calling a skin service: their initial on a hue
// that stays the same for the same name.
const props = defineProps<{ name: string }>()
const hue = computed(() => {
  let h = 0
  for (const c of props.name.toLowerCase()) h = (h * 31 + c.charCodeAt(0)) % 360
  return h
})
</script>

<template>
  <span class="initial" aria-hidden="true" :style="{ '--hue': hue }">{{ name.charAt(0).toUpperCase() }}</span>
</template>

<style scoped>
.initial {
  display: grid;
  flex: none;
  place-items: center;
  width: 40px;
  height: 40px;
  border-radius: 50%;
  background: hsl(var(--hue) 45% 88%);
  color: hsl(var(--hue) 50% 28%);
  font-size: var(--fs-lg);
  font-weight: 800;
}
:global([data-theme='dark']) .initial {
  background: hsl(var(--hue) 30% 26%);
  color: hsl(var(--hue) 60% 86%);
}
</style>
