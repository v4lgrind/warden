<script setup lang="ts">
import LocaleSwitch from './LocaleSwitch.vue'
import ThemeSwitch from './ThemeSwitch.vue'

defineProps<{ title: string; lead: string }>()
</script>

<template>
  <div class="auth">
    <div class="switches">
      <ThemeSwitch />
      <LocaleSwitch />
    </div>
    <main class="card">
      <p class="brand">{{ $t('app.name') }}</p>
      <h1>{{ title }}</h1>
      <p class="lead">{{ lead }}</p>
      <slot />
    </main>
  </div>
</template>

<style scoped>
.auth {
  display: grid;
  min-height: 100dvh;
  place-items: center;
  padding: var(--s-16, 64px) var(--s-5) var(--s-8);
}
.switches {
  position: fixed;
  top: var(--s-4);
  right: var(--s-5);
  display: flex;
  gap: var(--s-3);
}
.card {
  display: flex;
  flex-direction: column;
  gap: var(--s-3);
  width: min(420px, 100%);
  padding: var(--s-8);
  border-radius: var(--r-card);
  background: var(--surface);
  box-shadow: var(--shadow-card);
}
.brand {
  font-size: 1.375rem;
  font-weight: 800;
  letter-spacing: -0.01em;
}
h1 {
  margin-top: var(--s-4);
  font-size: var(--fs-2xl);
  font-weight: 800;
}
.lead {
  margin-bottom: var(--s-3);
  color: var(--ink-2);
}
@media (max-width: 719px) {
  .card {
    padding: var(--s-6);
  }
}
</style>
