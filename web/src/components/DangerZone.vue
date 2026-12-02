<script setup lang="ts">
import { computed, ref } from 'vue'
import { useRouter } from 'vue-router'
import { Trash2 } from 'lucide-vue-next'
import type { ServerSummary } from '@/domain/server'
import { useServersStore } from '@/stores/servers'
import { useErrorText } from '@/composables/errors'
import BaseButton from './BaseButton.vue'

const props = defineProps<{ server: ServerSummary }>()
const store = useServersStore()
const router = useRouter()
const errorText = useErrorText()

const open = ref(false)
const typed = ref('')
const busy = ref(false)
const error = ref('')
const matches = computed(() => typed.value === props.server.name)

async function remove() {
  if (!matches.value) return
  busy.value = true
  error.value = ''
  try {
    await store.remove(props.server.id, typed.value)
    await router.push('/')
  } catch (e) {
    error.value = errorText(e)
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <section class="danger" aria-labelledby="danger-title">
    <h2 id="danger-title">{{ $t('danger.title') }}</h2>
    <p class="lead">{{ $t('danger.lead', { id: server.id }) }}</p>
    <BaseButton v-if="!open" data-test="danger-open" @click="open = true">
      <Trash2 :size="18" aria-hidden="true" />
      {{ $t('danger.open') }}
    </BaseButton>
    <form v-else class="confirm" @submit.prevent="remove">
      <label for="danger-name">{{ $t('danger.confirm_label', { name: server.name }) }}</label>
      <input id="danger-name" v-model="typed" data-test="danger-name" autocomplete="off" spellcheck="false" />
      <p v-if="error" class="error" role="alert">{{ error }}</p>
      <div class="buttons">
        <BaseButton @click="open = false">{{ $t('danger.cancel') }}</BaseButton>
        <BaseButton type="submit" variant="danger" data-test="danger-confirm" :disabled="!matches" :loading="busy">
          {{ $t('danger.confirm') }}
        </BaseButton>
      </div>
    </form>
  </section>
</template>

<style scoped>
.danger {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: var(--s-3);
  padding: var(--s-6);
  border: 1px solid var(--line);
  border-radius: var(--r-card);
}
h2 {
  font-size: var(--fs-lg);
  font-weight: 800;
}
.lead {
  color: var(--ink-2);
}
.confirm {
  display: flex;
  flex-direction: column;
  gap: var(--s-2);
  width: min(480px, 100%);
}
label {
  font-size: var(--fs-sm);
  font-weight: 700;
}
input {
  min-height: 44px;
  padding: 0 var(--s-4);
  border: 1px solid var(--line-strong);
  border-radius: var(--r-control);
  background: var(--surface);
  color: var(--ink);
  font: 500 var(--fs-md) var(--font);
}
input:focus-visible {
  border-color: var(--bad);
  outline: 3px solid var(--action-ring);
  outline-offset: 0;
}
.buttons {
  display: flex;
  gap: var(--s-3);
  margin-top: var(--s-2);
}
.error {
  color: var(--bad);
  font-weight: 700;
}
</style>
