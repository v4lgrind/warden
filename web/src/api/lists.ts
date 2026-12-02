import { api } from './client'

export type ListKind = 'whitelist' | 'ops' | 'bans' | 'ipbans'
export const LIST_KINDS: ListKind[] = ['whitelist', 'ops', 'bans', 'ipbans']

export interface ListEntry {
  name?: string
  uuid?: string
  ip?: string
  reason?: string
  created?: string
  level?: number
}

export const getList = (id: string, kind: ListKind) => api<ListEntry[]>('GET', `/api/servers/${id}/lists/${kind}`)
export const addToList = (id: string, kind: ListKind, name: string, reason = '') =>
  api('POST', `/api/servers/${id}/lists/${kind}`, { name, reason })
export const removeFromList = (id: string, kind: ListKind, name: string) =>
  api('DELETE', `/api/servers/${id}/lists/${kind}/${encodeURIComponent(name)}`)
