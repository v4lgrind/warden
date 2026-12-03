<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { ArrowLeft, TriangleAlert } from 'lucide-vue-next'
import { describeCrash, describeHealth } from '@/domain/server'
import { usePhrase } from '@/composables/phrase'
import { useFormat } from '@/composables/format'
import { useServersStore } from '@/stores/servers'
import { useAction } from '@/composables/action'
import BaseButton from '@/components/BaseButton.vue'
import ConsolePanel from '@/components/ConsolePanel.vue'
import CrashNotice from '@/components/CrashNotice.vue'
import DangerZone from '@/components/DangerZone.vue'
import StatePill from '@/components/StatePill.vue'
import ComingSoonView from './ComingSoonView.vue'
import ConfigSection from './ConfigSection.vue'
import PlayersSection from './PlayersSection.vue'
import NotFoundView from './NotFoundView.vue'

const props = defineProps<{ id: string; section?: string }>()
const store = useServersStore()
const phrase = usePhrase()
const { number, gigabytes, relative } = useFormat()
const action = useAction()
// While configuration changes are unsaved, the save bar takes the phone's thumb rail.
const configDirty = ref(false)

const SECTIONS = [
  { id: 'overview', milestone: '' },
  { id: 'config', milestone: '' },
  { id: 'mods', milestone: 'J4' },
  { id: 'backups', milestone: 'J3' },
  { id: 'logs', milestone: 'J3' },
  { id: 'tasks', milestone: 'J5' },
  { id: 'players', milestone: '' },
] as const

const server = computed(() => store.byId(props.id))
const current = computed(() => SECTIONS.find((s) => s.id === (props.section ?? 'overview')))
watch(() => current.value?.id, () => (configDirty.value = false))
const health = computed(() => (server.value ? phrase(describeHealth(server.value)) : ''))

const cause = computed(() => (server.value ? phrase(describeCrash(server.value)) : ''))
const memoryRatio = computed(() => {
  const m = server.value?.memory
  return m ? Math.min(1, m.usedMb / m.limitMb) : 0
})

</script>

<template>
  <main v-if="!store.loaded" class="page" aria-busy="true" />
  <NotFoundView v-else-if="!server || !current" />
  <main v-else class="page">
    <RouterLink to="/" class="back">
      <ArrowLeft :size="18" aria-hidden="true" />
      {{ $t('nav.servers') }}
    </RouterLink>

    <section class="header" :class="{ 'is-crashed': server.state === 'crashed' }" data-test="server-header">
      <div v-if="server.state === 'crashed'" class="crash-icon" data-test="crash-icon" aria-hidden="true">
        <TriangleAlert :size="26" />
      </div>
      <div class="who">
        <StatePill :state="server.state" />
        <h1>{{ server.name }}</h1>
        <p class="sub">
          {{ $t('card.subtitle', { type: $t(`type.${server.type}`), version: server.mcVersion, port: server.port }) }}
        </p>
        <template v-if="server.state === 'crashed'">
          <p class="cause" data-test="crash-cause">{{ cause }} {{ $t('crash.when', { when: relative(server.stateSince) }) }}</p>
          <p class="sub">{{ health }}</p>
        </template>
        <p v-else class="health" data-test="health">{{ health }}</p>
        <p v-if="action.error.value" class="action-error" role="alert" data-test="action-error">{{ action.error.value }}</p>
      </div>
      <div class="actions" :class="{ 'rail-hidden': configDirty }" data-test="server-actions">
        <template v-if="server.state === 'online' || server.state === 'unresponsive'">
          <BaseButton @click="action.run(() => store.stop(id))">{{ $t('actions.stop') }}</BaseButton>
          <BaseButton variant="primary" @click="action.run(() => store.restart(id))">{{ $t('actions.restart') }}</BaseButton>
        </template>
        <template v-else-if="server.state === 'crashed'">
          <BaseButton @click="$router.push(`/servers/${server.id}/logs`)">{{ $t('actions.see_logs') }}</BaseButton>
          <BaseButton variant="primary" @click="action.run(() => store.restart(id))">{{ $t('actions.restart') }}</BaseButton>
        </template>
        <BaseButton v-else-if="server.state === 'stopped'" variant="primary" @click="action.run(() => store.start(id))">
          {{ $t('actions.start') }}
        </BaseButton>
        <BaseButton v-else-if="server.state === 'starting'" @click="action.run(() => store.stop(id))">
          {{ $t('actions.stop') }}
        </BaseButton>
      </div>
    </section>

    <nav class="tabs" :aria-label="$t('section.label')">
      <RouterLink
        v-for="s in SECTIONS"
        :key="s.id"
        data-test="section-tab"
        :to="s.id === 'overview' ? `/servers/${server.id}` : `/servers/${server.id}/${s.id}`"
        :aria-current="current.id === s.id ? 'page' : undefined"
      >
        {{ $t(`section.${s.id}`) }}
      </RouterLink>
    </nav>

    <ConfigSection v-if="current.id === 'config'" :key="server.id" :server="server" @dirty="configDirty = $event" />
    <PlayersSection v-else-if="current.id === 'players'" :key="`p-${server.id}`" :server="server" />
    <ComingSoonView v-else-if="current.id !== 'overview'" embedded class="embedded" :title-key="`section.${current.id}`" :milestone="current.milestone" />

    <template v-else>
      <CrashNotice :server="server" />
      <section v-if="server.state === 'online' && server.players" class="vitals" data-test="vitals" aria-labelledby="vitals-title">
        <h2 id="vitals-title" class="visually-hidden">{{ $t('vitals.title') }}</h2>
        <p class="players">
          <span class="big">{{ server.players.online }}</span>
          <span>{{ $t('card.players', { max: server.players.max }, server.players.online) }}</span>
        </p>
        <div v-if="server.memory" class="mem">
          <p class="meta" data-test="memory">
            {{ $t('card.memory', { used: gigabytes(server.memory.usedMb), limit: gigabytes(server.memory.limitMb) }) }}
          </p>
          <div
            class="meter"
            :class="{ high: memoryRatio >= 0.9 }"
            role="meter"
            :aria-label="$t('card.memory_label')"
            :aria-valuenow="server.memory.usedMb"
            aria-valuemin="0"
            :aria-valuemax="server.memory.limitMb"
          >
            <i :style="{ width: `${memoryRatio * 100}%` }" />
          </div>
        </div>
        <p v-if="server.cpuPercent !== null" class="meta">{{ $t('vitals.cpu', { v: number(server.cpuPercent, 0) }) }}</p>
      </section>

      <ConsolePanel :key="server.id" :server-id="server.id" :online="server.state === 'online'" />
      <DangerZone :server="server" />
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
  padding: 0 var(--s-12) var(--s-12);
}
.back {
  display: inline-flex;
  align-items: center;
  gap: var(--s-1);
  align-self: flex-start;
  color: var(--ink-2);
  font-weight: 700;
  text-decoration: none;
}
.back:hover {
  color: var(--ink);
}
.header {
  display: flex;
  align-items: flex-end;
  justify-content: space-between;
  gap: var(--s-6);
  padding: var(--s-6) var(--s-8);
  border-radius: var(--r-card);
  background: var(--surface);
  box-shadow: var(--shadow-card);
}
.who {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: var(--s-2);
  min-width: 0;
}
h1 {
  font-size: var(--fs-3xl);
  font-weight: 800;
  letter-spacing: -0.015em;
  overflow-wrap: anywhere;
}
.sub {
  color: var(--ink-2);
  font-size: var(--fs-sm);
}
.health {
  font-size: var(--fs-lg);
  font-weight: 700;
}
.action-error {
  color: var(--bad);
  font-weight: 700;
}
.actions {
  display: flex;
  flex: none;
  gap: var(--s-3);
}
.tabs {
  display: flex;
  gap: var(--s-1);
  align-self: flex-start;
  max-width: 100%;
  padding: 5px;
  overflow-x: auto;
  border-radius: var(--r-pill);
  background: var(--surface);
  box-shadow: var(--shadow-card);
  scrollbar-width: none;
}
.tabs a {
  flex: none;
  padding: 8px 16px;
  border-radius: var(--r-pill);
  color: var(--ink-2);
  font-weight: 700;
  text-decoration: none;
  transition: background-color var(--t-fast) var(--ease-out);
}
.tabs a:hover {
  color: var(--ink);
  background: var(--ground);
}
.tabs a[aria-current='page'] {
  background: var(--ink);
  color: var(--on-ink);
}
.embedded {
  margin: 0;
}
.header.is-crashed {
  align-items: center;
  justify-content: flex-start;
}
.header.is-crashed .actions {
  margin-left: auto;
}
.crash-icon {
  display: grid;
  flex: none;
  place-items: center;
  width: 56px;
  height: 56px;
  border-radius: var(--r-control);
  background: var(--bad-tint);
  color: var(--bad);
}
.cause {
  font-size: var(--fs-lg);
  font-weight: 700;
}
.vitals {
  display: grid;
  grid-template-columns: auto 1fr auto;
  align-items: center;
  gap: var(--s-8);
  padding: var(--s-6) var(--s-8);
  border-radius: var(--r-card);
  background: var(--surface);
  box-shadow: var(--shadow-card);
}
.players {
  display: flex;
  align-items: baseline;
  gap: var(--s-2);
  color: var(--ink-2);
  font-weight: 600;
}
.big {
  color: var(--ink);
  font-size: var(--fs-num);
  font-weight: 800;
  line-height: 1;
  letter-spacing: -0.02em;
}
.mem {
  display: flex;
  flex-direction: column;
  gap: var(--s-2);
}
.meta {
  color: var(--ink-2);
  font-size: var(--fs-sm);
}
.meter {
  height: 8px;
  border-radius: var(--r-pill);
  background: var(--meter-track);
  overflow: hidden;
}
.meter i {
  display: block;
  height: 100%;
  border-radius: inherit;
  background: var(--ink);
}
.meter.high i {
  background: var(--bad);
}
@media (max-width: 899px) {
  .vitals {
    grid-template-columns: 1fr;
    gap: var(--s-4);
  }
  .header.is-crashed {
    flex-wrap: wrap;
    align-items: flex-start;
  }
}
@media (max-width: 719px) {
  .page {
    padding: 0 var(--s-5) calc(var(--bottom-bar-h) + 76px + var(--s-8));
  }
  .header {
    padding: var(--s-5);
  }
  h1 {
    font-size: var(--fs-2xl);
  }
  /* Thumb rail: the server's actions sit just above the bottom bar. */
  .actions {
    position: fixed;
    inset: auto 0 calc(var(--bottom-bar-h) + env(safe-area-inset-bottom));
    z-index: 9;
    padding: var(--s-3) var(--s-5);
    background: var(--ground-translucent);
    backdrop-filter: blur(8px);
  }
  .actions > * {
    flex: 1;
  }
  .actions:empty,
  .actions.rail-hidden {
    display: none;
  }
}
</style>
