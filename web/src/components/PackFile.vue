<script setup lang="ts">
import { ref } from 'vue'
import { apiUpload } from '@/api/client'
import type { ModSource } from '@/api/mods'
import { useErrorText } from '@/composables/errors'

// Sending a modpack file the admin already has: folded away unless the file is required.
defineProps<{ source: ModSource; required: boolean; error?: string }>()
/** The staged file ("" for none). */
const token = defineModel<string>({ required: true })
const uploading = defineModel<boolean>('uploading', { required: true })

const errorText = useErrorText()
const open = ref(false)
const fileName = ref('')
const failed = ref('')

async function choose(ev: Event) {
  const file = (ev.target as HTMLInputElement).files?.[0]
  if (!file) return
  uploading.value = true
  failed.value = ''
  token.value = ''
  fileName.value = ''
  try {
    token.value = (await apiUpload<{ token: string }>('/api/servers/packfile', file)).token
    fileName.value = file.name
  } catch (e) {
    failed.value = errorText(e)
  } finally {
    uploading.value = false
  }
}
</script>

<template>
  <div class="field">
    <button v-if="!required" type="button" class="text" data-test="pack-own-file" :aria-expanded="open" @click="open = !open">
      {{ $t('create.pack.own_file') }}
    </button>
    <template v-if="open || required">
      <input id="f-pack-file" class="file-input" type="file" name="pack-file" accept=".mrpack,.zip" @change="choose" />
      <label for="f-pack-file" class="file-button" :aria-busy="uploading">{{ $t('create.pack.file_choose') }}</label>
      <p v-if="failed || error" class="error" role="alert" data-test="error-pack-upload">{{ failed || error }}</p>
      <p v-else-if="fileName" class="hint" data-test="pack-file-name">{{ $t('create.pack.file_sent', { name: fileName }) }}</p>
      <p v-else class="hint">{{ $t(`create.pack.file_hint.${source}`) }}</p>
    </template>
  </div>
</template>

<style scoped>
.field {
  display: flex;
  flex-direction: column;
  gap: 6px;
}
.hint {
  color: var(--ink-2);
  font-size: var(--fs-sm);
}
.error {
  color: var(--bad);
  font-size: var(--fs-sm);
  font-weight: 700;
}
.text {
  width: fit-content;
  min-height: 44px;
  padding: 0;
  border: 0;
  background: none;
  color: var(--ink);
  font: 700 var(--fs-md) var(--font);
  text-decoration: underline;
  text-underline-offset: 3px;
  cursor: pointer;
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
  width: fit-content;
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
/* On the sunk block of a chosen modpack. */
:global(.chosen .file-button) {
  background: var(--surface);
}
</style>
