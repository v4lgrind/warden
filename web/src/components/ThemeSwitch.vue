<script setup lang="ts">
import { Monitor, Moon, Sun } from 'lucide-vue-next'
import { setTheme, themePref, THEME_PREFS } from '@/theme'

const icons = { auto: Monitor, light: Sun, dark: Moon } as const
</script>

<template>
  <div class="switch" role="group" :aria-label="$t('theme.label')">
    <button
      v-for="p in THEME_PREFS"
      :key="p"
      type="button"
      :data-test="`theme-${p}`"
      :aria-pressed="themePref === p"
      :aria-label="$t(`theme.${p}`)"
      :title="$t(`theme.${p}`)"
      @click="setTheme(p)"
    >
      <component :is="icons[p]" :size="16" aria-hidden="true" />
    </button>
  </div>
</template>

<style scoped>
.switch {
  display: inline-flex;
  padding: 3px;
  border-radius: var(--r-pill);
  background: var(--surface);
  box-shadow: var(--shadow-card);
}
button {
  display: grid;
  place-items: center;
  min-width: 36px;
  min-height: 32px;
  border: 0;
  border-radius: var(--r-pill);
  background: transparent;
  color: var(--ink-2);
  cursor: pointer;
  transition: background-color var(--t-fast) var(--ease-out);
}
button:hover {
  color: var(--ink);
}
button[aria-pressed='true'] {
  background: var(--ink);
  color: var(--on-ink);
}
</style>
