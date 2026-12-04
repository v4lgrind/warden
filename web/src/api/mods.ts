import { api } from './client'

export interface ModEntry {
  id: number
  source: 'modrinth' | 'curseforge'
  ref: string
  label: string
  pageUrl: string
  /** A precise version: does not follow Minecraft version changes. */
  fixed: boolean
  enabled: boolean
  addedAt: string
}

export type ModOrigin = 'entry' | 'dependency' | 'pack' | 'manual'

export interface InstalledMod {
  file: string
  enabled: boolean
  origin: ModOrigin
  entryId?: number
  dependencyOf: string[]
  unreadable: boolean
  hasIcon: boolean
  loader: string
  id: string
  name: string
  version: string
  description: string
  authors: string[] | null
  homepage: string
  depends: string[] | null
}

export interface ModsView {
  entries: ModEntry[]
  installed: InstalledMod[]
  /** Requested since the last start: not running yet. */
  pending: number
  lastStart: string | null
  folder: 'mods' | 'plugins'
}

export interface SearchHit {
  slug: string
  projectId: string
  title: string
  author: string
  description: string
  iconUrl: string
  downloads: number
  serverSide: string
  added: boolean
}

const base = (id: string) => `/api/servers/${id}/mods`

export const getMods = (id: string) => api<ModsView>('GET', base(id))
export const searchMods = (id: string, q: string) => api<SearchHit[]>('GET', `${base(id)}/search?q=${encodeURIComponent(q)}&limit=12`)
export const addMod = (id: string, input: string, label = '') => api<ModEntry>('POST', base(id), { input, label })
export const setEntryEnabled = (id: string, entryId: number, enabled: boolean) =>
  api<void>('PATCH', `${base(id)}/entries/${entryId}`, { enabled })
export const removeEntry = (id: string, entryId: number) => api<void>('DELETE', `${base(id)}/entries/${entryId}`)
export const setFileEnabled = (id: string, file: string, enabled: boolean) =>
  api<void>('PATCH', `${base(id)}/files/${encodeURIComponent(file)}`, { enabled })
export const deleteFile = (id: string, file: string) => api<void>('DELETE', `${base(id)}/files/${encodeURIComponent(file)}`)
export const iconUrl = (id: string, file: string) => `${base(id)}/files/${encodeURIComponent(file)}/icon`
