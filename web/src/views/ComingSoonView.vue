<script setup lang="ts">
import { Hourglass } from 'lucide-vue-next'

withDefaults(defineProps<{ titleKey: string; milestone: string; embedded?: boolean }>(), { embedded: false })
</script>

<template>
  <component :is="embedded ? 'section' : 'main'" class="soon">
    <div class="icon" aria-hidden="true"><Hourglass :size="24" /></div>
    <component :is="embedded ? 'h2' : 'h1'" class="title">{{ $t(titleKey) }}</component>
    <p>{{ $t('coming_soon.body', { milestone }) }}</p>
    <RouterLink to="/" class="back">{{ $t('coming_soon.back') }}</RouterLink>
  </component>
</template>

<style scoped>
.soon {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: var(--s-3);
  max-width: 640px;
  margin: var(--s-8) auto;
  padding: var(--s-8);
  border-radius: var(--r-card);
  background: var(--surface);
  box-shadow: var(--shadow-card);
}
.icon {
  display: grid;
  place-items: center;
  width: 48px;
  height: 48px;
  border-radius: var(--r-control);
  background: var(--surface-sunk);
}
.title {
  font-size: var(--fs-2xl);
  font-weight: 800;
}
p {
  color: var(--ink-2);
  font-size: var(--fs-lg);
}
.back {
  margin-top: var(--s-2);
  font-weight: 700;
}
@media (max-width: 719px) {
  .soon {
    margin: var(--s-4) var(--s-5) calc(var(--bottom-bar-h) + var(--s-8));
  }
}
</style>
