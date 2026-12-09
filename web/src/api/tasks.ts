import { api } from './client'

export type TaskAction = 'restart' | 'command'

export interface ScheduledTask {
  id: number
  action: TaskAction
  command: string
  schedule: string
  /** Seconds before the slot, earliest first. */
  warnings: number[]
  warningText: string
  lang: string
  enabled: boolean
  next: string | null
}

export type TaskInput = Omit<ScheduledTask, 'id' | 'next'>

export const listTasks = (id: string) => api<ScheduledTask[]>('GET', `/api/servers/${id}/tasks`)
export const addTask = (id: string, t: TaskInput) => api<ScheduledTask>('POST', `/api/servers/${id}/tasks`, t)
export const updateTask = (id: string, tid: number, t: TaskInput) => api<ScheduledTask>('PUT', `/api/servers/${id}/tasks/${tid}`, t)
export const removeTask = (id: string, tid: number) => api('DELETE', `/api/servers/${id}/tasks/${tid}`)
