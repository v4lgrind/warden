<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { Plus } from 'lucide-vue-next'
import { sortForDashboard, summarizeFleet } from '@/domain/server'
import { useServersStore } from '@/stores/servers'
import AlertCard from '@/components/AlertCard.vue'
import BaseButton from '@/components/BaseButton.vue'
import ServerCard from '@/components/ServerCard.vue'

const { t } = useI18n()
const store = useServersStore()

const sorted = computed(() => sortForDashboard(store.servers))
const crashed = computed(() => sorted.value.filter((s) => s.state === 'crashed'))
const others = computed(() => sorted.value.filter((s) => s.state !== 'crashed'))

const greeting = computed(() => {
  const h = new Date().getHours()
  return t(h < 12 ? 'greeting.morning' : h < 18 ? 'greeting.afternoon' : 'greeting.evening')
})

const fleet = computed(() => {
  const p = summarizeFleet(store.servers)
  if (p.key === 'fleet.empty') return ''
  const players = Number(p.params.players)
  const count = Number(p.params.crashed ?? p.params.online)
  return `${t('fleet.players', { n: players }, players)} ${t(p.key, p.params, count)}`
})
</script>

<template>
  <main class="page">
    <div class="hello">
      <h1>{{ greeting }}</h1>
      <p v-if="fleet" data-test="fleet-summary">{{ fleet }}</p>
    </div>

    <div v-if="store.servers.length === 0" class="empty" data-test="empty-state">
      <p>{{ $t('fleet.empty') }}</p>
      <BaseButton variant="primary" @click="$router.push('/servers/new')">
        <Plus :size="18" aria-hidden="true" />
        {{ $t('actions.create') }}
      </BaseButton>
    </div>

    <template v-else>
      <AlertCard v-for="s in crashed" :key="s.id" :server="s" />
      <div class="grid" data-test="server-grid">
        <ServerCard v-for="s in others" :key="s.id" :server="s" />
      </div>
    </template>
  </main>
</template>

<style scoped>
.page {
  display: flex;
  flex-direction: column;
  gap: var(--s-5);
  max-width: var(--content-max);
  margin: 0 auto;
  padding: var(--s-2) var(--s-12) var(--s-12);
}
.hello {
  margin-bottom: var(--s-2);
}
h1 {
  font-size: var(--fs-3xl);
  font-weight: 800;
  letter-spacing: -0.015em;
}
.hello p {
  margin-top: var(--s-1);
  color: var(--ink-2);
  font-size: var(--fs-lg);
}
.grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(260px, 1fr));
  gap: var(--s-5);
}
.empty {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: var(--s-4);
  padding: var(--s-8);
  border-radius: var(--r-card);
  background: var(--surface);
  box-shadow: var(--shadow-card);
  font-size: var(--fs-lg);
}
@media (max-width: 719px) {
  .page {
    padding: var(--s-1) var(--s-5) calc(var(--bottom-bar-h) + var(--s-8));
  }
  h1 {
    font-size: var(--fs-2xl);
  }
  .grid {
    grid-template-columns: 1fr;
  }
}
</style>
