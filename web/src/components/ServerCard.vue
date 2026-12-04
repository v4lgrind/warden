<script setup lang="ts">
import { computed } from 'vue'
import { describeHealth, type ServerSummary } from '@/domain/server'
import { usePhrase } from '@/composables/phrase'
import { useFormat } from '@/composables/format'
import { useServersStore } from '@/stores/servers'
import { useAction } from '@/composables/action'
import BaseButton from './BaseButton.vue'
import StatePill from './StatePill.vue'
import ModsSummary from './ModsSummary.vue'

const props = defineProps<{ server: ServerSummary }>()
const phrase = usePhrase()
const { gigabytes } = useFormat()
const store = useServersStore()
const action = useAction()

const health = computed(() => phrase(describeHealth(props.server)))
const memoryRatio = computed(() =>
  props.server.memory ? Math.min(1, props.server.memory.usedMb / props.server.memory.limitMb) : 0,
)
</script>

<template>
  <article class="card" data-test="server-card" :class="`is-${server.state}`">
    <div class="tags">
      <StatePill :state="server.state" />
      <span v-if="server.lastCrash" class="badge bad" data-test="badge-crash">{{ $t('card.badge_crash') }}</span>
      <span v-if="server.logAlert" class="badge warn" data-test="badge-logs">{{ $t('card.badge_logs') }}</span>
    </div>
    <div>
      <h2 class="name" data-test="server-name">
        <RouterLink :to="`/servers/${server.id}`" class="stretched">{{ server.name }}</RouterLink>
      </h2>
      <p class="sub">
        {{ $t('card.subtitle', { type: $t(`type.${server.type}`), version: server.mcVersion, port: server.port }) }}
      </p>
      <ModsSummary :server="server" />
    </div>

    <p v-if="server.state === 'online' && server.players" class="players">
      <span class="big">{{ server.players.online }}</span>
      <span>{{ $t('card.players', { max: server.players.max }, server.players.online) }}</span>
    </p>
    <p v-else-if="server.state === 'starting' && server.startupProgress !== undefined" class="players">
      <span class="big">{{ server.startupProgress ?? 0 }}&#8239;%</span>
      <span>{{ $t('card.world_ready') }}</span>
    </p>

    <p v-if="server.memory && server.state === 'online'" class="meta" data-test="memory">
      {{ $t('card.memory', { used: gigabytes(server.memory.usedMb), limit: gigabytes(server.memory.limitMb) }) }}
    </p>

    <div v-if="server.state === 'starting' && server.startupProgress !== undefined" class="meter warn" aria-hidden="true">
      <i :style="{ width: `${server.startupProgress ?? 0}%` }" />
    </div>
    <div
      v-else-if="server.memory"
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

    <p class="health" data-test="health">{{ health }}</p>

    <p v-if="action.error.value" class="action-error" role="alert" data-test="action-error">{{ action.error.value }}</p>
    <BaseButton v-if="server.state === 'stopped'" class="lift" @click="action.run(() => store.start(server.id))">
      {{ $t('actions.start') }}
    </BaseButton>
  </article>
</template>

<style scoped>
.card {
  position: relative;
  display: flex;
  flex-direction: column;
  gap: var(--s-3);
  padding: var(--s-6);
  border-radius: var(--r-card);
  background: var(--surface);
  box-shadow: var(--shadow-card);
  transition: box-shadow var(--t-med) var(--ease-out);
}
.card:hover {
  box-shadow: var(--shadow-card), 0 0 0 1px var(--line-strong);
}
.card > :first-child {
  align-self: flex-start;
}
.tags {
  display: flex;
  flex-wrap: wrap;
  gap: var(--s-2);
}
.badge {
  padding: 4px 11px;
  border-radius: var(--r-pill);
  font-size: var(--fs-xs);
  font-weight: 700;
}
.badge.bad {
  background: var(--bad-tint);
  color: var(--bad);
}
.badge.warn {
  background: var(--warn-tint);
  color: var(--warn);
}
.name {
  font-size: var(--fs-xl);
  font-weight: 800;
  overflow-wrap: anywhere;
}
.stretched {
  text-decoration: none;
}
.stretched::after {
  content: '';
  position: absolute;
  inset: 0;
  border-radius: var(--r-card);
}
.stretched:focus-visible {
  outline: none;
}
.stretched:focus-visible::after {
  outline: 3px solid var(--action-ring);
  outline-offset: 2px;
}
.sub,
.meta {
  color: var(--ink-2);
  font-size: var(--fs-sm);
}
.meta + .meter {
  margin-top: calc(-1 * var(--s-2));
}
.players {
  display: flex;
  align-items: baseline;
  gap: var(--s-2);
  flex-wrap: wrap;
  color: var(--ink-2);
  font-size: var(--fs-md);
  font-weight: 600;
}
.big {
  color: var(--ink);
  font-size: var(--fs-num);
  font-weight: 800;
  line-height: 1;
  letter-spacing: -0.02em;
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
  transition: width 400ms var(--ease-out);
}
.meter.warn i {
  background: var(--warn);
}
.meter.high i {
  background: var(--bad);
}
.health {
  font-weight: 700;
}
.is-stopped .health {
  color: var(--ink-2);
  font-weight: 600;
}
.action-error {
  color: var(--bad);
  font-size: var(--fs-sm);
  font-weight: 700;
}
.lift {
  position: relative;
  z-index: 1;
  align-self: flex-start;
  margin-top: auto;
}
</style>
