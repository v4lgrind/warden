<script setup lang="ts">
import { Plus } from 'lucide-vue-next'
import { useRoute } from 'vue-router'
import { navItems } from './navItems'

const route = useRoute()
const isActive = (to: string, exact: boolean) =>
  exact ? route.path === to || route.path.startsWith('/servers') : route.path.startsWith(to)
const [first, second, third, fourth] = navItems
const left = [first, second]
const right = [third, fourth]
</script>

<template>
  <nav class="bottombar" :aria-label="$t('nav.label')">
    <RouterLink
      v-for="item in left"
      :key="item.to"
      :to="item.to"
      :aria-current="isActive(item.to, item.exact) ? 'page' : undefined"
    >
      <component :is="item.icon" :size="22" aria-hidden="true" />
      <span>{{ $t(item.key) }}</span>
    </RouterLink>
    <RouterLink to="/servers/new" class="create" :aria-label="$t('actions.create')">
      <span class="fab"><Plus :size="26" aria-hidden="true" /></span>
    </RouterLink>
    <RouterLink
      v-for="item in right"
      :key="item.to"
      :to="item.to"
      :aria-current="isActive(item.to, item.exact) ? 'page' : undefined"
    >
      <component :is="item.icon" :size="22" aria-hidden="true" />
      <span>{{ $t(item.key) }}</span>
    </RouterLink>
  </nav>
</template>

<style scoped>
.bottombar {
  display: none;
}
@media (max-width: 719px) {
  .bottombar {
    position: fixed;
    inset: auto 0 0;
    z-index: 10;
    display: grid;
    grid-template-columns: repeat(5, 1fr);
    align-items: center;
    height: calc(var(--bottom-bar-h) + env(safe-area-inset-bottom));
    padding-bottom: env(safe-area-inset-bottom);
    background: var(--surface);
    box-shadow: 0 -1px 0 var(--line), 0 -8px 24px -16px rgb(34 32 28 / 0.25);
  }
}
a {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 2px;
  min-width: 0;
  color: var(--ink-2);
  font-size: 0.6875rem;
  font-weight: 700;
  text-decoration: none;
}
a span {
  max-width: 100%;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
a[aria-current='page'] {
  color: var(--ink);
}
.fab {
  display: grid;
  place-items: center;
  width: 52px;
  height: 52px;
  border-radius: 50%;
  background: var(--action);
  color: #fff;
  box-shadow: var(--shadow-float);
  transition: transform var(--t-fast) var(--ease-out);
}
.create:active .fab {
  transform: scale(0.94);
}
</style>
