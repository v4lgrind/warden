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
      <component :is="item.icon" :size="18" class="icon" aria-hidden="true" />
      <span class="label">{{ $t(item.key) }}</span>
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
.icon {
  display: none;
}
@media (max-width: 719px) {
  a {
    display: grid;
    place-items: center;
    flex: 1;
    min-height: 44px;
    padding: 0 4px;
    font-size: var(--fs-sm);
  }
}
/* Below 360 px the French labels no longer fit: icons only, labels kept for screen readers. */
@media (max-width: 359px) {
  .icon {
    display: block;
  }
  .label {
    position: absolute;
    width: 1px;
    height: 1px;
    overflow: hidden;
    clip-path: inset(50%);
    white-space: nowrap;
  }
}
</style>
