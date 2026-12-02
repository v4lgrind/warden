<script setup lang="ts">
import { useRoute } from 'vue-router'
import { navItems } from './navItems'

const route = useRoute()
const isActive = (to: string, exact: boolean) =>
  exact ? route.path === to || route.path.startsWith('/servers') : route.path.startsWith(to)
</script>

<template>
  <nav class="pillnav" :aria-label="$t('nav.label')">
    <RouterLink
      v-for="item in navItems"
      :key="item.to"
      :to="item.to"
      :aria-current="isActive(item.to, item.exact) ? 'page' : undefined"
    >
      {{ $t(item.key) }}
    </RouterLink>
  </nav>
</template>

<style scoped>
.pillnav {
  display: flex;
  gap: var(--s-1);
  padding: 5px;
  border-radius: var(--r-pill);
  background: var(--surface);
  box-shadow: var(--shadow-card);
}
a {
  padding: 8px 16px;
  border-radius: var(--r-pill);
  color: var(--ink-2);
  font-weight: 700;
  font-size: var(--fs-md);
  text-decoration: none;
  white-space: nowrap;
  transition:
    background-color var(--t-fast) var(--ease-out),
    color var(--t-fast) var(--ease-out);
}
a:hover {
  color: var(--ink);
  background: var(--ground);
}
a[aria-current='page'] {
  background: var(--ink);
  color: var(--on-ink);
}
</style>
