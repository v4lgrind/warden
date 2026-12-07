<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { Pencil, Plus, X } from 'lucide-vue-next'
import { addTask, listTasks, removeTask, updateTask, type ScheduledTask, type TaskAction, type TaskInput } from '@/api/tasks'
import { describeSchedule, weekday, type Preset } from '@/domain/schedule'
import { useErrorText } from '@/composables/errors'
import { useFormat } from '@/composables/format'
import { usePhrase } from '@/composables/phrase'
import BaseButton from '../BaseButton.vue'
import InlineConfirm from '../InlineConfirm.vue'
import ScheduleEditor from '../ScheduleEditor.vue'

// Restarts and commands Warden runs on a schedule, warning the players in
// the game before.
const props = defineProps<{ serverId: string }>()
const { t, locale } = useI18n()
const errorText = useErrorText()
const phrase = usePhrase()
const { dateTime } = useFormat()

const TASK_PRESETS: Preset[] = ['every6h', 'nightly', 'weekly', 'advanced']
const DEFAULT_WARNINGS = [300, 60, 10]

const tasks = ref<ScheduledTask[]>([])
const editing = ref<number | 'new' | null>(null)
const removing = ref<number | null>(null)
const busy = ref(false)
const error = ref('')

const action = ref<TaskAction>('restart')
const command = ref('')
const schedule = ref('0 4 * * *')
const warnings = ref<number[]>([])
const offered = ref<number[]>([])
const warningText = ref('')
const enabled = ref(true)
const newDelay = ref('')
const newUnit = ref<'min' | 's'>('min')

onMounted(async () => {
  try {
    tasks.value = await listTasks(props.serverId)
  } catch (e) {
    error.value = errorText(e)
  }
})

const defaultText = () => t('tasks.default_text', { delay: '{delay}' })

function open(task?: ScheduledTask) {
  editing.value = task ? task.id : 'new'
  action.value = task?.action ?? 'restart'
  command.value = task?.command ?? ''
  schedule.value = task?.schedule ?? '0 4 * * *'
  warnings.value = task ? [...task.warnings] : [...DEFAULT_WARNINGS]
  offered.value = [...new Set([...DEFAULT_WARNINGS, ...warnings.value])].sort((a, b) => b - a)
  warningText.value = task ? task.warningText : defaultText()
  enabled.value = task?.enabled ?? true
  newDelay.value = ''
  error.value = ''
}

function setAction(a: TaskAction) {
  if (a === action.value) return
  // The restart text means nothing before a command: leave it to the admin.
  if (a === 'command' && warningText.value === defaultText()) warningText.value = ''
  if (a === 'restart' && warningText.value === '') warningText.value = defaultText()
  action.value = a
}

function toggleWarning(w: number) {
  warnings.value = warnings.value.includes(w) ? warnings.value.filter((x) => x !== w) : [...warnings.value, w].sort((a, b) => b - a)
}

function addDelay() {
  const n = Number(newDelay.value)
  if (!Number.isInteger(n) || n <= 0) return
  const sec = newUnit.value === 'min' ? n * 60 : n
  if (!offered.value.includes(sec)) offered.value = [...offered.value, sec].sort((a, b) => b - a)
  if (!warnings.value.includes(sec)) toggleWarning(sec)
  newDelay.value = ''
}

const delayLabel = (sec: number) =>
  sec % 3600 === 0
    ? t('tasks.delay.h', { n: sec / 3600 })
    : sec % 60 === 0
      ? t('tasks.delay.min', { n: sec / 60 })
      : t('tasks.delay.s', { n: sec })

const input = (): TaskInput => ({
  action: action.value,
  command: action.value === 'command' ? command.value.trim() : '',
  schedule: schedule.value,
  warnings: [...warnings.value],
  warningText: warningText.value.trim(),
  lang: locale.value,
  enabled: enabled.value,
})

async function save() {
  busy.value = true
  error.value = ''
  try {
    if (editing.value === 'new') {
      tasks.value.push(await addTask(props.serverId, input()))
    } else if (typeof editing.value === 'number') {
      const saved = await updateTask(props.serverId, editing.value, input())
      tasks.value = tasks.value.map((x) => (x.id === saved.id ? saved : x))
    }
    editing.value = null
  } catch (e) {
    error.value = errorText(e)
  } finally {
    busy.value = false
  }
}

async function setEnabled(task: ScheduledTask, on: boolean) {
  error.value = ''
  try {
    const { action, command, schedule, warnings, warningText, lang } = task
    const saved = await updateTask(props.serverId, task.id, { action, command, schedule, warnings, warningText, lang, enabled: on })
    tasks.value = tasks.value.map((x) => (x.id === saved.id ? saved : x))
  } catch (e) {
    error.value = errorText(e)
  }
}

async function remove(id: number) {
  busy.value = true
  try {
    await removeTask(props.serverId, id)
    tasks.value = tasks.value.filter((x) => x.id !== id)
    removing.value = null
  } catch (e) {
    error.value = errorText(e)
  } finally {
    busy.value = false
  }
}

const when = (spec: string) => phrase(describeSchedule(spec, (d) => weekday(locale.value, d)))
const title = (task: ScheduledTask) => (task.action === 'restart' ? t('tasks.restart') : t('tasks.command_named', { command: task.command }))
const canSave = computed(() => schedule.value.trim() !== '' && (action.value === 'restart' || command.value.trim() !== ''))
</script>

<template>
  <section class="tasks" data-test="scheduled-tasks" aria-labelledby="tasks-title">
    <div class="head">
      <h2 id="tasks-title">{{ $t('tasks.title') }}</h2>
      <BaseButton v-if="editing !== 'new'" data-test="task-add" @click="open()">
        <Plus :size="18" aria-hidden="true" />
        {{ $t('tasks.add') }}
      </BaseButton>
    </div>
    <p class="lead">{{ $t('tasks.lead') }}</p>

    <ul v-if="tasks.length" class="list">
      <li v-for="task in tasks" :key="task.id" data-test="task" :class="{ off: !task.enabled }">
        <InlineConfirm
          v-if="removing === task.id"
          danger
          :busy="busy"
          :question="$t('tasks.remove_question', { name: title(task) })"
          :confirm="$t('tasks.remove')"
          @cancel="removing = null"
          @ok="remove(task.id)"
        />
        <template v-else>
          <label class="switch">
            <input
              type="checkbox"
              role="switch"
              data-test="task-enabled"
              :checked="task.enabled"
              :aria-label="$t('tasks.enabled', { name: title(task) })"
              @change="setEnabled(task, ($event.target as HTMLInputElement).checked)"
            />
          </label>
          <span class="what">
            <strong>{{ title(task) }}</strong>
            <span class="when">
              {{ when(task.schedule) }}
              <template v-if="task.enabled && task.next"> · {{ $t('tasks.next', { at: dateTime(task.next) }) }}</template>
              <template v-else-if="!task.enabled"> · {{ $t('tasks.paused') }}</template>
            </span>
          </span>
          <span class="buttons">
            <button type="button" class="icon" data-test="task-edit" :aria-label="$t('tasks.edit')" @click="open(task)">
              <Pencil :size="18" aria-hidden="true" />
            </button>
            <button type="button" class="icon" data-test="task-remove" :aria-label="$t('tasks.remove')" @click="removing = task.id">
              <X :size="18" aria-hidden="true" />
            </button>
          </span>
        </template>
      </li>
    </ul>

    <form v-if="editing !== null" class="form" data-test="task-form" @submit.prevent="save">
      <div class="actions-choice" role="radiogroup" :aria-label="$t('tasks.action')">
        <button
          v-for="a in ['restart', 'command'] as const"
          :key="a"
          type="button"
          role="radio"
          :data-test="`task-action-${a}`"
          :aria-checked="action === a"
          @click="setAction(a)"
        >
          {{ $t(`tasks.actions.${a}`) }}
        </button>
      </div>

      <label v-if="action === 'command'" class="field">
        <span>{{ $t('tasks.command') }}</span>
        <input v-model="command" data-test="task-command" class="mono" maxlength="1000" spellcheck="false" autocomplete="off" placeholder="save-all" />
      </label>

      <div class="field">
        <span class="label">{{ $t('tasks.when') }}</span>
        <ScheduleEditor v-model:spec="schedule" :presets="TASK_PRESETS" />
      </div>

      <fieldset class="field">
        <legend class="label">{{ $t('tasks.warnings') }}</legend>
        <div class="chips">
          <button
            v-for="w in offered"
            :key="w"
            type="button"
            class="chip"
            :data-test="`warning-${w}`"
            :aria-pressed="warnings.includes(w)"
            @click="toggleWarning(w)"
          >
            {{ delayLabel(w) }}
          </button>
          <span class="add-delay">
            <input
              v-model="newDelay"
              type="number"
              min="1"
              data-test="warning-new"
              :aria-label="$t('tasks.add_delay')"
              @keydown.enter.prevent="addDelay"
            />
            <select v-model="newUnit" :aria-label="$t('tasks.unit')">
              <option value="min">{{ $t('tasks.units.min') }}</option>
              <option value="s">{{ $t('tasks.units.s') }}</option>
            </select>
            <BaseButton data-test="warning-new-add" @click="addDelay">{{ $t('tasks.add_delay') }}</BaseButton>
          </span>
        </div>
      </fieldset>

      <label v-if="warnings.length" class="field">
        <span>{{ $t('tasks.text') }}</span>
        <input v-model="warningText" data-test="task-text" maxlength="256" autocomplete="off" />
        <span class="hint">{{ $t('tasks.text_hint') }}</span>
      </label>

      <div class="buttons-row">
        <BaseButton @click="editing = null">{{ $t('confirm.cancel') }}</BaseButton>
        <BaseButton type="submit" variant="primary" :loading="busy" :disabled="!canSave">{{ $t('tasks.save') }}</BaseButton>
      </div>
    </form>
    <p v-if="error" class="error" role="alert">{{ error }}</p>
  </section>
</template>

<style scoped>
.tasks {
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
.lead,
.hint {
  color: var(--ink-2);
  font-size: var(--fs-sm);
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
  gap: var(--s-3);
  padding: var(--s-2) 0;
  border-top: 1px solid var(--line);
}
.list li.off .what {
  color: var(--ink-2);
}
.what {
  display: flex;
  flex: 1;
  flex-direction: column;
  min-width: 0;
}
.when {
  color: var(--ink-2);
  font-size: var(--fs-sm);
}
.switch input {
  width: 20px;
  height: 20px;
  accent-color: var(--action);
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
  flex-direction: column;
  gap: var(--s-4);
  padding-top: var(--s-3);
  border-top: 1px solid var(--line);
}
.actions-choice {
  display: flex;
  align-self: flex-start;
  gap: var(--s-1);
  padding: 4px;
  border-radius: var(--r-pill);
  background: var(--surface-sunk);
}
.actions-choice button,
.chip {
  padding: 6px 14px;
  border: 0;
  border-radius: var(--r-pill);
  background: transparent;
  color: var(--ink-2);
  font: inherit;
  font-weight: 700;
  cursor: pointer;
}
.actions-choice button[aria-checked='true'],
.chip[aria-pressed='true'] {
  background: var(--ink);
  color: var(--on-ink);
}
.chip {
  border: 1px solid var(--line-strong);
}
.field {
  display: flex;
  flex-direction: column;
  gap: var(--s-1);
  margin: 0;
  padding: 0;
  border: 0;
}
.field > span:first-child,
.label {
  font-size: var(--fs-sm);
  font-weight: 700;
}
.field input,
.add-delay input,
.add-delay select {
  min-height: 44px;
  padding: 0 var(--s-3);
  border: 1px solid var(--line-strong);
  border-radius: var(--r-control);
  background: var(--surface);
  color: var(--ink);
  font: 500 var(--fs-md) var(--font);
}
.field input.mono {
  font-family: var(--font-mono);
}
.field input:focus-visible,
.add-delay input:focus-visible,
.add-delay select:focus-visible {
  border-color: var(--action);
  outline: 3px solid var(--action-ring);
  outline-offset: 0;
}
.chips {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--s-2);
}
.add-delay {
  display: flex;
  align-items: center;
  gap: var(--s-2);
}
.add-delay input {
  width: 80px;
}
.buttons-row {
  display: flex;
  justify-content: flex-end;
  gap: var(--s-2);
}
.error {
  color: var(--bad);
  font-size: var(--fs-sm);
  font-weight: 700;
}
</style>
