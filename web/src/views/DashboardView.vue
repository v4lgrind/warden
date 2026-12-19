<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { Plus } from 'lucide-vue-next'
import { sortForDashboard, summarizeFleet } from '@/domain/server'
import { useServersStore } from '@/stores/servers'
import AlertCard from '@/components/AlertCard.vue'
import BaseButton from '@/components/BaseButton.vue'
import ServerCard from '@/components/ServerCard.vue'
import { useErrorText } from '@/composables/errors'
import { ApiError } from '@/api/client'

const { t } = useI18n()
const store = useServersStore()
const translate = useErrorText()
const errorText = (code: string) => translate(new ApiError(0, code))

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
      <div>
        <h1>{{ greeting }}</h1>
        <p v-if="fleet" data-test="fleet-summary">{{ fleet }}</p>
      </div>
      <!-- Phone only: the desktop top bar already has this button. -->
      <BaseButton
        v-if="store.servers.length"
        variant="primary"
        class="phone"
        data-test="hello-create"
        :aria-label="$t('actions.create')"
        @click="$router.push('/servers/new')"
      >
        <Plus :size="18" aria-hidden="true" />
        {{ $t('actions.create_short') }}
      </BaseButton>
    </div>

    <p v-if="store.error" class="load-error" role="alert" data-test="load-error">{{ errorText(store.error) }}</p>
    <div v-else-if="!store.loaded" class="grid" aria-busy="true">
      <div v-for="n in 3" :key="n" class="skeleton" />
    </div>
    <div v-else-if="store.servers.length === 0" class="empty" data-test="empty-state">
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
  display: flex;
  align-items: flex-end;
  gap: var(--s-4);
  margin-bottom: var(--s-2);
}
.hello > div {
  flex: 1;
}
.hello .phone {
  display: none;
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
.load-error {
  padding: var(--s-6);
  border-radius: var(--r-card);
  background: var(--bad-tint);
  color: var(--bad);
  font-weight: 700;
}
.skeleton {
  height: 220px;
  border-radius: var(--r-card);
  background: var(--surface);
  animation: breathe 1.4s ease-in-out infinite;
}
@keyframes breathe {
  50% {
    opacity: 0.55;
  }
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
    padding: var(--s-1) var(--s-5) var(--s-8);
  }
  .hello .phone {
    display: inline-flex;
  }
  h1 {
    font-size: var(--fs-2xl);
  }
  .grid {
    grid-template-columns: 1fr;
  }
}
</style>
