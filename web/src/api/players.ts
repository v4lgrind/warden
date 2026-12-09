import { api } from './client'

export type GameMode = 'survival' | 'creative' | 'adventure' | 'spectator'
export const GAME_MODES: GameMode[] = ['survival', 'creative', 'adventure', 'spectator']

export interface OnlinePlayer {
  name: string
  gameMode: GameMode | null
  dimension: string | null
  pos: [number, number, number] | null
  health: number | null
  op: boolean
  whitelisted: boolean
}

export type PlayerActionKind = 'message' | 'gamemode' | 'teleport' | 'kick' | 'ban' | 'op' | 'deop' | 'whitelist'

export const getOnlinePlayers = (id: string) => api<OnlinePlayer[]>('GET', `/api/servers/${id}/players/online`)
export const playerAction = (id: string, name: string, action: PlayerActionKind, body: { mode?: string; target?: string; text?: string } = {}) =>
  api('POST', `/api/servers/${id}/players/${encodeURIComponent(name)}/${action}`, body)
