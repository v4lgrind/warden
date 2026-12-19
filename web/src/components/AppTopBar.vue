<script setup lang="ts">
import { Plus } from 'lucide-vue-next'
import BaseButton from './BaseButton.vue'
import LocaleSwitch from './LocaleSwitch.vue'
import ThemeSwitch from './ThemeSwitch.vue'
import PillNav from './PillNav.vue'
import UserMenu from './UserMenu.vue'
</script>

<template>
  <header class="topbar">
    <RouterLink to="/" class="brand">{{ $t('app.name') }}</RouterLink>
    <PillNav class="desk" />
    <div class="spacer" />
    <ThemeSwitch />
    <LocaleSwitch />
    <UserMenu />
    <BaseButton variant="primary" class="desk" @click="$router.push('/servers/new')">
      <Plus :size="18" aria-hidden="true" />
      {{ $t('actions.create') }}
    </BaseButton>
  </header>
  <!-- Phones: the section pills get their own row under the top bar and scroll away with the page. -->
  <PillNav class="phone" />
</template>

<style scoped>
.topbar {
  display: flex;
  align-items: center;
  gap: var(--s-6);
  max-width: var(--content-max);
  margin: 0 auto;
  padding: var(--s-5) var(--s-12);
}
.brand {
  font-size: 1.375rem;
  font-weight: 800;
  letter-spacing: -0.01em;
  text-decoration: none;
}
.spacer {
  flex: 1;
}
nav.phone {
  display: none;
}
@media (max-width: 719px) {
  .topbar {
    gap: var(--s-3);
    padding: var(--s-4) var(--s-5);
  }
  .desk {
    display: none;
  }
  nav.phone {
    display: flex;
    margin: 0 var(--s-5) var(--s-2);
  }
}
/* Small phones (360-400 px): brand, theme, language and account must fit on one line. */
@media (max-width: 400px) {
  .topbar {
    gap: var(--s-2);
    padding-inline: var(--s-4);
  }
  .brand {
    font-size: 1.125rem;
  }
  nav.phone {
    margin-inline: var(--s-4);
  }
}
</style>
