import { api, apiUpload } from './client'

export type ModSource = 'modrinth' | 'curseforge'

/** A newer compatible version, found by the last check. */
export interface ModUpdate {
  versionId: string
  label: string
  date: string
}

export interface ModEntry {
  id: number
  source: ModSource
  ref: string
  label: string
  pageUrl: string
  /** Locked by the admin on one version: no update offered, kept on a Minecraft version change. */
  fixed: boolean
  enabled: boolean
  addedAt: string
  /** entry: asked for; dependency: added by Warden for an entry. */
  kind: 'entry' | 'dependency'
  projectId: string
  /** The pinned version ("" = not pinned yet). */
  versionId: string
  versionLabel: string
  versionType: '' | 'release' | 'beta'
  fileName: string
  /** The Minecraft version that disabled it, for lack of a compatible version ("" = none). */
  incompatibleFor: string
  update: ModUpdate | null
  requiredBy: number[] | null
}

/** What a jar copied by hand is: recognised by its fingerprint, or linked by the admin. */
export interface JarProject {
  source: ModSource
  projectId: string
  title: string
  /** "" when linked by hand: the version is unknown. */
  versionLabel: string
  linked: boolean
  update: ModUpdate | null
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
  /** Hand-copied jars Warden knows. */
  project: JarProject | null
  /** An entry's jar: the pinned version, and whether the file on disk differs (changes at the next start). */
  pinned?: string
  pinDiffers: boolean
}

export interface ModsView {
  entries: ModEntry[]
  installed: InstalledMod[]
  /** Requested since the last start: not running yet. */
  pending: number
  lastStart: string | null
  folder: 'mods' | 'plugins'
  /** Last update check (null: never). */
  checkedAt: string | null
  /** A CurseForge key is set in the settings. */
  cfKey: boolean
  /** Modpack servers only. */
  pack: PackView | null
}

/**
 * What became of a pack mod: its jar is on disk (installed), the image could not download it (failed),
 * it is absent after the image failed (missing), it waits in downloads/ for the next start (ready),
 * the server has not started yet (pending), the image left it out (skipped), or it was left out on request (excluded).
 */
export type PackModStatus = 'installed' | 'failed' | 'missing' | 'ready' | 'pending' | 'skipped' | 'excluded'

export interface PackMod {
  /** "" for a jar carried in the pack's zip (bundled). */
  projectId: string
  fileId: string
  fileName: string
  name: string
  pageUrl: string
  /** The image leaves it out on a server (Modrinth). */
  clientOnly: boolean
  /** Carried in the pack's zip: left out by its file name. */
  bundled: boolean
  status: PackModStatus
  /** Its jar on disk. */
  file?: string
}

export interface PackExclusion {
  /** CurseForge id or slug, Modrinth id. */
  projectId: string
  name: string
  /** Its file when excluded (Modrinth excludes by file name). */
  fileName?: string
  /** A jar carried in the pack's zip: projectId is "", fileName names it. */
  bundled?: boolean
}

export interface PackView {
  mods: PackMod[]
  /** Why mods is empty: no CurseForge key, version not known before the first start, or the pack could not be read. */
  unavailable?: 'cf_key' | 'unknown' | 'error'
  excluded: PackExclusion[]
}

export interface ImportedMod {
  file: string
  /** downloads: a pack file the image could not get, taken from there at the next start. */
  folder: 'mods' | 'plugins' | 'downloads'
  packMod?: string
}

export interface SearchHit {
  source: ModSource
  slug: string
  projectId: string
  title: string
  author: string
  description: string
  iconUrl: string
  downloads: number
  serverSide: string
  /** false: the author forbids other tools to download it (CurseForge). */
  distributable: boolean
  added: boolean
}

export interface ModChange {
  name: string
  from: string
  to: string
}

export interface UpdatePlan {
  changes: ModChange[]
  addedDeps: string[]
  removedDeps: string[]
}

const base = (id: string) => `/api/servers/${id}/mods`

export const getMods = (id: string) => api<ModsView>('GET', base(id))
export const searchMods = (id: string, q: string, source: ModSource = 'modrinth') =>
  api<SearchHit[]>('GET', `${base(id)}/search?q=${encodeURIComponent(q)}&source=${source}&limit=12`)
export const addMod = (id: string, input: string, label = '') => api<ModEntry>('POST', base(id), { input, label })
export const setEntryEnabled = (id: string, entryId: number, enabled: boolean) =>
  api<void>('PATCH', `${base(id)}/entries/${entryId}`, { enabled })
export const removeEntry = (id: string, entryId: number) => api<void>('DELETE', `${base(id)}/entries/${entryId}`)
export const setFileEnabled = (id: string, file: string, enabled: boolean) =>
  api<void>('PATCH', `${base(id)}/files/${encodeURIComponent(file)}`, { enabled })
export const deleteFile = (id: string, file: string) => api<void>('DELETE', `${base(id)}/files/${encodeURIComponent(file)}`)
/** enabled false leaves a modpack's mod out from the next start; true puts it back. */
/** key: the mod's project, or the file name of a jar carried in the pack's zip. */
export const setPackModEnabled = (id: string, key: string, enabled: boolean) =>
  api<void>('PATCH', `${base(id)}/pack/${encodeURIComponent(key)}`, { enabled })
/** A .jar, or a .zip of jars. */
export const importMod = (id: string, file: File) => apiUpload<ImportedMod[]>(`${base(id)}/files`, file)
export const iconUrl = (id: string, file: string) => `${base(id)}/files/${encodeURIComponent(file)}/icon`
export const removePreview = (id: string, entryId: number) =>
  api<{ dependencies: string[] }>('GET', `${base(id)}/entries/${entryId}/remove-preview`)
export const checkMods = (id: string) => api<void>('POST', `${base(id)}/check`)
/** entryIds empty: every update (locked mods excepted). */
export const previewUpdates = (id: string, entryIds: number[] = []) => api<UpdatePlan>('POST', `${base(id)}/updates/preview`, { entryIds })
export const updateMods = (id: string, entryIds: number[] = []) =>
  api<{ restartNeeded: boolean }>('POST', `${base(id)}/updates`, { entryIds })
export const linkFile = (id: string, file: string, source: ModSource, projectId: string) =>
  api<void>('PUT', `${base(id)}/files/${encodeURIComponent(file)}/link`, { source, projectId })
export const unlinkFile = (id: string, file: string) => api<void>('DELETE', `${base(id)}/files/${encodeURIComponent(file)}/link`)
export const adoptFile = (id: string, file: string) => api<void>('POST', `${base(id)}/files/${encodeURIComponent(file)}/adopt`)
/** A CurseForge project's page (the search gives no link). */
export const curseForgePage = (slug: string, plugins: boolean) =>
  `https://www.curseforge.com/minecraft/${plugins ? 'bukkit-plugins' : 'mc-mods'}/${slug}`
