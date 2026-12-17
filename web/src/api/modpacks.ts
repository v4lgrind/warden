import { api } from './client'
import type { ModSource, SearchHit } from './mods'

export interface PackVersion {
  /** Modrinth version id or CurseForge file id. */
  id: string
  label: string
  mcVersion: string
  loader: string
  type: 'release' | 'beta' | 'alpha'
}

/** The modpack part of a server creation. */
export interface PackInput {
  source: ModSource
  ref?: string
  version?: string
  mcVersion?: string
  upload?: string
}

/** q: a name to look for on source, or the link of a modpack (whatever source is). version: the one the link names. */
export const searchPacks = (source: ModSource, q: string) =>
  api<{ hits: SearchHit[]; version: string }>('GET', `/api/modpacks/search?source=${source}&q=${encodeURIComponent(q)}`)

/** Newest first. version: one that must be listed, even when old. */
export const getPackVersions = (source: ModSource, ref: string, version = '') =>
  api<PackVersion[]>(
    'GET',
    `/api/modpacks/versions?source=${source}&ref=${encodeURIComponent(ref)}${version ? `&version=${encodeURIComponent(version)}` : ''}`,
  )

export const latestStable = (list: PackVersion[]) => list.find((v) => v.type === 'release') ?? list[0]
