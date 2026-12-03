<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { FileText } from 'lucide-vue-next'
import { ApiError } from '@/api/client'
import { listFiles, readFile, writeFile, type FileInfo } from '@/api/files'
import type { ServerSummary } from '@/domain/server'
import { useErrorText } from '@/composables/errors'
import { useServersStore } from '@/stores/servers'
import type { CodeEditor } from '@/components/config/codeEditor'
import SaveBar from '@/components/config/SaveBar.vue'

const props = defineProps<{ server: ServerSummary }>()
const emit = defineEmits<{ dirty: [boolean] }>()
const { t } = useI18n()
const errorText = useErrorText()
const store = useServersStore()

const files = ref<FileInfo[]>([])
const filter = ref('')
const selected = ref<string | null>(null)
const original = ref('')
const content = ref('')
const error = ref('')
const busy = ref(false)
const host = ref<HTMLElement>()
let editor: CodeEditor | null = null

const shown = computed(() => {
  const q = filter.value.trim().toLowerCase()
  return q ? files.value.filter((f) => f.path.toLowerCase().includes(q)) : files.value
})
const dirty = computed(() => selected.value !== null && content.value !== original.value)
watch(dirty, (d) => emit('dirty', d))

onMounted(async () => {
  try {
    files.value = await listFiles(props.server.id)
  } catch (e) {
    error.value = errorText(e)
  }
})
onBeforeUnmount(() => {
  editor?.destroy()
  emit('dirty', false)
})

async function open(path: string) {
  if (dirty.value && !window.confirm?.(t('files.discard'))) return
  error.value = ''
  try {
    const text = await readFile(props.server.id, path)
    selected.value = path
    original.value = text
    content.value = text
    const { createEditor } = await import('@/components/config/codeEditor')
    editor?.destroy()
    if (host.value) {
      host.value.innerHTML = ''
      editor = createEditor(host.value, text, path.split('.').pop() ?? '', (doc) => (content.value = doc))
    }
  } catch (e) {
    error.value = errorText(e)
  }
}

function cancel() {
  content.value = original.value
  editor?.setDoc(original.value)
  error.value = ''
}

async function save() {
  if (!selected.value) return
  busy.value = true
  error.value = ''
  try {
    await writeFile(props.server.id, selected.value, content.value)
    original.value = content.value
    await store.refresh()
  } catch (e) {
    if (e instanceof ApiError && e.code === 'syntax_error' && e.line) {
      editor?.markError(e.line)
      error.value = t('files.syntax_error_line', { line: e.line })
    } else {
      error.value = errorText(e)
    }
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <section class="files">
    <aside class="list">
      <label class="visually-hidden" for="file-filter">{{ $t('files.filter') }}</label>
      <input id="file-filter" v-model="filter" type="search" data-test="file-filter" :placeholder="$t('files.filter')" />
      <ul>
        <li v-for="f in shown" :key="f.path">
          <button type="button" data-test="file-item" :aria-current="selected === f.path || undefined" @click="open(f.path)">
            <FileText :size="16" aria-hidden="true" />
            <span>{{ f.path }}</span>
          </button>
        </li>
      </ul>
      <p v-if="!files.length" class="empty">{{ $t('files.none') }}</p>
    </aside>
    <div class="editor">
      <p v-if="!selected" class="hint">{{ $t('files.pick') }}</p>
      <p v-else class="path">{{ selected }}</p>
      <div ref="host" class="host" :hidden="!selected" />
      <p v-if="error" class="error" role="alert" data-test="file-error">{{ error }}</p>
      <p class="warning">{{ $t('files.warning') }}</p>
    </div>
    <SaveBar v-if="dirty" :count="1" :busy="busy" @cancel="cancel" @save="save" />
  </section>
</template>

<style scoped>
.files {
  display: grid;
  grid-template-columns: minmax(220px, 320px) 1fr;
  gap: var(--s-5);
  align-items: start;
}
.list,
.editor {
  display: flex;
  flex-direction: column;
  gap: var(--s-3);
  min-width: 0;
  padding: var(--s-4);
  border-radius: var(--r-card);
  background: var(--surface);
  box-shadow: var(--shadow-card);
}
.list input {
  min-height: 40px;
  padding: 0 var(--s-3);
  border: 1px solid var(--line-strong);
  border-radius: var(--r-control);
  background: var(--surface);
  color: var(--ink);
  font: 500 var(--fs-sm) var(--font);
}
.list ul {
  display: flex;
  flex-direction: column;
  max-height: 60vh;
  margin: 0;
  padding: 0;
  overflow: auto;
  list-style: none;
}
.list button {
  display: flex;
  align-items: center;
  gap: var(--s-2);
  width: 100%;
  padding: var(--s-2);
  border: 0;
  border-radius: 10px;
  background: transparent;
  color: var(--ink);
  font: 500 var(--fs-sm) ui-monospace, 'SFMono-Regular', Menlo, monospace;
  text-align: left;
  cursor: pointer;
}
.list button span {
  overflow-wrap: anywhere;
}
.list button:hover {
  background: var(--ground);
}
.list button[aria-current] {
  background: var(--ink);
  color: var(--on-ink);
}
.host {
  min-height: 360px;
  border: 1px solid var(--line);
  border-radius: var(--r-control);
  overflow: hidden;
}
.path {
  font: 700 var(--fs-sm) ui-monospace, 'SFMono-Regular', Menlo, monospace;
  overflow-wrap: anywhere;
}
.hint,
.empty,
.warning {
  color: var(--ink-2);
  font-size: var(--fs-sm);
}
.error {
  color: var(--bad);
  font-weight: 700;
}
.files > :deep(.savebar) {
  grid-column: 1 / -1;
}
@media (max-width: 899px) {
  .files {
    grid-template-columns: 1fr;
  }
}
</style>
