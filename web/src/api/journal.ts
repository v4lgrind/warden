import { api } from './client'

export type JournalSource = 'actions' | 'events'

export interface ActionItem {
  id: number
  at: string
  action: string
  target: string | null
  actor: string | null
  details: Record<string, unknown> | null
}

export interface EventItem {
  id: number
  at: string
  kind: string
  server: string | null
  details: Record<string, unknown> | null
}

export interface JournalPage<T> {
  items: T[]
  /** Pass as before= for the next page; null at the end. */
  next: number | null
}

export function getJournal<S extends JournalSource>(source: S, server = '', before = 0) {
  const p = new URLSearchParams({ source })
  if (server) p.set('server', server)
  if (before) p.set('before', String(before))
  return api<JournalPage<S extends 'actions' ? ActionItem : EventItem>>('GET', `/api/journal?${p.toString()}`)
}
