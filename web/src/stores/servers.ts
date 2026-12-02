import { defineStore } from 'pinia'
import { ref } from 'vue'
import type { ServerSummary } from '@/domain/server'
import { demoServers } from '@/mocks/servers'

const STEP_MS = 400
const STEP_PERCENT = 20

// Demo store: actions simulate what the real server will do, so the interface
// can be exercised before J1 wires the API.
export const useServersStore = defineStore('servers', () => {
  const servers = ref<ServerSummary[]>(structuredClone(demoServers))
  const isDemo = true

  const byId = (id: string) => servers.value.find((s) => s.id === id)

  function update(id: string, patch: Partial<ServerSummary>) {
    const s = byId(id)
    if (s) Object.assign(s, patch, { stateSince: new Date().toISOString() })
  }

  function boot(id: string) {
    const s = byId(id)
    if (!s) return
    s.crash = undefined
    update(id, { state: 'starting', startupProgress: 0, startupEtaSeconds: 2, players: { ...s.players, online: 0 } })
    const timer = setInterval(() => {
      const cur = byId(id)
      if (!cur || cur.state !== 'starting') return clearInterval(timer)
      const progress = (cur.startupProgress ?? 0) + STEP_PERCENT
      if (progress < 100) {
        cur.startupProgress = progress
        return
      }
      clearInterval(timer)
      update(id, {
        state: 'online',
        startupProgress: undefined,
        startupEtaSeconds: undefined,
        tps: 20,
        cpuPercent: 9,
        memory: { usedMb: 1024, limitMb: cur.memory?.limitMb ?? 2048 },
      })
    }, STEP_MS)
  }

  function stop(id: string) {
    update(id, { state: 'stopping' })
    setTimeout(() => {
      const s = byId(id)
      if (!s) return
      update(id, { state: 'stopped', memory: null, cpuPercent: null, tps: null, players: { ...s.players, online: 0 } })
    }, 2 * STEP_MS)
  }

  return { servers, isDemo, byId, start: boot, restart: boot, stop }
})
