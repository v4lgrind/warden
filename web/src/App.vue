<script setup lang="ts">
import { RouterView, useRoute } from 'vue-router'
import { useServersStore } from '@/stores/servers'
import AppTopBar from '@/components/AppTopBar.vue'
import BottomBar from '@/components/BottomBar.vue'
import DemoBanner from '@/components/DemoBanner.vue'

const store = useServersStore()
const route = useRoute()
</script>

<template>
  <RouterView v-if="route.meta.bare" />
  <template v-else>
    <DemoBanner v-if="store.isDemo" />
    <AppTopBar />
    <RouterView />
    <BottomBar />
  </template>
</template>
