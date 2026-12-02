<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { LOCALES, setLocale } from '@/i18n'

const { locale } = useI18n()
</script>

<template>
  <div class="switch" role="group" :aria-label="$t('locale.label')">
    <button
      v-for="l in LOCALES"
      :key="l"
      type="button"
      :data-test="`locale-${l}`"
      :aria-pressed="locale === l"
      :lang="l"
      :title="$t(`locale.${l}`)"
      @click="setLocale(l)"
    >
      {{ l.toUpperCase() }}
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
  min-width: 40px;
  min-height: 32px;
  border: 0;
  border-radius: var(--r-pill);
  background: transparent;
  color: var(--ink-2);
  font: 700 var(--fs-xs) / 1 var(--font);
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
