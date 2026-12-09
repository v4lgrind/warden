<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { Pencil, Plus, X } from 'lucide-vue-next'
import { addPattern, browserRegex, listPatterns, removePattern, updatePattern, type LogPattern } from '@/api/patterns'
import { useErrorText } from '@/composables/errors'
import BaseButton from './BaseButton.vue'
import InlineConfirm from './InlineConfirm.vue'

// Alert patterns of a server: a matching log line notifies the destinations
// that ticked "Pattern detected". lines are the log lines on screen, to try a
// pattern before saving it.
const props = defineProps<{ serverId: string; lines: string[] }>()
const errorText = useErrorText()

const patterns = ref<LogPattern[]>([])
const editing = ref<number | 'new' | null>(null)
const removing = ref<number | null>(null)
const name = ref('')
const pattern = ref('')
const busy = ref(false)
const error = ref('')

onMounted(async () => {
  try {
    patterns.value = await listPatterns(props.serverId)
  } catch (e) {
    error.value = errorText(e)
  }
})

function open(p?: LogPattern) {
  editing.value = p ? p.id : 'new'
  name.value = p?.name ?? ''
  pattern.value = p?.pattern ?? ''
  error.value = ''
}

async function save() {
  if (!pattern.value.trim()) return
  busy.value = true
  error.value = ''
  try {
    if (editing.value === 'new') {
      patterns.value.push(await addPattern(props.serverId, name.value.trim(), pattern.value))
    } else if (typeof editing.value === 'number') {
      const id = editing.value
      await updatePattern(props.serverId, id, name.value.trim(), pattern.value)
      patterns.value = patterns.value.map((p) => (p.id === id ? { id, name: name.value.trim(), pattern: pattern.value } : p))
    }
    editing.value = null
  } catch (e) {
    error.value = errorText(e)
  } finally {
    busy.value = false
  }
}

async function remove(id: number) {
  busy.value = true
  try {
    await removePattern(props.serverId, id)
    patterns.value = patterns.value.filter((p) => p.id !== id)
    removing.value = null
  } catch (e) {
    error.value = errorText(e)
  } finally {
    busy.value = false
  }
}

// How many lines on screen the pattern being written matches.
const tried = computed<number | null>(() => {
  if (!pattern.value.trim()) return null
  const re = browserRegex(pattern.value)
  return re ? props.lines.filter((l) => re.test(l)).length : -1
})
</script>

<template>
  <section class="alerts" data-test="log-alerts" aria-labelledby="alerts-title">
    <div class="head">
      <h2 id="alerts-title">{{ $t('logs.alerts.title') }}</h2>
      <BaseButton v-if="editing !== 'new'" data-test="alert-add" @click="open()">
        <Plus :size="18" aria-hidden="true" />
        {{ $t('logs.alerts.add') }}
      </BaseButton>
    </div>
    <p class="lead">
      {{ $t('logs.alerts.lead') }}
      <RouterLink v-if="$router" to="/settings#notifications">{{ $t('logs.alerts.settings') }}</RouterLink>
    </p>

    <ul v-if="patterns.length" class="list">
      <li v-for="p in patterns" :key="p.id" data-test="log-alert">
        <template v-if="removing === p.id">
          <InlineConfirm
            danger
            :busy="busy"
            :question="$t('logs.alerts.remove_question', { name: p.name || p.pattern })"
            :confirm="$t('logs.alerts.remove')"
            @cancel="removing = null"
            @ok="remove(p.id)"
          />
        </template>
        <template v-else>
          <span class="who">
            <strong v-if="p.name">{{ p.name }}</strong>
            <code>{{ p.pattern }}</code>
          </span>
          <span class="buttons">
            <button type="button" class="icon" data-test="alert-edit" :aria-label="$t('logs.alerts.edit')" @click="open(p)">
              <Pencil :size="18" aria-hidden="true" />
            </button>
            <button type="button" class="icon" data-test="alert-remove" :aria-label="$t('logs.alerts.remove')" @click="removing = p.id">
              <X :size="18" aria-hidden="true" />
            </button>
          </span>
        </template>
      </li>
    </ul>

    <form v-if="editing !== null" class="form" data-test="alert-form" @submit.prevent="save">
      <label>
        <span>{{ $t('logs.alerts.name') }}</span>
        <input v-model="name" data-test="alert-name" maxlength="60" autocomplete="off" :placeholder="$t('logs.alerts.name_hint')" />
      </label>
      <label class="grow">
        <span>{{ $t('logs.alerts.pattern') }}</span>
        <input v-model="pattern" data-test="alert-pattern" class="mono" maxlength="200" autocomplete="off" spellcheck="false" placeholder="joined the game" />
      </label>
      <p v-if="tried !== null" class="try" data-test="alert-try" aria-live="polite">
        {{ tried < 0 ? $t('logs.alerts.try_server') : $t('logs.alerts.try', { n: tried }, tried) }}
      </p>
      <div class="actions">
        <BaseButton @click="editing = null">{{ $t('confirm.cancel') }}</BaseButton>
        <BaseButton type="submit" variant="primary" :loading="busy" :disabled="!pattern.trim()">{{ $t('logs.alerts.save') }}</BaseButton>
      </div>
    </form>
    <p v-if="error" class="error" role="alert">{{ error }}</p>
  </section>
</template>

<style scoped>
.alerts {
  display: flex;
  flex-direction: column;
  gap: var(--s-3);
  padding: var(--s-6);
  border-radius: var(--r-card);
  background: var(--surface);
  box-shadow: var(--shadow-card);
}
.head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--s-3);
}
h2 {
  font-size: var(--fs-lg);
  font-weight: 800;
}
.lead {
  color: var(--ink-2);
  font-size: var(--fs-sm);
}
.lead a {
  color: var(--ink);
  font-weight: 700;
}
.list {
  display: flex;
  flex-direction: column;
  margin: 0;
  padding: 0;
  list-style: none;
}
.list li {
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
code,
.mono {
  font-family: ui-monospace, 'SFMono-Regular', Menlo, monospace;
  font-size: var(--fs-sm);
}
.buttons {
  display: flex;
  gap: var(--s-1);
}
.icon {
  display: grid;
  place-items: center;
  width: 36px;
  height: 36px;
  border: 0;
  border-radius: 50%;
  background: transparent;
  color: var(--ink-2);
  cursor: pointer;
}
.icon:hover {
  background: var(--surface-sunk);
  color: var(--ink);
}
.form {
  display: flex;
  flex-wrap: wrap;
  align-items: flex-end;
  gap: var(--s-3);
}
.form label {
  display: flex;
  flex-direction: column;
  gap: var(--s-1);
  font-size: var(--fs-sm);
  font-weight: 700;
}
.form .grow {
  flex: 1;
  min-width: 220px;
}
.form input {
  min-height: 44px;
  padding: 0 var(--s-3);
  border: 1px solid var(--line-strong);
  border-radius: var(--r-control);
  background: var(--surface);
  color: var(--ink);
  font: 500 var(--fs-md) var(--font);
}
.form input.mono {
  font-family: ui-monospace, 'SFMono-Regular', Menlo, monospace;
}
.form input:focus-visible {
  border-color: var(--action);
  outline: 3px solid var(--action-ring);
  outline-offset: 0;
}
.try {
  flex-basis: 100%;
  color: var(--ink-2);
  font-size: var(--fs-sm);
}
.actions {
  display: flex;
  gap: var(--s-2);
  margin-left: auto;
}
.error {
  color: var(--bad);
  font-size: var(--fs-sm);
  font-weight: 700;
}
</style>
