import { api } from './client'

export interface LogFile {
  name: string
  size: number
  modified: string
}

export interface LogEntry {
  /** Line number of the entry's first line in the file. */
  n: number
  time: string
  thread: string
  level: string
  text: string
}

export interface LogPage {
  /** Oldest first. */
  entries: LogEntry[]
  /** More matching entries before this window. */
  hasMore: boolean
  /** Line numbers of every error entry in the file, whatever the filters. */
  errorLines: number[]
}

export type LevelClass = 'info' | 'warn' | 'error'

export interface LogQuery {
  levels?: LevelClass[]
  q?: string
  /** Entries before this line number. */
  before?: number
  limit?: number
}

const base = (id: string) => `/api/servers/${id}/logs`

export const listLogs = (id: string) => api<LogFile[]>('GET', base(id))

export function readLog(id: string, name: string, query: LogQuery = {}) {
  const p = new URLSearchParams()
  if (query.levels && query.levels.length < 3) p.set('level', query.levels.join(','))
  if (query.q) p.set('q', query.q)
  if (query.before) p.set('before', String(query.before))
  if (query.limit) p.set('limit', String(query.limit))
  const qs = p.toString()
  return api<LogPage>('GET', `${base(id)}/${encodeURIComponent(name)}${qs ? `?${qs}` : ''}`)
}

export const logsSeen = (id: string) => api<void>('POST', `${base(id)}/seen`)

/** The level family of an entry, as the API filters it. */
export function levelClass(level: string): LevelClass {
  if (level === 'ERROR' || level === 'FATAL') return 'error'
  if (level === 'WARN' || level === 'WARNING') return 'warn'
  return 'info'
}
