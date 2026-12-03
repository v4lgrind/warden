<script setup lang="ts">
import BaseButton from '../BaseButton.vue'

defineProps<{ count: number; busy: boolean }>()
defineEmits<{ cancel: []; save: [] }>()
</script>

<template>
  <div class="savebar" role="region" :aria-label="$t('config.save.label')" data-test="save-bar">
    <p class="count">{{ $t('config.save.changes', { n: count }, count) }}</p>
    <div class="buttons">
      <BaseButton data-test="save-cancel" :disabled="busy" @click="$emit('cancel')">{{ $t('config.save.cancel') }}</BaseButton>
      <BaseButton variant="primary" data-test="save-submit" :loading="busy" @click="$emit('save')">{{ $t('config.save.submit') }}</BaseButton>
    </div>
  </div>
</template>

<style scoped>
.savebar {
  position: sticky;
  bottom: var(--s-4);
  z-index: 8;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--s-4);
  padding: var(--s-3) var(--s-3) var(--s-3) var(--s-6);
  border: 1px solid var(--line-strong);
  border-radius: var(--r-card);
  background: var(--surface);
}
.count {
  font-weight: 700;
}
.buttons {
  display: flex;
  gap: var(--s-3);
}
@media (max-width: 719px) {
  .savebar {
    position: fixed;
    inset: auto 0 calc(var(--bottom-bar-h) + env(safe-area-inset-bottom));
    border-width: 1px 0 0;
    border-radius: 0;
    padding: var(--s-3) var(--s-5);
  }
  .buttons {
    flex: 1;
    justify-content: flex-end;
  }
}
</style>
