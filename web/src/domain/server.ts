export type ServerType = 'vanilla' | 'paper' | 'fabric' | 'neoforge'
export type ServerState = 'online' | 'starting' | 'stopping' | 'stopped' | 'crashed'

export interface ServerSummary {
  id: string
  name: string
  type: ServerType
  mcVersion: string
  port: number
  state: ServerState
  /** Memory allotted to the server, in MB. */
  memoryMb: number
  /** null while unknown (server not online, or the console did not answer). */
  players: { online: number; max: number; names?: string[] } | null
  memory: { usedMb: number; limitMb: number } | null
  cpuPercent: number | null
  tps: number | null
  /** ISO 8601 timestamp of the last state change. */
  stateSince: string
  /**
   * reason: stable code from the API (image_pull_failed, port_in_use, exited:<code>, oom, unhealthy…);
   * mod: the jar identified as the culprit, if any; attempt/maxAttempts: auto-restart progress (J3).
   */
  crash?: { reason: string; mod?: string; attempt: number; maxAttempts: number } | null
  /** 0–100 while starting. */
  startupProgress?: number
  /** Estimated seconds until the server is ready, while starting. */
  startupEtaSeconds?: number
  /** The configuration changed after the running server started. */
  needsRestart?: boolean
  /** What changed since the server started: "props.<key>", "paper.<key>" or "file.<path>". */
  pendingChanges?: string[]
}

/** An i18n key and its parameters: the UI translates, the domain decides. */
export interface Phrase {
  key: string
  params: Record<string, string | number>
}

const TPS_SMOOTH = 19.5
const TPS_SLOW = 18
const MEMORY_HIGH = 0.9

/** The spoken status line: one sentence that says how a server is doing. */
export function describeHealth(s: ServerSummary): Phrase {
  switch (s.state) {
    case 'crashed':
      return s.crash?.maxAttempts
        ? { key: 'health.crashed', params: { attempt: s.crash.attempt, max: s.crash.maxAttempts } }
        : { key: 'health.crashed_plain', params: {} }
    case 'starting':
      return s.startupEtaSeconds === undefined
        ? { key: 'health.starting', params: {} }
        : { key: 'health.starting_eta', params: { minutes: Math.max(1, Math.ceil(s.startupEtaSeconds / 60)) } }
    case 'stopping':
      return { key: 'health.stopping', params: {} }
    case 'stopped':
      return { key: 'health.stopped', params: { since: s.stateSince } }
  }
  if (s.memory && s.memory.usedMb >= MEMORY_HIGH * s.memory.limitMb) {
    return { key: 'health.memory_high', params: { percent: Math.round((100 * s.memory.usedMb) / s.memory.limitMb) } }
  }
  // No TPS yet (metrics arrive in J3): say where players connect.
  if (s.tps === null) return { key: 'health.ready', params: { port: s.port } }
  if (s.tps >= TPS_SMOOTH) return { key: 'health.smooth', params: { tps: s.tps } }
  if (s.tps >= TPS_SLOW) return { key: 'health.slightly_slow', params: { tps: s.tps } }
  return { key: 'health.lagging', params: { tps: s.tps } }
}

const KNOWN_CRASHES = new Set(['image_pull_failed', 'port_in_use', 'oom', 'unhealthy', 'start_failed', 'create_failed', 'docker_error'])

/** The crash cause in plain words; the raw exception stays in the logs. */
export function describeCrash(s: ServerSummary): Phrase {
  if (s.crash?.mod) return { key: 'crash.mod_failed', params: { mod: s.crash.mod } }
  const reason = s.crash?.reason ?? ''
  if (reason.startsWith('exited:')) return { key: 'crash.exited', params: { code: Number(reason.slice(7)) } }
  return KNOWN_CRASHES.has(reason) ? { key: `crash.${reason}`, params: {} } : { key: 'crash.unknown', params: {} }
}

/** The dashboard headline: how many players, and whether anything needs the admin. */
export function summarizeFleet(list: ServerSummary[]): Phrase {
  if (list.length === 0) return { key: 'fleet.empty', params: {} }
  const players = list.reduce((sum, s) => sum + (s.state === 'online' ? (s.players?.online ?? 0) : 0), 0)
  const crashed = list.filter((s) => s.state === 'crashed').length
  if (crashed > 0) return { key: 'fleet.needs_you', params: { players, crashed } }
  const online = list.filter((s) => s.state === 'online').length
  return { key: 'fleet.all_good', params: { players, online } }
}

const ORDER: Record<ServerState, number> = { crashed: 0, starting: 1, stopping: 1, online: 2, stopped: 3 }

/** Crashes first, then transitions, then online, then stopped; by name within a group. */
export function sortForDashboard(list: ServerSummary[]): ServerSummary[] {
  return [...list].sort((a, b) => ORDER[a.state] - ORDER[b.state] || a.name.localeCompare(b.name))
}
