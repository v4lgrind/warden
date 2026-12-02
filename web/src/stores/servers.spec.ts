import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createPinia, setActivePinia } from 'pinia'
import { useServersStore } from './servers'
import { mockApi } from '@/test/mockApi'
import { fixtureServers } from '@/test/fixtures/servers'
import type { ServerSummary } from '@/domain/server'

const survie = fixtureServers[0]!

describe('servers store', () => {
  beforeEach(() => setActivePinia(createPinia()))
  afterEach(() => {
    vi.unstubAllGlobals()
    vi.useRealTimers()
  })

  it('refresh charge GET /api/servers', async () => {
    mockApi({ 'GET /api/servers': () => [200, fixtureServers] })
    const store = useServersStore()
    expect(store.loaded).toBe(false)
    await store.refresh()
    expect(store.loaded).toBe(true)
    expect(store.byId('survie')?.name).toBe('Survie')
    expect(store.byId('nope')).toBeUndefined()
  })

  it('refresh garde le code d’erreur (ex. docker_unavailable)', async () => {
    mockApi({ 'GET /api/servers': () => [503, { error: { code: 'docker_unavailable' } }] })
    const store = useServersStore()
    await store.refresh()
    expect(store.error).toBe('docker_unavailable')
    expect(store.loaded).toBe(true)
  })

  it('start/stop/restart appellent l’API et remplacent le serveur', async () => {
    const stopped: ServerSummary = { ...survie, state: 'stopping' }
    const { calls } = mockApi({
      'GET /api/servers': () => [200, [survie]],
      'POST /api/servers/survie/stop': () => [202, stopped],
    })
    const store = useServersStore()
    await store.refresh()
    await store.stop('survie')
    expect(calls.at(-1)).toMatchObject({ method: 'POST', path: '/api/servers/survie/stop' })
    expect(store.byId('survie')?.state).toBe('stopping')
  })

  it('create ajoute le serveur et le renvoie ; remove le retire', async () => {
    const created: ServerSummary = { ...survie, id: 'neuf', name: 'Neuf', state: 'starting' }
    const { calls } = mockApi({
      'GET /api/servers': () => [200, []],
      'POST /api/servers': () => [202, created],
      'DELETE /api/servers/neuf': () => [204],
    })
    const store = useServersStore()
    const v = await store.create({ name: 'Neuf', type: 'vanilla', version: '26.3', memoryMb: 2048, port: 25565, eula: true })
    expect(v.id).toBe('neuf')
    expect(store.byId('neuf')).toBeDefined()
    await store.remove('neuf', 'Neuf')
    expect(calls.at(-1)).toMatchObject({ method: 'DELETE', path: '/api/servers/neuf', body: { confirm: 'Neuf' } })
    expect(store.byId('neuf')).toBeUndefined()
  })

  it('le sondage passe à 2 s pendant une transition, 5 s sinon', async () => {
    vi.useFakeTimers()
    let state: ServerSummary['state'] = 'starting'
    const { fetchMock } = mockApi({ 'GET /api/servers': () => [200, [{ ...survie, state }]] })
    const store = useServersStore()
    store.startPolling()
    await vi.advanceTimersByTimeAsync(0)
    expect(fetchMock).toHaveBeenCalledTimes(1)
    await vi.advanceTimersByTimeAsync(2000)
    expect(fetchMock).toHaveBeenCalledTimes(2)
    state = 'online'
    await vi.advanceTimersByTimeAsync(2000)
    expect(fetchMock).toHaveBeenCalledTimes(3)
    await vi.advanceTimersByTimeAsync(2000)
    expect(fetchMock).toHaveBeenCalledTimes(3)
    await vi.advanceTimersByTimeAsync(3000)
    expect(fetchMock).toHaveBeenCalledTimes(4)
    store.stopPolling()
    await vi.advanceTimersByTimeAsync(10000)
    expect(fetchMock).toHaveBeenCalledTimes(4)
  })
})
