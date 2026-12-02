import { defineStore } from 'pinia'
import { ref } from 'vue'
import type { ServerSummary } from '@/domain/server'
import { demoServers } from '@/mocks/servers'

export const useServersStore = defineStore('servers', () => {
  const servers = ref<ServerSummary[]>(structuredClone(demoServers))
  const isDemo = true
  const byId = (id: string) => servers.value.find((s) => s.id === id)
  return { servers, isDemo, byId }
})
