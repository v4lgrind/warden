import { api } from './client'

export interface LogPattern {
  id: number
  name: string
  pattern: string
}

export const listPatterns = (id: string) => api<LogPattern[]>('GET', `/api/servers/${id}/log-patterns`)
export const addPattern = (id: string, name: string, pattern: string) => api<LogPattern>('POST', `/api/servers/${id}/log-patterns`, { name, pattern })
export const updatePattern = (id: string, pid: number, name: string, pattern: string) =>
  api('PUT', `/api/servers/${id}/log-patterns/${pid}`, { name, pattern })
export const removePattern = (id: string, pid: number) => api('DELETE', `/api/servers/${id}/log-patterns/${pid}`)

/**
 * The browser's reading of a Go pattern, to try it on the lines on screen.
 * A leading (?i) becomes the i flag; anything JavaScript reads differently
 * (or cannot read) returns null: the server checks it when saved.
 */
export function browserRegex(pattern: string): RegExp | null {
  let source = pattern
  let flags = ''
  if (source.startsWith('(?i)')) {
    source = source.slice(4)
    flags = 'i'
  }
  if (/\(\?[a-zA-Z]|\\[pPzAQE]|\[\[:/.test(source)) return null
  try {
    return new RegExp(source, flags)
  } catch {
    return null
  }
}
