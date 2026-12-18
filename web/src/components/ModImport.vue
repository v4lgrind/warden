<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { importMod, type ImportedMod } from '@/api/mods'
import { useErrorText } from '@/composables/errors'

// Jars the admin already has (or zips of jars): dropped here or picked, sent one after the other.
const props = defineProps<{ serverId: string }>()
const emit = defineEmits<{ changed: [] }>()
const { t } = useI18n()
const errorText = useErrorText()

const depth = ref(0) // dragenter/dragleave also fire on the children
const busy = ref(false)
const errors = ref<string[]>([])
const done = ref<ImportedMod[]>([])

async function send(files: File[]) {
  if (!files.length || busy.value) return
  busy.value = true
  errors.value = []
  done.value = []
  for (const file of files) {
    try {
      done.value.push(...(await importMod(props.serverId, file)))
    } catch (e) {
      errors.value.push(t('mods.import.failed', { file: file.name, reason: errorText(e) }))
    }
  }
  busy.value = false
  if (done.value.length) emit('changed')
}
function picked(ev: Event) {
  const input = ev.target as HTMLInputElement
  void send([...(input.files ?? [])])
  input.value = ''
}
function dropped(ev: DragEvent) {
  depth.value = 0
  void send([...(ev.dataTransfer?.files ?? [])])
}
const doneText = (m: ImportedMod) =>
  m.folder === 'downloads'
    ? t('mods.import.done_pack', { file: m.file, name: m.packMod ?? m.file })
    : t('mods.import.done', { file: m.file })

// A file dropped next to the zone would be opened by the browser, leaving Warden.
const keep = (ev: DragEvent) => ev.preventDefault()
onMounted(() => {
  window.addEventListener('dragover', keep)
  window.addEventListener('drop', keep)
})
onBeforeUnmount(() => {
  window.removeEventListener('dragover', keep)
  window.removeEventListener('drop', keep)
})
</script>

<template>
  <div
    class="drop"
    :class="{ over: depth > 0 }"
    data-test="mod-import"
    @dragenter.prevent="depth++"
    @dragover.prevent
    @dragleave.prevent="depth = Math.max(0, depth - 1)"
    @drop.prevent="dropped"
  >
    <p class="lead">{{ $t('mods.import.lead') }}</p>
    <input id="mod-import-file" class="file-input" type="file" accept=".jar,.zip" multiple :disabled="busy" @change="picked" />
    <label for="mod-import-file" class="file-button">{{ $t('mods.import.choose') }}</label>
    <p v-if="busy" class="sending" role="status" data-test="import-sending">{{ $t('mods.import.sending') }}</p>
    <ul v-if="done.length" class="done" role="status" data-test="import-done">
      <li v-for="m in done" :key="m.file">{{ doneText(m) }}</li>
    </ul>
    <ul v-if="errors.length" class="error" role="alert" data-test="import-error">
      <li v-for="e in errors" :key="e">{{ e }}</li>
    </ul>
  </div>
</template>

<style scoped>
.drop {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--s-3);
  margin-top: var(--s-2);
  padding: var(--s-4);
  border: 2px dashed var(--line-strong);
  border-radius: var(--r-control);
}
.drop.over {
  border-color: var(--action);
  background: var(--surface-sunk);
}
.lead {
  flex: 1 1 16rem;
  color: var(--ink-2);
  font-size: var(--fs-sm);
}
.sending {
  flex-basis: 100%;
  color: var(--ink-2);
  font-size: var(--fs-sm);
  font-weight: 700;
}
.error,
.done {
  flex-basis: 100%;
  margin: 0;
  padding: 0;
  font-size: var(--fs-sm);
  list-style: none;
}
.error {
  color: var(--bad);
  font-weight: 700;
}
.done {
  color: var(--ok);
  font-weight: 700;
}
</style>
