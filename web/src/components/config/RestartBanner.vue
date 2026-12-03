<script setup lang="ts">
import { RotateCw } from 'lucide-vue-next'
import BaseButton from '../BaseButton.vue'

defineProps<{ busy: boolean; pending?: string }>()
defineEmits<{ restart: [] }>()
</script>

<template>
  <div class="banner" role="status" data-test="restart-banner">
    <RotateCw :size="20" aria-hidden="true" />
    <div class="text">
      <p class="lead">{{ $t('config.restart.text') }}</p>
      <p v-if="pending" class="pending">{{ $t('config.restart.pending', { list: pending }) }}</p>
    </div>
    <BaseButton variant="primary" :loading="busy" @click="$emit('restart')">{{ $t('config.restart.button') }}</BaseButton>
  </div>
</template>

<style scoped>
.banner {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--s-4);
  padding: var(--s-4) var(--s-5);
  border-radius: var(--r-card);
  background: var(--warn-tint);
  color: var(--warn);
}
.text {
  flex: 1;
  min-width: 200px;
}
.lead {
  color: var(--ink);
  font-weight: 700;
}
.pending {
  color: var(--ink-2);
  font-size: var(--fs-sm);
  overflow-wrap: anywhere;
}
</style>
