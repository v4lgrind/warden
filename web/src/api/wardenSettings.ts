import { api } from './client'

export type DestinationType = 'discord' | 'ntfy' | 'gotify' | 'webhook'

export interface Destination {
  id: string
  name: string
  type: DestinationType
  /** Secret fields come back ""; `secrets` says which are set. */
  url: string
  topic: string
  token: string
  secret: string
  events: string[]
}

/** A destination as sent: a secret left "" keeps the stored one, null clears it. */
export type DestinationInput = Omit<Destination, 'url' | 'token' | 'secret'> & {
  url: string | null
  token: string | null
  secret: string | null
}

export interface WardenSettings {
  values: Record<string, unknown> & { 'notifications.destinations': Destination[] }
  /** Path → the WARDEN_* variable that forces it. */
  locked: Record<string, string>
  /** Which secrets are set (their values never leave Warden). */
  secrets: Record<string, boolean>
  restartRequired: boolean
  configError: { line: number; code: string; field?: string } | null
  oidc: { redirectUrl: string; linked: { subject: string } | null; subjectFromFile: boolean }
}

export interface TestResult {
  ok: boolean
  reason?: string
  status?: number
}

export const getVersion = () => api<{ version: string }>('GET', '/api/health')
export const getSettings = () => api<WardenSettings>('GET', '/api/settings')
export const patchSettings = (changes: Record<string, unknown>) => api<WardenSettings>('PATCH', '/api/settings', changes)
export const testDestination = (destination: DestinationInput) =>
  api<TestResult>('POST', '/api/settings/notifications/test', { destination })
export type CurseForgeKeyStatus = 'ok' | 'refused' | 'unreachable' | 'missing'
/** Tests the typed key, or the stored one when key is left out. */
export const testCurseForgeKey = (key?: string) =>
  api<{ status: CurseForgeKeyStatus }>('POST', '/api/settings/curseforge/test', key ? { key } : {})
export const linkSso = () => api<{ url: string }>('POST', '/api/auth/oidc/link')
export const unlinkSso = () => api('DELETE', '/api/auth/oidc/link')
export const changePassword = (current: string, password: string) => api('PUT', '/api/auth/password', { current, password })
export const logoutOthers = () => api('POST', '/api/auth/logout-others')
export const authMethods = () => api<{ sso: { enabled: boolean; name: string } }>('GET', '/api/auth/methods')

/** The secret fields of each destination type. */
export const SECRET_FIELDS: Record<DestinationType, ('url' | 'token' | 'secret')[]> = {
  discord: ['url'],
  ntfy: ['token'],
  gotify: ['token'],
  webhook: ['secret'],
}

export const PROBLEM_EVENTS = ['crash', 'gave_up', 'image_failed', 'backup_failed', 'restore_failed', 'version_failed', 'log_pattern', 'lag', 'log_error', 'task_failed']
export const ACTIVITY_EVENTS = ['backup_done', 'started', 'stopped']
export const DEFAULT_EVENTS = ['crash', 'gave_up', 'image_failed', 'backup_failed', 'restore_failed', 'version_failed', 'log_pattern']
