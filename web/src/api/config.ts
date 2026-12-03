import { api } from './client'

export interface ConfigField {
  key: string
  type: 'bool' | 'int' | 'number' | 'string' | 'enum'
  default: string
  category: string
  advanced: boolean
  min?: number
  max?: number
  values?: string[]
  worldgen?: boolean
  managed?: boolean
  secret?: boolean
}

export interface ServerConfig {
  values: Record<string, string>
  fields: ConfigField[]
  unknown: string[]
  missing: boolean
  /** The world named by level-name was generated: its worldgen keys are fixed. */
  worldExists: boolean
}

export interface PaperConfig {
  values: Record<string, string>
  fields: ConfigField[]
}

export const getConfig = (id: string) => api<ServerConfig>('GET', `/api/servers/${id}/config`)
export const patchConfig = (id: string, changes: Record<string, string>) =>
  api<ServerConfig>('PATCH', `/api/servers/${id}/config`, { changes })
export const getPaper = (id: string) => api<PaperConfig>('GET', `/api/servers/${id}/paper`)
export const patchPaper = (id: string, changes: Record<string, string>) =>
  api<PaperConfig>('PATCH', `/api/servers/${id}/paper`, { changes })
