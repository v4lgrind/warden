<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { TriangleAlert } from 'lucide-vue-next'
import { addMod, getMods, removeEntry, type ModEntry } from '@/api/mods'
import { rollbackVersion } from '@/api/versions'
import type { ServerSummary } from '@/domain/server'
import { useAction } from '@/composables/action'
import { useServersStore } from '@/stores/servers'
import BaseButton from './BaseButton.vue'

// The Docker image could not get a mod: Warden does not relaunch the server.
// Says which mod and offers the action that unblocks it.
const props = defineProps<{ server: ServerSummary }>()
const { t, te } = useI18n()
const store = useServersStore()
const action = useAction()

const failure = computed(() => props.server.imageFailure ?? null)
const entries = ref<ModEntry[]>([])
onMounted(async () => {
  if (!failure.value) return
  try {
    entries.value = (await getMods(props.server.id)).entries
  } catch {
    entries.value = []
  }
})

const loose = (s: string) => s.toLowerCase().replace(/[^a-z0-9]/g, '')
const slug = (ref: string) => ref.split('/').pop()!.split(':')[0]!
// The requested mod the image complained about (by title or by id).
const culprit = computed(() => {
  const subject = loose(failure.value?.subject ?? '')
  if (!subject) return null
  return entries.value.find((e) => loose(e.label) === subject || loose(slug(e.ref)) === subject) ?? null
})

const sentence = computed(() => {
  const f = failure.value
  if (!f) return ''
  const key = `image_failure.${f.code}`
  return te(key) ? t(key, { subject: f.subject, needs: f.needs ?? '', version: props.server.mcVersion }) : t('image_failure.unknown')
})

const startAfter = (f: () => Promise<unknown>) =>
  action.run(async () => {
    await f()
    await store.start(props.server.id)
  })
const remove = () => startAfter(() => removeEntry(props.server.id, culprit.value!.id))
const addNeeded = () => startAfter(() => addMod(props.server.id, failure.value!.needs!))
const rollback = () =>
  action.run(async () => {
    await rollbackVersion(props.server.id)
    await store.refresh()
  })
</script>

<template>
  <section v-if="failure" class="notice" role="alert" data-test="image-failure">
    <TriangleAlert :size="20" aria-hidden="true" />
    <div class="text">
      <p class="lead">{{ $t('image_failure.title') }}</p>
      <p>{{ sentence }}</p>
      <p v-if="action.error.value" class="error">{{ action.error.value }}</p>
    </div>
    <div class="buttons">
      <BaseButton v-if="server.versionChange" variant="primary" data-test="image-rollback" :loading="action.busy.value" @click="rollback">
        {{ $t('version.rollback', { version: server.versionChange.from }) }}
      </BaseButton>
      <BaseButton v-if="culprit" data-test="image-remove" :loading="action.busy.value" @click="remove">
        {{ $t('image_failure.remove', { name: culprit.label || failure.subject }) }}
      </BaseButton>
      <BaseButton v-if="failure.needs" data-test="image-add" :loading="action.busy.value" @click="addNeeded">
        {{ $t('image_failure.add', { name: failure.needs }) }}
      </BaseButton>
      <BaseButton @click="$router.push(`/servers/${server.id}/mods`)">{{ $t('image_failure.open_mods') }}</BaseButton>
      <BaseButton @click="$router.push(`/servers/${server.id}/logs`)">{{ $t('crash_notice.logs') }}</BaseButton>
    </div>
  </section>
</template>

<style scoped>
.notice {
  display: grid;
  grid-template-columns: auto 1fr;
  gap: var(--s-3) var(--s-4);
  padding: var(--s-5) var(--s-6);
  border-left: 4px solid var(--bad);
  border-radius: var(--r-card);
  background: var(--bad-tint);
  color: var(--ink);
}
.notice > svg {
  margin-top: 2px;
  color: var(--bad);
}
.text {
  display: flex;
  flex-direction: column;
  gap: var(--s-1);
}
.lead {
  font-weight: 800;
}
.buttons {
  display: flex;
  flex-wrap: wrap;
  grid-column: 2;
  gap: var(--s-2);
}
.error {
  color: var(--bad);
  font-weight: 700;
}
@media (max-width: 719px) {
  .notice {
    grid-template-columns: 1fr;
  }
  .buttons {
    grid-column: 1;
  }
}
</style>
