<script setup lang="ts">
import { nextTick, onBeforeUnmount, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { SendHorizontal } from 'lucide-vue-next'
import BaseButton from './BaseButton.vue'
import { apiEvents } from '@/api/client'

const props = defineProps<{ serverId: string; online: boolean }>()
const { t, te } = useI18n()

type Kind = 'line' | 'cmd' | 'reply' | 'error' | 'status'
interface Line {
  id: number
  text: string
  kind: Kind
}

const MAX_LINES = 500
const lines = ref<Line[]>([])
const command = ref('')
const log = ref<HTMLElement>()
const history: string[] = []
let historyIndex = -1
let nextId = 0
let ws: WebSocket | null = null
// A command typed while the socket is not open would be lost: the field waits.
const connected = ref(false)
let retryMs = 1000
let retryTimer: ReturnType<typeof setTimeout> | undefined
let closed = false
let reconnecting = false
const CLOSE_UNAUTHENTICATED = 4401

function push(text: string, kind: Kind) {
  const el = log.value
  const atBottom = !el || el.scrollHeight - el.scrollTop - el.clientHeight < 40
  lines.value.push({ id: nextId++, text, kind })
  if (lines.value.length > MAX_LINES) lines.value.splice(0, lines.value.length - MAX_LINES)
  if (atBottom) void nextTick(() => el && (el.scrollTop = el.scrollHeight))
}

function connect() {
  const proto = location.protocol === 'https:' ? 'wss' : 'ws'
  ws = new WebSocket(`${proto}://${location.host}/api/servers/${props.serverId}/console`)
  ws.onopen = () => {
    connected.value = true
    retryMs = 1000
    // The server resends its backlog on every connection: drop the old copy.
    if (reconnecting) lines.value = lines.value.filter((l) => l.kind !== 'line')
    reconnecting = false
  }
  ws.onmessage = (e: MessageEvent) => {
    const m = JSON.parse(String(e.data)) as { type: string; text?: string; code?: string }
    if (m.type === 'line') push(m.text ?? '', 'line')
    else if (m.type === 'reply') push(m.text ?? '', 'reply')
    else if (m.type === 'error') push(te(`errors.${m.code}`) ? t(`errors.${m.code}`) : t('errors.internal'), 'error')
  }
  ws.onclose = (e: CloseEvent) => {
    connected.value = false
    if (closed) return
    if (e.code === CLOSE_UNAUTHENTICATED) {
      closed = true
      apiEvents.dispatchEvent(new Event('unauthenticated'))
      return
    }
    reconnecting = true
    push(t('console.reconnecting'), 'status')
    retryTimer = setTimeout(connect, retryMs)
    retryMs = Math.min(retryMs * 2, 10000)
  }
}

function send() {
  const c = command.value.trim()
  if (!c || !ws || ws.readyState !== 1) return
  ws.send(JSON.stringify({ type: 'command', text: c }))
  push(`> ${c}`, 'cmd')
  if (history.at(-1) !== c) history.push(c)
  historyIndex = -1
  command.value = ''
}

function recall(e: KeyboardEvent) {
  if (!history.length || (e.key !== 'ArrowUp' && e.key !== 'ArrowDown')) return
  e.preventDefault()
  if (e.key === 'ArrowUp') historyIndex = historyIndex === -1 ? history.length - 1 : Math.max(0, historyIndex - 1)
  else historyIndex = historyIndex === -1 ? -1 : historyIndex + 1
  if (historyIndex >= history.length) historyIndex = -1
  command.value = historyIndex === -1 ? '' : (history[historyIndex] ?? '')
}

onMounted(connect)
onBeforeUnmount(() => {
  closed = true
  clearTimeout(retryTimer)
  ws?.close()
})
</script>

<template>
  <section class="console" data-test="console" aria-labelledby="console-title">
    <h2 id="console-title">{{ $t('console.title') }}</h2>
    <ol ref="log" class="log" aria-live="polite">
      <li v-if="!lines.length" class="empty">{{ $t('console.empty') }}</li>
      <li v-for="l in lines" :key="l.id" data-test="console-line" :class="l.kind">{{ l.text }}</li>
    </ol>
    <form class="prompt" data-test="console-form" @submit.prevent="send">
      <label for="console-input" class="visually-hidden">{{ $t('console.input_label') }}</label>
      <input
        id="console-input"
        v-model="command"
        data-test="console-input"
        autocomplete="off"
        spellcheck="false"
        :placeholder="online ? $t('console.placeholder') : $t('console.offline')"
        :disabled="!online || !connected"
        @keydown="recall"
      />
      <BaseButton type="submit" :disabled="!online || !connected || !command.trim()">
        <SendHorizontal :size="18" aria-hidden="true" />
        {{ $t('console.send') }}
      </BaseButton>
    </form>
  </section>
</template>

<style scoped>
.console {
  display: flex;
  flex-direction: column;
  gap: var(--s-4);
  padding: var(--s-6);
  border-radius: var(--r-card);
  background: var(--surface);
  box-shadow: var(--shadow-card);
}
h2 {
  font-size: var(--fs-xl);
  font-weight: 800;
}
.log {
  height: 360px;
  margin: 0;
  padding: var(--s-4) var(--s-5);
  overflow: auto;
  list-style: none;
  border-radius: var(--r-control);
  background: var(--ground);
  font: 500 var(--fs-sm) / 1.7 ui-monospace, 'SFMono-Regular', Menlo, monospace;
}
.log li {
  white-space: pre-wrap;
  overflow-wrap: anywhere;
}
.log .empty,
.log .status {
  color: var(--ink-2);
  font-family: var(--font);
}
.log .cmd {
  font-weight: 700;
}
.log .reply {
  color: var(--ok);
}
.log .error {
  color: var(--bad);
  font-family: var(--font);
  font-weight: 700;
}
.prompt {
  display: flex;
  gap: var(--s-3);
}
.prompt input {
  flex: 1;
  min-width: 0;
  min-height: 44px;
  padding: 0 var(--s-4);
  border: 1px solid var(--line);
  border-radius: var(--r-control);
  background: var(--surface);
  color: var(--ink);
  font: 500 var(--fs-md) ui-monospace, 'SFMono-Regular', Menlo, monospace;
  transition: border-color var(--t-fast) var(--ease-out);
}
.prompt input::placeholder {
  color: var(--placeholder);
}
.prompt input:hover:not(:disabled) {
  border-color: var(--line-strong);
}
.prompt input:focus-visible {
  border-color: var(--action);
  outline: 3px solid var(--action-ring);
  outline-offset: 0;
}
.prompt input:disabled {
  background: var(--ground);
  cursor: not-allowed;
}
@media (max-width: 719px) {
  .log {
    height: 50dvh;
  }
}
</style>
