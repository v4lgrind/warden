<script setup lang="ts">
import { RouterView } from 'vue-router'
import { useServersStore } from '@/stores/servers'
import AppTopBar from '@/components/AppTopBar.vue'
import BottomBar from '@/components/BottomBar.vue'
import DemoBanner from '@/components/DemoBanner.vue'

const store = useServersStore()
</script>

<template>
  <DemoBanner v-if="store.isDemo" />
  <AppTopBar />
  <RouterView />
  <BottomBar />
</template>
