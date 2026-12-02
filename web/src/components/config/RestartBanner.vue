<script setup lang="ts">
import { RotateCw } from 'lucide-vue-next'
import BaseButton from '../BaseButton.vue'

defineProps<{ busy: boolean }>()
defineEmits<{ restart: [] }>()
</script>

<template>
  <div class="banner" role="status" data-test="restart-banner">
    <RotateCw :size="20" aria-hidden="true" />
    <p>{{ $t('config.restart.text') }}</p>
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
p {
  flex: 1;
  min-width: 200px;
  color: var(--ink);
  font-weight: 700;
}
</style>
