import { api } from './client'

export type BackupKind = 'auto' | 'manual' | 'safety' | 'upgrade' | 'deleted'

export interface Backup {
  id: number
  kind: BackupKind
  note: string
  sizeBytes: number
  createdAt: string
}

export interface Disk {
  freeBytes: number
  totalBytes: number
}

export interface Schedule {
  /** Standard 5-field cron; "" when automatic backups are off. */
  spec: string
  keep: number
  nextRuns: string[]
}

export interface ServerBackups {
  items: Backup[]
  schedule: Schedule
  disk: Disk
  /** A backup or restore is under way. */
  running: boolean
}

export interface BackupOverview {
  disk: Disk
  servers: { id: string; name: string; count: number; sizeBytes: number; lastOk: string | null; nextRun: string | null }[]
  deleted: { id: number; serverName: string; sizeBytes: number; createdAt: string }[]
}

const base = (id: string) => `/api/servers/${id}/backups`

export const getBackups = (id: string) => api<ServerBackups>('GET', base(id))
export const startBackup = (id: string, note: string) => api<void>('POST', base(id), { note })
export const putSchedule = (id: string, spec: string, keep: number) => api<void>('PUT', `${base(id)}/schedule`, { spec, keep })
export const deleteBackup = (id: string, backupId: number) => api<void>('DELETE', `${base(id)}/${backupId}`)
export const restoreBackup = (id: string, backupId: number) => api<void>('POST', `${base(id)}/${backupId}/restore`)
export const getOverview = () => api<BackupOverview>('GET', '/api/backups')
export const deleteArchive = (backupId: number) => api<void>('DELETE', `/api/backups/${backupId}`)
export const downloadUrl = (backupId: number) => `/api/backups/${backupId}/download`

/** Below this share of free space the disk is shown as nearly full. */
export const DISK_LOW = 0.1
