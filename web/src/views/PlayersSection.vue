<script setup lang="ts">
import { onMounted, reactive } from 'vue'
import { X } from 'lucide-vue-next'
import { addToList, getList, LIST_KINDS, removeFromList, type ListEntry, type ListKind } from '@/api/lists'
import type { ServerSummary } from '@/domain/server'
import { useErrorText } from '@/composables/errors'
import BaseButton from '@/components/BaseButton.vue'
import OnlinePlayers from '@/components/OnlinePlayers.vue'
import { useRoute } from 'vue-router'

const props = defineProps<{ server: ServerSummary }>()
const errorText = useErrorText()
const route = useRoute()
const focus = () => (typeof route.query.player === 'string' ? route.query.player : undefined)

interface ListState {
  entries: ListEntry[]
  name: string
  reason: string
  error: string
  busy: boolean
}
const blank = (): ListState => ({ entries: [], name: '', reason: '', error: '', busy: false })
const lists = reactive<Record<ListKind, ListState>>({ whitelist: blank(), ops: blank(), bans: blank(), ipbans: blank() })

async function load(kind: ListKind) {
  try {
    lists[kind].entries = await getList(props.server.id, kind)
  } catch (e) {
    lists[kind].error = errorText(e)
  }
}
onMounted(() => Promise.all(LIST_KINDS.map(load)))

const target = (kind: ListKind, e: ListEntry) => (kind === 'ipbans' ? e.ip : e.name) ?? ''

async function add(kind: ListKind) {
  const l = lists[kind]
  if (!l.name.trim()) return
  l.busy = true
  l.error = ''
  try {
    await addToList(props.server.id, kind, l.name.trim(), l.reason.trim())
    l.name = ''
    l.reason = ''
    await load(kind)
  } catch (e) {
    l.error = errorText(e)
  } finally {
    l.busy = false
  }
}

async function remove(kind: ListKind, e: ListEntry) {
  const l = lists[kind]
  l.error = ''
  try {
    await removeFromList(props.server.id, kind, target(kind, e))
    await load(kind)
  } catch (err) {
    l.error = errorText(err)
  }
}
</script>

<template>
  <section class="players-section">
    <OnlinePlayers v-if="server.state === 'online'" :server="server" :focus="focus()" />
    <p class="effect" data-test="lists-effect">
      {{ server.state === 'online' ? $t('players.effect_now') : $t('players.effect_later') }}
    </p>
    <div class="grid">
      <section v-for="kind in LIST_KINDS" :key="kind" class="list" :data-list="kind" :aria-labelledby="`list-${kind}`">
        <h2 :id="`list-${kind}`">{{ $t(`players.lists.${kind}.title`) }}</h2>
        <p class="lead">{{ $t(`players.lists.${kind}.lead`) }}</p>
        <ul v-if="lists[kind].entries.length" class="entries">
          <li v-for="e in lists[kind].entries" :key="target(kind, e)">
            <span class="who">
              <strong>{{ target(kind, e) }}</strong>
              <span v-if="e.reason" class="reason">{{ e.reason }}</span>
            </span>
            <button
              type="button"
              class="remove"
              :data-test="`remove-${target(kind, e)}`"
              :aria-label="$t('players.remove', { name: target(kind, e) })"
              @click="remove(kind, e)"
            >
              <X :size="18" aria-hidden="true" />
            </button>
          </li>
        </ul>
        <p v-else class="empty">{{ $t('players.empty') }}</p>
        <form class="add" @submit.prevent="add(kind)">
          <label class="visually-hidden" :for="`add-${kind}`">{{ $t(kind === 'ipbans' ? 'players.ip' : 'players.name') }}</label>
          <input
            :id="`add-${kind}`"
            v-model="lists[kind].name"
            name="name"
            autocomplete="off"
            spellcheck="false"
            :placeholder="$t(kind === 'ipbans' ? 'players.ip' : 'players.name')"
          />
          <input
            v-if="kind === 'bans' || kind === 'ipbans'"
            v-model="lists[kind].reason"
            name="reason"
            autocomplete="off"
            :placeholder="$t('players.reason')"
          />
          <BaseButton type="submit" :loading="lists[kind].busy" :disabled="!lists[kind].name.trim()">{{ $t('players.add') }}</BaseButton>
        </form>
        <p v-if="lists[kind].error" class="error" role="alert">{{ lists[kind].error }}</p>
      </section>
    </div>
  </section>
</template>

<style scoped>
.players-section {
  display: flex;
  flex-direction: column;
  gap: var(--s-4);
}
.effect {
  color: var(--ink-2);
  font-weight: 700;
}
.grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(320px, 1fr));
  gap: var(--s-5);
}
.list {
  display: flex;
  flex-direction: column;
  gap: var(--s-3);
  padding: var(--s-6);
  border-radius: var(--r-card);
  background: var(--surface);
  box-shadow: var(--shadow-card);
}
h2 {
  font-size: var(--fs-lg);
  font-weight: 800;
}
.lead,
.empty {
  color: var(--ink-2);
  font-size: var(--fs-sm);
}
.entries {
  display: flex;
  flex-direction: column;
  margin: 0;
  padding: 0;
  list-style: none;
}
.entries li {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--s-3);
  padding: var(--s-2) 0;
  border-top: 1px solid var(--line);
}
.who {
  display: flex;
  flex-direction: column;
  min-width: 0;
  overflow-wrap: anywhere;
}
.reason {
  color: var(--ink-2);
  font-size: var(--fs-sm);
}
.remove {
  display: grid;
  flex: none;
  place-items: center;
  width: 36px;
  height: 36px;
  border: 0;
  border-radius: 50%;
  background: transparent;
  color: var(--ink-2);
  cursor: pointer;
}
.remove:hover {
  background: var(--surface-sunk);
  color: var(--bad);
}
.add {
  display: flex;
  flex-wrap: wrap;
  gap: var(--s-2);
  margin-top: auto;
}
.add input {
  flex: 1;
  min-width: 140px;
  min-height: 44px;
  padding: 0 var(--s-4);
  border: 1px solid var(--line-strong);
  border-radius: var(--r-control);
  background: var(--surface);
  color: var(--ink);
  font: 500 var(--fs-md) var(--font);
}
.add input:focus-visible {
  border-color: var(--action);
  outline: 3px solid var(--action-ring);
  outline-offset: 0;
}
.error {
  color: var(--bad);
  font-size: var(--fs-sm);
  font-weight: 700;
}
</style>
