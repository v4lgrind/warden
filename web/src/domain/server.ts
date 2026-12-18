export type ServerType = 'vanilla' | 'paper' | 'fabric' | 'neoforge' | 'modpack'
/** unresponsive: was ready, no longer answers its health checks (J3). */
export type ServerState = 'online' | 'starting' | 'stopping' | 'stopped' | 'crashed' | 'unresponsive'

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
  /** Started with Warden (and the machine). */
  autostart?: boolean
  /** Errors were found in the logs since the admin last opened them. */
  logAlert?: boolean
  /** A crash the admin has not marked seen; cause uses the crash reason codes. */
  lastCrash?: { eventId: number; at: string; cause: string } | null
  /** Loader, active jars at the last start (null until counted) and modpack; null for vanilla. */
  mods?: {
    loader: string
    count: number | null
    /** Mods asked for (not locked) with a newer version. */
    updates?: number
    pack: { name: string; version: string; newVersion?: string } | null
  } | null
  /** The image could not get a mod: the server is not relaunched (null: none). */
  imageFailure?: { code: string; subject: string; needs?: string; files?: { mod: string; file: string; url: string }[] } | null
  /** The last version change, while "Revenir à" can undo it. */
  versionChange?: { kind?: 'version' | 'mods'; from: string; to: string; at: string } | null
  /** The modpack of a "modpack" server. */
  pack?: {
    source: string
    ref: string
    name: string
    versionLabel: string
    loader: string
    pageUrl: string
    /** Pack mods left out (see the Mods tab). */
    exclude?: { projectId: string; name: string; fileName?: string; bundled?: boolean }[]
  } | null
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
export function describeHealth(s: ServerSummary, now = Date.now()): Phrase {
  switch (s.state) {
    case 'unresponsive':
      return { key: 'health.unresponsive', params: { minutes: Math.max(1, Math.floor((now - Date.parse(s.stateSince)) / 60_000)) } }
    case 'crashed':
      if (s.crash?.reason.startsWith('image:')) return { key: 'health.crashed_image', params: {} }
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

const KNOWN_CRASHES = new Set(['image_pull_failed', 'port_in_use', 'oom', 'unhealthy', 'crash_report', 'start_failed', 'create_failed', 'docker_error'])

/** The crash cause in plain words; the raw exception stays in the logs. */
export function describeCrash(s: ServerSummary): Phrase {
  if (s.crash?.mod) return { key: 'crash.mod_failed', params: { mod: s.crash.mod } }
  const reason = s.crash?.reason ?? ''
  if (reason.startsWith('image:')) return { key: 'crash.image_failed', params: {} }
  if (reason.startsWith('exited:')) return { key: 'crash.exited', params: { code: Number(reason.slice(7)) } }
  return KNOWN_CRASHES.has(reason) ? { key: `crash.${reason}`, params: {} } : { key: 'crash.unknown', params: {} }
}

const SHORT_CAUSES = new Set(['oom', 'unhealthy', 'crash_report'])

/** The crash cause in a few words, for "crashed at 14:05 (cause)". */
export function describeCause(reason: string): Phrase {
  // 137 = SIGKILL from outside the container (docker kill, host OOM killer); a
  // cgroup OOM is reported separately as "oom".
  if (reason === 'exited:137') return { key: 'crash_short.killed', params: {} }
  if (reason.startsWith('exited:')) return { key: 'crash_short.exited', params: { code: Number(reason.slice(7)) } }
  return SHORT_CAUSES.has(reason) ? { key: `crash_short.${reason}`, params: {} } : { key: 'crash_short.unknown', params: {} }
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

const ORDER: Record<ServerState, number> = { crashed: 0, unresponsive: 1, starting: 1, stopping: 1, online: 2, stopped: 3 }

/** Crashes first, then servers not answering and transitions, then online, then stopped; by name within a group. */
export function sortForDashboard(list: ServerSummary[]): ServerSummary[] {
  return [...list].sort((a, b) => ORDER[a.state] - ORDER[b.state] || a.name.localeCompare(b.name))
}
