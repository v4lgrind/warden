<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { TriangleAlert } from 'lucide-vue-next'
import { getMods, removeEntry, type ModEntry } from '@/api/mods'
import { rollbackVersion } from '@/api/versions'
import type { ServerSummary } from '@/domain/server'
import { useAction } from '@/composables/action'
import { useFormat } from '@/composables/format'
import { useServersStore } from '@/stores/servers'
import BaseButton from './BaseButton.vue'
import InlineConfirm from './InlineConfirm.vue'

// The Docker image could not get a mod: Warden does not relaunch the server.
// Says which mod and offers the action that unblocks it.
const props = defineProps<{ server: ServerSummary }>()
const { t, te } = useI18n()
const store = useServersStore()
const action = useAction()

const failure = computed(() => props.server.imageFailure ?? null)
const entries = ref<ModEntry[]>([])
// Loaded for each new failure, also one that arrives while the page is open.
watch(
  () => failure.value?.code + '\u0000' + failure.value?.subject,
  async () => {
    if (!failure.value) return
    try {
      entries.value = (await getMods(props.server.id)).entries
    } catch {
      entries.value = []
    }
  },
  { immediate: true },
)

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
  // Outside a modpack there is no downloads folder or pack: the mod has to go.
  const outsidePack = (f.code === 'manual_download_needed' || f.code === 'download_failed') && !props.server.pack
  const key = outsidePack ? `image_failure.${f.code}_mod` : `image_failure.${f.code}`
  const folder = `servers/${props.server.id}/downloads`
  return te(key) ? t(key, { subject: f.subject, needs: f.needs ?? '', version: props.server.mcVersion, folder }) : t('image_failure.unknown')
})

const startAfter = (f: () => Promise<unknown>) =>
  action.run(async () => {
    await f()
    await store.start(props.server.id)
  })
const remove = () => startAfter(() => removeEntry(props.server.id, culprit.value!.id))
// Going back loses what was played since: asked first, as in Configuration.
// The server starts again by itself (Warden relaunches it after the rollback).
const { dateTime } = useFormat()
const confirmRollback = ref(false)
// A mod update has no version to name: "Revenir à" would name nothing.
const rollbackLabel = computed(() => {
  const c = props.server.versionChange
  if (!c) return ''
  return c.kind === 'mods' ? t('version.rollback_mods') : t('version.rollback', { version: c.from })
})
const rollbackQuestion = computed(() => {
  const c = props.server.versionChange
  if (!c) return ''
  const when = dateTime(c.at)
  return c.kind === 'mods' ? t('version.rollback_mods_question', { when }) : t('version.rollback_question', { when, version: c.from })
})
const rollback = () =>
  action.run(async () => {
    await rollbackVersion(props.server.id)
    confirmRollback.value = false
    await store.refresh()
  })
</script>

<template>
  <section v-if="failure" class="notice" role="alert" data-test="image-failure">
    <TriangleAlert :size="20" aria-hidden="true" />
    <div class="text">
      <p class="lead">{{ $t('image_failure.title') }}</p>
      <p>{{ sentence }}</p>
      <ul v-if="failure.files?.length" class="files">
        <li v-for="f in failure.files" :key="f.file" data-test="manual-file">
          <span class="mod">{{ f.mod }}</span>
          <code>{{ f.file }}</code>
          <!-- A refused download's link is the refused file itself. -->
          <a v-if="failure.code === 'manual_download_needed'" :href="f.url" target="_blank" rel="noopener noreferrer">{{
            $t('image_failure.download_page')
          }}</a>
        </li>
      </ul>
      <p v-if="action.error.value" class="error">{{ action.error.value }}</p>
      <InlineConfirm
        v-if="confirmRollback && server.versionChange"
        data-test="image-rollback-confirm"
        :question="rollbackQuestion"
        :confirm="rollbackLabel"
        :busy="action.busy.value"
        danger
        @ok="rollback"
        @cancel="confirmRollback = false"
      />
    </div>
    <div class="buttons">
      <BaseButton
        v-if="server.versionChange && !confirmRollback"
        variant="primary"
        data-test="image-rollback"
        :disabled="action.busy.value"
        @click="confirmRollback = true"
      >
        {{ rollbackLabel }}
      </BaseButton>
      <BaseButton v-if="culprit" data-test="image-remove" :loading="action.busy.value" @click="remove">
        {{ $t('image_failure.remove', { name: culprit.label || failure.subject }) }}
      </BaseButton>
      <!-- The log names the mod id, not always its Modrinth slug: searched, not added blindly. -->
      <BaseButton
        v-if="failure.needs"
        data-test="image-search-needed"
        @click="$router.push({ path: `/servers/${server.id}/mods`, query: { q: failure.needs } })"
      >
        {{ $t('image_failure.search', { name: failure.needs }) }}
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
.files {
  display: flex;
  flex-direction: column;
  gap: var(--s-1);
  margin: var(--s-1) 0 0;
  padding: 0;
  list-style: none;
}
.files li {
  display: flex;
  flex-wrap: wrap;
  align-items: baseline;
  gap: 0 var(--s-2);
}
.files .mod {
  font-weight: 700;
}
.files code {
  overflow-wrap: anywhere;
  color: var(--ink-2);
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
