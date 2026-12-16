import { api } from './client'

/** A Minecraft version (mcVersion) or, for a modpack, a pack version (packVersion). */
export interface VersionTarget {
  mcVersion?: string
  packVersion?: string
}

/**
 * follows: a version exists for the target; none: no version, the mod is disabled;
 * locked: pinned by the admin, stays; unchecked: Warden cannot tell; unreachable: its site did not answer.
 */
export type CompatStatus = 'follows' | 'none' | 'locked' | 'locked_risky' | 'unchecked' | 'unreachable'

export interface ModCompat {
  name: string
  /** A mod of Warden's list… */
  entryId?: number
  /** …or a jar copied by hand. */
  file?: string
  from: string
  to: string
  status: CompatStatus
}

export interface VersionPreview {
  from: string
  to: string
  downgrade: boolean
  /** What happens to each mod. */
  mods: ModCompat[]
  /** Mod sites that did not answer: their mods keep their version. */
  unreachable: string[]
  /** The change goes back to the version before the last change: "Revenir à" restores the world instead. */
  rollbackTo?: string
}

const base = (id: string) => `/api/servers/${id}/version`

export const previewVersion = (id: string, t: VersionTarget) => api<VersionPreview>('POST', `${base(id)}/preview`, t)
export const changeVersion = (id: string, t: VersionTarget) => api<unknown>('POST', base(id), t)
export const rollbackVersion = (id: string) => api<unknown>('POST', `${base(id)}/rollback`)
export const getCompose = (id: string) => api<{ content: string }>('GET', `/api/servers/${id}/compose`)
export const composeDownloadUrl = (id: string) => `/api/servers/${id}/compose?download=1`
