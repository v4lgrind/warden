<script setup lang="ts">
import { nextTick, onBeforeUnmount, ref } from 'vue'
import { composeDownloadUrl, getCompose } from '@/api/versions'
import { useErrorText } from '@/composables/errors'
import type { CodeEditor } from './codeEditor'
import BaseButton from '../BaseButton.vue'

// The compose.yaml Warden keeps next to the server, read-only: passwords
// hidden on screen, complete in the downloaded file.
const props = defineProps<{ serverId: string }>()
const errorText = useErrorText()

const open = ref(false)
const content = ref('')
const error = ref('')
const copied = ref(false)
const host = ref<HTMLElement | null>(null)
let editor: CodeEditor | null = null

async function show() {
  if (open.value) {
    open.value = false
    editor?.destroy()
    editor = null
    return
  }
  error.value = ''
  try {
    content.value = (await getCompose(props.serverId)).content
    open.value = true
    await nextTick()
    const { createEditor } = await import('./codeEditor')
    if (host.value) editor = createEditor(host.value, content.value, 'yaml', () => {}, { readOnly: true })
  } catch (e) {
    error.value = errorText(e)
  }
}

async function copy() {
  try {
    await navigator.clipboard.writeText(content.value)
    copied.value = true
    setTimeout(() => (copied.value = false), 2000)
  } catch (e) {
    error.value = errorText(e)
  }
}

onBeforeUnmount(() => editor?.destroy())
</script>

<template>
  <section class="compose" aria-labelledby="compose-title">
    <div class="line">
      <div>
        <h3 id="compose-title">{{ $t('compose.title') }}</h3>
        <p class="hint">{{ $t('compose.lead') }}</p>
      </div>
      <BaseButton data-test="compose-show" :aria-expanded="open" @click="show">
        {{ open ? $t('compose.hide') : $t('compose.show') }}
      </BaseButton>
    </div>
    <template v-if="open">
      <div ref="host" class="code" data-test="compose-code" />
      <p class="hint">{{ $t('compose.masked') }}</p>
      <div class="buttons">
        <BaseButton data-test="compose-copy" @click="copy">{{ $t('compose.copy') }}</BaseButton>
        <a class="download" data-test="compose-download" :href="composeDownloadUrl(serverId)" download>{{ $t('compose.download') }}</a>
        <span v-if="copied" class="ok" role="status" data-test="compose-copied">{{ $t('compose.copied') }}</span>
      </div>
    </template>
    <p v-if="error" class="error" role="alert">{{ error }}</p>
  </section>
</template>

<style scoped>
.compose {
  display: flex;
  flex-direction: column;
  gap: var(--s-3);
  padding-top: var(--s-5);
  border-top: 1px solid var(--line);
}
.line {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: var(--s-3);
}
h3 {
  font-size: var(--fs-md);
  font-weight: 800;
}
.code {
  max-height: min(70vh, 760px);
  overflow: auto;
  border: 1px solid var(--line-strong);
  border-radius: 14px;
}
.buttons {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--s-3);
}
.download {
  display: inline-flex;
  align-items: center;
  min-height: 44px;
  color: var(--ink);
  font-weight: 700;
}
.hint {
  color: var(--ink-2);
  font-size: var(--fs-sm);
}
.ok {
  color: var(--ok);
  font-weight: 700;
}
.error {
  color: var(--bad);
  font-weight: 700;
}
</style>
