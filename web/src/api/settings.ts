import { api } from './client'
import type { ServerSummary } from '@/domain/server'

/** Warden's own settings of a server; only the fields given change. */
export interface SettingsInput {
  name?: string
  memoryMb?: number
  autostart?: boolean
}

export const patchSettings = (id: string, input: SettingsInput) =>
  api<ServerSummary>('PATCH', `/api/servers/${id}/settings`, input)
export const crashSeen = (id: string) => api<void>('POST', `/api/servers/${id}/crash/seen`)
