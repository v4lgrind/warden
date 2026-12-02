import type { ServerSummary } from '@/domain/server'

// Test fixtures shaped like GET /api/servers (plus J3 metrics on some servers).
export const fixtureServers: ServerSummary[] = [
  {
    id: 'survie', memoryMb: 4096, name: 'Survie', type: 'paper', mcVersion: '1.21.10', port: 25565, state: 'online',
    players: { online: 6, max: 20 }, memory: { usedMb: 2662, limitMb: 4096 }, cpuPercent: 38, tps: 19.9,
    stateSince: '2026-11-30T18:02:00Z',
  },
  {
    id: 'creatif', memoryMb: 2048, name: 'Créatif', type: 'vanilla', mcVersion: '1.21.10', port: 25566, state: 'online',
    players: { online: 3, max: 10 }, memory: { usedMb: 1434, limitMb: 2048 }, cpuPercent: 12, tps: 20,
    stateSince: '2026-12-01T08:15:00Z',
  },
  {
    id: 'modded-create', memoryMb: 4096, name: 'Modded — Create', type: 'neoforge', mcVersion: '1.21.1', port: 25567, state: 'crashed',
    players: { online: 0, max: 12 }, memory: null, cpuPercent: null, tps: null,
    stateSince: '2026-12-02T09:58:00Z',
    crash: { reason: 'exited:1', mod: 'create-6.0.4.jar', attempt: 2, maxAttempts: 3 },
  },
  {
    id: 'skyblock', memoryMb: 2048, name: 'Skyblock', type: 'paper', mcVersion: '1.21.4', port: 25569, state: 'starting',
    players: { online: 0, max: 16 }, memory: { usedMb: 1126, limitMb: 2048 }, cpuPercent: 92, tps: null,
    stateSince: '2026-12-02T10:00:00Z', startupProgress: 64, startupEtaSeconds: 50,
  },
  {
    id: 'test-fabric', memoryMb: 3072, name: 'Test Fabric', type: 'fabric', mcVersion: '1.21.10', port: 25568, state: 'stopped',
    players: { online: 0, max: 10 }, memory: null, cpuPercent: null, tps: null,
    stateSince: '2026-12-01T22:14:00Z',
  },
  {
    id: 'dimanche', memoryMb: 2048, name: 'Serveur communautaire du dimanche soir v2', type: 'vanilla', mcVersion: '1.21.10', port: 25570,
    state: 'stopped', players: { online: 0, max: 30 }, memory: null, cpuPercent: null, tps: null,
    stateSince: '2026-11-29T23:40:00Z',
  },
]
