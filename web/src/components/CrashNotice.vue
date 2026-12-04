<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { TriangleAlert } from 'lucide-vue-next'
import { describeCause, type ServerSummary } from '@/domain/server'
import { crashSeen } from '@/api/settings'
import { usePhrase } from '@/composables/phrase'
import { useAction } from '@/composables/action'
import { useServersStore } from '@/stores/servers'
import BaseButton from './BaseButton.vue'

// A crash Warden recovered from (or that left the server stopped), until the
// admin marks it seen. A server still crashed is told by the header instead.
const props = defineProps<{ server: ServerSummary }>()
const { locale } = useI18n()
const phrase = usePhrase()
const store = useServersStore()
const action = useAction()
const dismissed = ref<number | null>(null)

const crash = computed(() => props.server.lastCrash ?? null)
// An image failure is never relaunched by Warden: once the server runs again,
// the admin fixed it, and "restarted by itself" would be false.
const visible = computed(
  () =>
    crash.value &&
    !crash.value.cause.startsWith('image:') &&
    props.server.state !== 'crashed' &&
    dismissed.value !== crash.value.eventId,
)
const recovered = computed(() => props.server.state === 'online' || props.server.state === 'starting')

const time = computed(() => {
  if (!crash.value) return ''
  const at = new Date(crash.value.at)
  const today = at.toDateString() === new Date().toDateString()
  const opts: Intl.DateTimeFormatOptions = today
    ? { hour: '2-digit', minute: '2-digit' }
    : { day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit' }
  return new Intl.DateTimeFormat(locale.value, opts).format(at)
})
const cause = computed(() => (crash.value ? phrase(describeCause(crash.value.cause)) : ''))

function seen() {
  const id = crash.value?.eventId ?? null
  void action.run(async () => {
    await crashSeen(props.server.id)
    dismissed.value = id
    await store.refresh()
  })
}
</script>

<template>
  <section v-if="visible" class="notice" role="status" data-test="crash-notice">
    <TriangleAlert :size="20" aria-hidden="true" />
    <div class="text">
      <p class="lead">
        {{ $t('crash_notice.title', { time, cause }) }}<template v-if="recovered"> · {{ $t('crash_notice.recovered') }}</template>
      </p>
      <p v-if="action.error.value" class="error" role="alert">{{ action.error.value }}</p>
    </div>
    <div class="buttons">
      <BaseButton data-test="crash-seen" :loading="action.busy.value" @click="seen">{{ $t('crash_notice.seen') }}</BaseButton>
      <BaseButton @click="$router.push(`/servers/${server.id}/logs`)">{{ $t('crash_notice.logs') }}</BaseButton>
      <BaseButton
        v-if="crash?.cause === 'oom'"
        variant="primary"
        data-test="crash-raise-memory"
        @click="$router.push(`/servers/${server.id}/config?tab=warden`)"
      >
        {{ $t('crash_notice.raise_memory') }}
      </BaseButton>
    </div>
  </section>
</template>

<style scoped>
.notice {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--s-4);
  padding: var(--s-4) var(--s-5);
  border-radius: var(--r-card);
  background: var(--warn-tint);
  color: var(--warn);
}
.text {
  flex: 1;
  min-width: 200px;
}
.lead {
  color: var(--ink);
  font-weight: 700;
}
.error {
  color: var(--bad);
  font-size: var(--fs-sm);
  font-weight: 700;
}
.buttons {
  display: flex;
  flex-wrap: wrap;
  gap: var(--s-2);
}
</style>
