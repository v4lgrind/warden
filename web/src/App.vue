<script setup lang="ts">
import { onBeforeUnmount, watch } from 'vue'
import { RouterView, useRoute } from 'vue-router'
import { useServersStore } from '@/stores/servers'
import AppTopBar from '@/components/AppTopBar.vue'
import BottomBar from '@/components/BottomBar.vue'

const store = useServersStore()
const route = useRoute()

// Poll the servers while the signed-in app is on screen.
watch(
  () => !route.meta.bare && route.matched.length > 0,
  (inApp) => (inApp ? store.startPolling() : store.stopPolling()),
  { immediate: true },
)
onBeforeUnmount(() => store.stopPolling())
</script>

<template>
  <RouterView v-if="route.meta.bare" />
  <template v-else>
    <AppTopBar />
    <RouterView />
    <BottomBar />
  </template>
</template>
