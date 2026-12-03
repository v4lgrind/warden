import { api, apiText } from './client'

export interface FileInfo {
  path: string
  size: number
  modified: string
}

// Each path segment is encoded; slashes stay so the API sees the file's path.
const url = (id: string, path: string) => `/api/servers/${id}/files/${path.split('/').map(encodeURIComponent).join('/')}`

export const listFiles = (id: string) => api<FileInfo[]>('GET', `/api/servers/${id}/files`)
export const readFile = (id: string, path: string) => apiText('GET', url(id, path))
export const writeFile = (id: string, path: string, content: string) => apiText('PUT', url(id, path), content)
