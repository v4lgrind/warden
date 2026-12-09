<script setup lang="ts">
// A card of the Settings page: title, lead, fields, and an error line.
defineProps<{ id: string; title: string; lead?: string; error?: string }>()
</script>

<template>
  <section :id="id" class="section" :aria-labelledby="`${id}-title`">
    <header>
      <h2 :id="`${id}-title`">{{ title }}</h2>
      <p v-if="lead" class="lead">{{ lead }}</p>
    </header>
    <slot />
    <p v-if="error" class="error" role="alert" :data-test="`${id}-error`">{{ error }}</p>
    <footer v-if="$slots.footer"><slot name="footer" /></footer>
  </section>
</template>

<style scoped>
.section {
  display: flex;
  flex-direction: column;
  gap: var(--s-4);
  padding: var(--s-6);
  border-radius: var(--r-card);
  background: var(--surface);
  box-shadow: var(--shadow-card);
  scroll-margin-top: var(--s-6);
}
h2 {
  font-size: var(--fs-lg);
  font-weight: 800;
}
.lead {
  margin-top: var(--s-1);
  color: var(--ink-2);
  font-size: var(--fs-sm);
}
.error {
  color: var(--bad);
  font-size: var(--fs-sm);
  font-weight: 700;
}
footer {
  display: flex;
  flex-wrap: wrap;
  justify-content: flex-end;
  gap: var(--s-2);
}
</style>
