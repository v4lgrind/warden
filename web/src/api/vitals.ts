import { apiEvents } from './client'

/** One measurement from GET /api/servers/{id}/vitals (WebSocket); null: not measured. */
export interface Vitals {
  at: string
  tickAvgMs: number | null
  tickP95Ms: number | null
  tickTargetMs: number | null
  tps: number | null
  cpuCores: number | null
  onlineCpus: number
  memUsedMb: number | null
  memLimitMb: number | null
  players: { online: number; max: number; names?: string[] } | null
}

const CLOSE_UNAUTHENTICATED = 4401

/**
 * Follows a server's vitals until the returned function is called. Lost
 * connections come back like the console's (1 s, doubling to 10 s). Warden
 * measures only while someone listens: closing stops the collection.
 */
export function openVitals(serverId: string, onData: (v: Vitals) => void): () => void {
  let ws: WebSocket | null = null
  let closed = false
  let retryMs = 1000
  let timer: ReturnType<typeof setTimeout> | undefined

  function connect() {
    const proto = location.protocol === 'https:' ? 'wss' : 'ws'
    ws = new WebSocket(`${proto}://${location.host}/api/servers/${serverId}/vitals`)
    ws.onopen = () => (retryMs = 1000)
    ws.onmessage = (e: MessageEvent) => onData(JSON.parse(String(e.data)) as Vitals)
    ws.onclose = (e: CloseEvent) => {
      if (closed) return
      if (e.code === CLOSE_UNAUTHENTICATED) {
        closed = true
        apiEvents.dispatchEvent(new Event('unauthenticated'))
        return
      }
      timer = setTimeout(connect, retryMs)
      retryMs = Math.min(retryMs * 2, 10000)
    }
  }
  connect()
  return () => {
    closed = true
    clearTimeout(timer)
    ws?.close()
  }
}
