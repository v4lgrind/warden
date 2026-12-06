import { defineStore } from 'pinia'
import { ref } from 'vue'
import { api, ApiError } from '@/api/client'
import type { ServerSummary } from '@/domain/server'

export interface CreateServerInput {
  name: string
  type: 'vanilla' | 'paper' | 'fabric' | 'neoforge' | 'modpack'
  version: string
  memoryMb: number
  port: number
  eula: boolean
  /** "" disables automatic backups. */
  backupSchedule?: string
  backupKeep?: number
  /** Options of the generated world (server.properties keys), only those changed. */
  world?: Record<string, string>
  /** The modpack of a "modpack" server (its Minecraft version comes from it). */
  pack?: { source: 'modrinth' | 'curseforge'; ref?: string; version?: string; mcVersion?: string; upload?: string }
}

const POLL_MS = 5000
const POLL_TRANSITION_MS = 2000

export const useServersStore = defineStore('servers', () => {
  const servers = ref<ServerSummary[]>([])
  const loaded = ref(false)
  /** API error code of the last refresh, e.g. "docker_unavailable". */
  const error = ref<string | null>(null)

  const byId = (id: string) => servers.value.find((s) => s.id === id)

  function upsert(v: ServerSummary) {
    const i = servers.value.findIndex((s) => s.id === v.id)
    if (i === -1) servers.value.push(v)
    else servers.value[i] = v
  }

  async function refresh(): Promise<void> {
    try {
      servers.value = await api<ServerSummary[]>('GET', '/api/servers')
      error.value = null
    } catch (e) {
      error.value = e instanceof ApiError ? e.code : 'internal'
    } finally {
      loaded.value = true
    }
  }

  const act = (action: 'start' | 'stop' | 'restart') => async (id: string) => {
    upsert(await api<ServerSummary>('POST', `/api/servers/${id}/${action}`))
    schedule(0)
  }

  async function create(input: CreateServerInput): Promise<ServerSummary> {
    const v = await api<ServerSummary>('POST', '/api/servers', input)
    upsert(v)
    schedule(0)
    return v
  }

  async function remove(id: string, confirm: string): Promise<void> {
    await api('DELETE', `/api/servers/${id}`, { confirm })
    servers.value = servers.value.filter((s) => s.id !== id)
  }

  // Polling: every 5 s, every 2 s while a server is starting or stopping.
  let timer: ReturnType<typeof setTimeout> | undefined
  let polling = false

  function schedule(delay: number) {
    if (!polling) return
    clearTimeout(timer)
    timer = setTimeout(tick, delay)
  }

  async function tick() {
    if (typeof document === 'undefined' || document.visibilityState !== 'hidden') await refresh()
    const busy = servers.value.some((s) => s.state === 'starting' || s.state === 'stopping')
    schedule(busy ? POLL_TRANSITION_MS : POLL_MS)
  }

  function startPolling() {
    if (polling) return
    polling = true
    void tick() // first load right away, then on the timer
  }

  function stopPolling() {
    polling = false
    clearTimeout(timer)
  }

  return {
    servers,
    loaded,
    error,
    byId,
    refresh,
    start: act('start'),
    stop: act('stop'),
    restart: act('restart'),
    create,
    remove,
    startPolling,
    stopPolling,
  }
})
