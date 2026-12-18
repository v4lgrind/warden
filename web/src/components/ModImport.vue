<script setup lang="ts">
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { importMod, type ImportedMod } from '@/api/mods'
import { useErrorText } from '@/composables/errors'

// A jar the admin already has (or a zip of jars): dropped here or picked.
const props = defineProps<{ serverId: string }>()
const emit = defineEmits<{ changed: [] }>()
const { t } = useI18n()
const errorText = useErrorText()

const over = ref(false)
const busy = ref(false)
const error = ref('')
const done = ref<ImportedMod[]>([])

async function send(file: File | undefined) {
  if (!file || busy.value) return
  busy.value = true
  error.value = ''
  done.value = []
  try {
    done.value = await importMod(props.serverId, file)
    emit('changed')
  } catch (e) {
    error.value = errorText(e)
  } finally {
    busy.value = false
  }
}
function picked(ev: Event) {
  const input = ev.target as HTMLInputElement
  void send(input.files?.[0])
  input.value = ''
}
function dropped(ev: DragEvent) {
  over.value = false
  void send(ev.dataTransfer?.files[0])
}
const doneText = (m: ImportedMod) =>
  m.folder === 'downloads'
    ? t('mods.import.done_pack', { file: m.file, name: m.packMod ?? m.file })
    : t('mods.import.done', { file: m.file })
</script>

<template>
  <div
    class="drop"
    :class="{ over }"
    data-test="mod-import"
    @dragenter.prevent="over = true"
    @dragover.prevent="over = true"
    @dragleave.prevent="over = false"
    @drop.prevent="dropped"
  >
    <p class="lead">{{ $t('mods.import.lead') }}</p>
    <input id="mod-import-file" class="file-input" type="file" accept=".jar,.zip" @change="picked" />
    <label for="mod-import-file" class="file-button" :aria-busy="busy">{{ $t('mods.import.choose') }}</label>
    <p v-if="error" class="error" role="alert" data-test="import-error">{{ error }}</p>
    <ul v-else-if="done.length" class="done" role="status" data-test="import-done">
      <li v-for="m in done" :key="m.file">{{ doneText(m) }}</li>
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
.file-input {
  position: absolute;
  width: 1px;
  height: 1px;
  opacity: 0;
}
.file-button {
  display: inline-flex;
  align-items: center;
  min-height: 44px;
  padding: 0 var(--s-5);
  border-radius: var(--r-control);
  background: var(--surface-sunk);
  color: var(--ink);
  font: 700 var(--fs-md) / 1 var(--font);
  cursor: pointer;
}
.file-button:hover {
  background: var(--surface-sunk-hover);
}
.file-input:focus-visible + .file-button {
  outline: 3px solid var(--action-ring);
  outline-offset: 2px;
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
