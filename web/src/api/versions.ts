import { api } from './client'

/** A Minecraft version (mcVersion) or, for a modpack, a pack version (packVersion). */
export interface VersionTarget {
  mcVersion?: string
  packVersion?: string
}

export interface VersionPreview {
  from: string
  to: string
  downgrade: boolean
  /** Mods pinned to one version: they will not follow. */
  fixedMods: string[]
  /** Jars copied by hand: not checked. */
  manualMods: string[]
  /** The change goes back to the version before the last change: "Revenir à" restores the world instead. */
  rollbackTo?: string
}

const base = (id: string) => `/api/servers/${id}/version`

export const previewVersion = (id: string, t: VersionTarget) => api<VersionPreview>('POST', `${base(id)}/preview`, t)
export const changeVersion = (id: string, t: VersionTarget) => api<unknown>('POST', base(id), t)
export const rollbackVersion = (id: string) => api<unknown>('POST', `${base(id)}/rollback`)
export const getCompose = (id: string) => api<{ content: string }>('GET', `/api/servers/${id}/compose`)
export const composeDownloadUrl = (id: string) => `/api/servers/${id}/compose?download=1`
