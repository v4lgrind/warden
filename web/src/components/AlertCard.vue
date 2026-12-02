<script setup lang="ts">
import { computed } from 'vue'
import { TriangleAlert } from 'lucide-vue-next'
import { describeHealth, type ServerSummary } from '@/domain/server'
import { usePhrase } from '@/composables/phrase'
import { useFormat } from '@/composables/format'
import { useServersStore } from '@/stores/servers'
import BaseButton from './BaseButton.vue'

const props = defineProps<{ server: ServerSummary }>()
const phrase = usePhrase()
const { relative } = useFormat()
const store = useServersStore()
const health = computed(() => phrase(describeHealth(props.server)))
</script>

<template>
  <section class="alert" data-test="alert-card" role="alert" :aria-labelledby="`alert-${server.id}`">
    <div class="icon" aria-hidden="true"><TriangleAlert :size="24" /></div>
    <div class="text">
      <h2 :id="`alert-${server.id}`">
        {{ $t('alert.title', { name: server.name, when: relative(server.stateSince) }) }}
      </h2>
      <p v-if="server.crash"><code class="reason">{{ server.crash.reason }}</code></p>
      <p>{{ health }}</p>
    </div>
    <div class="actions">
      <BaseButton @click="$router.push(`/servers/${server.id}/logs`)">{{ $t('actions.see_logs') }}</BaseButton>
      <BaseButton variant="primary" @click="store.restart(server.id)">{{ $t('actions.restart') }}</BaseButton>
    </div>
  </section>
</template>

<style scoped>
.alert {
  display: flex;
  align-items: center;
  gap: var(--s-5);
  padding: var(--s-5) var(--s-6);
  border-radius: var(--r-card);
  background: var(--surface);
  box-shadow: var(--shadow-card);
}
.icon {
  display: grid;
  flex: none;
  place-items: center;
  width: 48px;
  height: 48px;
  border-radius: var(--r-control);
  background: var(--bad-tint);
  color: var(--bad);
}
.text {
  flex: 1;
  min-width: 0;
}
h2 {
  font-size: var(--fs-lg);
  font-weight: 800;
  overflow-wrap: anywhere;
}
p {
  margin-top: 2px;
  color: var(--ink-2);
}
.reason {
  padding: 1px 6px;
  border-radius: 6px;
  background: var(--ground);
  color: var(--ink);
  font: 500 var(--fs-sm) / 1.6 ui-monospace, 'SFMono-Regular', Menlo, monospace;
  overflow-wrap: anywhere;
}
.actions {
  display: flex;
  flex: none;
  gap: var(--s-3);
}
@media (max-width: 899px) {
  .alert {
    flex-wrap: wrap;
    align-items: flex-start;
  }
  .text {
    flex-basis: calc(100% - 48px - var(--s-5));
  }
  .actions {
    width: 100%;
  }
  .actions > * {
    flex: 1;
  }
}
</style>
