<script setup lang="ts">
import BaseButton from './BaseButton.vue'

// A confirmation inside the row it acts on: no dialog (DESIGN.md).
defineProps<{ question: string; confirm: string; busy?: boolean; danger?: boolean }>()
defineEmits<{ ok: []; cancel: [] }>()
</script>

<template>
  <div class="confirm" role="group" :aria-label="question">
    <p>{{ question }}</p>
    <div class="buttons">
      <BaseButton data-test="confirm-cancel" :disabled="busy" @click="$emit('cancel')">{{ $t('confirm.cancel') }}</BaseButton>
      <BaseButton :variant="danger ? 'danger' : 'primary'" data-test="confirm-ok" :loading="busy" @click="$emit('ok')">
        {{ confirm }}
      </BaseButton>
    </div>
  </div>
</template>

<style scoped>
.confirm {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: flex-end;
  gap: var(--s-3);
}
p {
  font-weight: 700;
}
.buttons {
  display: flex;
  gap: var(--s-2);
}
</style>
