<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { ChevronDown } from 'lucide-vue-next'
import { GAME_MODES, getOnlinePlayers, playerAction, type OnlinePlayer, type PlayerActionKind } from '@/api/players'
import type { ServerSummary } from '@/domain/server'
import { useErrorText } from '@/composables/errors'
import BaseButton from './BaseButton.vue'
import InlineConfirm from './InlineConfirm.vue'
import PlayerInitial from './PlayerInitial.vue'

// Who is connected right now, with one-click actions. Read every 2 s while
// shown and while the browser tab is visible; nothing runs otherwise.
const props = defineProps<{ server: ServerSummary; focus?: string }>()
const { t } = useI18n()
const errorText = useErrorText()

const players = ref<OnlinePlayer[] | null>(null)
const loadError = ref('')

type Open = 'message' | 'teleport' | 'kick' | 'ban' | null
interface RowState {
  open: Open
  text: string
  busy: boolean
  error: string
}
const rows = reactive<Record<string, RowState>>({})
// The player whose « Plus » menu is open: the rarer actions live there.
const menu = ref<string | null>(null)
const row = (name: string): RowState => (rows[name] ??= { open: null, text: '', busy: false, error: '' })

// A reading still running when the next tick comes is not doubled.
let loading = false
async function load() {
  if (loading) return
  loading = true
  try {
    players.value = await getOnlinePlayers(props.server.id)
    loadError.value = ''
  } catch (e) {
    loadError.value = errorText(e)
  } finally {
    loading = false
  }
}

function onDocClick(e: MouseEvent) {
  if (menu.value && !(e.target as Element | null)?.closest?.('[data-menu]')) menu.value = null
}
function onKey(e: KeyboardEvent) {
  if (e.key === 'Escape') menu.value = null
}

let timer: ReturnType<typeof setInterval> | undefined
const tick = () => {
  if (document.visibilityState !== 'hidden') void load()
}
onMounted(async () => {
  await load()
  timer = setInterval(tick, 2000)
  document.addEventListener('click', onDocClick)
  document.addEventListener('keydown', onKey)
  if (props.focus) {
    await nextTick()
    document.querySelector(`[data-player="${CSS.escape(props.focus)}"]`)?.scrollIntoView?.({ block: 'center' })
  }
})
onBeforeUnmount(() => {
  clearInterval(timer)
  document.removeEventListener('click', onDocClick)
  document.removeEventListener('keydown', onKey)
})

async function act(p: OnlinePlayer, action: PlayerActionKind, body: { mode?: string; target?: string; text?: string } = {}) {
  const r = row(p.name)
  r.busy = true
  r.error = ''
  try {
    await playerAction(props.server.id, p.name, action, body)
    r.open = null
    r.text = ''
    await load()
  } catch (e) {
    r.error = errorText(e)
  } finally {
    r.busy = false
  }
}

function toggle(p: OnlinePlayer, open: Open) {
  menu.value = null
  const r = row(p.name)
  r.open = r.open === open ? null : open
  r.text = ''
  r.error = ''
}

function sendMessage(p: OnlinePlayer) {
  const text = row(p.name).text.trim()
  if (!text) return
  void act(p, 'message', { text })
}

const dimension = (d: string) => {
  const known: Record<string, string> = {
    'minecraft:overworld': 'overworld',
    'minecraft:the_nether': 'nether',
    'minecraft:the_end': 'end',
  }
  return known[d] ? t(`players.online.dimension.${known[d]}`) : d.replace(/^minecraft:/, '')
}
// What the server told about the player; parts it did not give are left out.
const facts = (p: OnlinePlayer) => {
  const parts = [
    p.gameMode ? t(`players.online.mode.${p.gameMode}`) : '',
    p.dimension ? dimension(p.dimension) + (p.pos ? ` ${p.pos.join(' ')}` : '') : '',
    p.health === null ? '' : t('players.online.health', { n: Math.round(p.health * 10) / 10 }),
  ].filter(Boolean)
  return parts.length ? parts.join(' · ') : t('players.online.no_facts')
}

const others = (p: OnlinePlayer) => (players.value ?? []).filter((o) => o.name !== p.name)
const count = computed(() => players.value?.length ?? 0)
</script>

<template>
  <section class="online" data-test="online-players" aria-labelledby="online-title">
    <h2 id="online-title" data-test="online-count">{{ $t('players.online.title', { n: count }) }}</h2>
    <p v-if="loadError" class="error" role="alert">{{ loadError }}</p>
    <p v-else-if="players && !players.length" class="empty" data-test="online-empty">{{ $t('players.online.empty') }}</p>
    <ul v-if="players?.length" class="players">
      <li
        v-for="p in players"
        :key="p.name"
        class="player"
        :class="{ focused: focus === p.name }"
        :data-player="p.name"
        data-test="online-player"
      >
        <div class="head">
          <PlayerInitial :name="p.name" />
          <div class="who">
            <strong>{{ p.name }}</strong>
            <span class="facts">{{ facts(p) }}</span>
          </div>
        </div>
        <div class="actions">
          <BaseButton data-test="player-action-message" @click="toggle(p, 'message')">{{ $t('players.online.message') }}</BaseButton>
          <label class="select">
            <span class="visually-hidden">{{ $t('players.online.mode_label') }}</span>
            <select data-test="player-action-gamemode" :value="p.gameMode ?? ''" :disabled="row(p.name).busy" @change="act(p, 'gamemode', { mode: ($event.target as HTMLSelectElement).value })">
              <option value="" disabled>{{ $t('players.online.mode_label') }}</option>
              <option v-for="m in GAME_MODES" :key="m" :value="m">{{ $t(`players.online.mode.${m}`) }}</option>
            </select>
          </label>
          <div class="more" data-menu>
            <BaseButton
              data-test="player-more"
              :aria-expanded="menu === p.name"
              aria-haspopup="menu"
              :loading="row(p.name).busy && menu !== p.name"
              :aria-label="$t('players.online.more_label', { name: p.name })"
              @click="menu = menu === p.name ? null : p.name"
            >
              {{ $t('players.online.more') }}
              <ChevronDown :size="16" aria-hidden="true" />
            </BaseButton>
            <div v-if="menu === p.name" class="pop" role="menu" data-test="player-menu">
              <button v-if="others(p).length" type="button" role="menuitem" data-test="player-menu-teleport" @click="toggle(p, 'teleport')">
                {{ $t('players.online.teleport') }}
              </button>
              <button
                type="button"
                role="menuitem"
                :data-test="`player-action-${p.op ? 'deop' : 'op'}`"
                @click="menu = null; act(p, p.op ? 'deop' : 'op')"
              >
                {{ p.op ? $t('players.online.deop') : $t('players.online.op') }}
              </button>
              <button v-if="!p.whitelisted" type="button" role="menuitem" data-test="player-action-whitelist" @click="menu = null; act(p, 'whitelist')">
                {{ $t('players.online.whitelist') }}
              </button>
              <hr />
              <button type="button" role="menuitem" class="danger" data-test="player-action-kick" @click="toggle(p, 'kick')">{{ $t('players.online.kick_menu') }}</button>
              <button type="button" role="menuitem" class="danger" data-test="player-action-ban" @click="toggle(p, 'ban')">{{ $t('players.online.ban_menu') }}</button>
            </div>
          </div>
        </div>

        <div v-if="row(p.name).open === 'teleport'" class="inline">
          <label class="select">
            <span class="visually-hidden">{{ $t('players.online.teleport_label', { name: p.name }) }}</span>
            <select data-test="player-action-teleport" value="" :disabled="row(p.name).busy" @change="act(p, 'teleport', { target: ($event.target as HTMLSelectElement).value })">
              <option value="" disabled>{{ $t('players.online.teleport_label', { name: p.name }) }}</option>
              <option v-for="o in others(p)" :key="o.name" :value="o.name">{{ o.name }}</option>
            </select>
          </label>
          <BaseButton @click="toggle(p, null)">{{ $t('confirm.cancel') }}</BaseButton>
        </div>

        <form v-if="row(p.name).open === 'message'" class="inline" @submit.prevent="sendMessage(p)">
          <label class="visually-hidden" :for="`msg-${p.name}`">{{ $t('players.online.message_label', { name: p.name }) }}</label>
          <input
            :id="`msg-${p.name}`"
            v-model="row(p.name).text"
            data-test="player-message"
            maxlength="256"
            autocomplete="off"
            :placeholder="$t('players.online.message_label', { name: p.name })"
          />
          <BaseButton type="submit" variant="primary" :loading="row(p.name).busy" :disabled="!row(p.name).text.trim()">
            {{ $t('players.online.send') }}
          </BaseButton>
        </form>

        <div v-if="row(p.name).open === 'kick' || row(p.name).open === 'ban'" class="inline">
          <label class="visually-hidden" :for="`reason-${p.name}`">{{ $t('players.reason') }}</label>
          <input
            :id="`reason-${p.name}`"
            v-model="row(p.name).text"
            data-test="player-reason"
            maxlength="100"
            autocomplete="off"
            :placeholder="$t('players.online.reason_optional')"
          />
          <InlineConfirm
            data-test="player-confirm"
            danger
            :busy="row(p.name).busy"
            :question="$t(`players.online.${row(p.name).open}_question`, { name: p.name })"
            :confirm="$t(`players.online.${row(p.name).open}`)"
            @cancel="toggle(p, null)"
            @ok="act(p, row(p.name).open as 'kick' | 'ban', { text: row(p.name).text.trim() })"
          />
        </div>
        <p v-if="row(p.name).error" class="error" role="alert">{{ row(p.name).error }}</p>
      </li>
    </ul>
  </section>
</template>

<style scoped>
.online {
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
.empty {
  color: var(--ink-2);
}
.players {
  display: flex;
  flex-direction: column;
  margin: 0;
  padding: 0;
  list-style: none;
}
.player {
  display: flex;
  flex-direction: column;
  gap: var(--s-3);
  padding: var(--s-4) 0;
  border-top: 1px solid var(--line);
}
.player.focused {
  margin: 0 calc(-1 * var(--s-3));
  padding: var(--s-4) var(--s-3);
  border-radius: var(--r-control);
  background: var(--surface-sunk);
}
.head {
  display: flex;
  align-items: center;
  gap: var(--s-3);
}
.who {
  display: flex;
  flex-direction: column;
  min-width: 0;
}
.facts {
  color: var(--ink-2);
  font-size: var(--fs-sm);
  font-variant-numeric: tabular-nums;
}
.actions,
.inline {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--s-2);
}
select,
.inline input {
  min-height: 44px;
  padding: 0 var(--s-3);
  border: 1px solid var(--line-strong);
  border-radius: var(--r-control);
  background: var(--surface);
  color: var(--ink);
  font: 600 var(--fs-md) var(--font);
}
.inline input {
  flex: 1;
  min-width: 180px;
}
select:focus-visible,
.inline input:focus-visible {
  border-color: var(--action);
  outline: 3px solid var(--action-ring);
  outline-offset: 0;
}
.more {
  position: relative;
}
.pop {
  position: absolute;
  z-index: 5;
  top: calc(100% + 6px);
  left: 0;
  display: flex;
  flex-direction: column;
  min-width: 220px;
  padding: var(--s-2);
  border-radius: var(--r-control);
  background: var(--surface);
  box-shadow: 0 1px 0 var(--line), 0 0 0 1px var(--line-strong);
}
.pop button {
  min-height: 44px;
  padding: 0 var(--s-3);
  border: 0;
  border-radius: calc(var(--r-control) - 6px);
  background: transparent;
  color: var(--ink);
  font: 600 var(--fs-md) var(--font);
  text-align: left;
  cursor: pointer;
}
.pop button:hover,
.pop button:focus-visible {
  background: var(--surface-sunk);
  outline: none;
}
.pop button.danger {
  color: var(--bad);
}
.pop hr {
  width: 100%;
  margin: var(--s-1) 0;
  border: 0;
  border-top: 1px solid var(--line);
}
.error {
  color: var(--bad);
  font-size: var(--fs-sm);
  font-weight: 700;
}
@media (max-width: 719px) {
  /* Message, mode and « Plus » share one row on a phone. */
  .actions {
    display: grid;
    grid-template-columns: auto minmax(0, 1fr) auto;
  }
  .actions select {
    width: 100%;
  }
  .pop {
    right: 0;
    left: auto;
  }
}
</style>
