import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createPinia, setActivePinia } from 'pinia'
import { useServersStore } from './servers'

describe('servers store (démo)', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    vi.useFakeTimers()
  })
  afterEach(() => vi.useRealTimers())

  it('byId retrouve un serveur', () => {
    expect(useServersStore().byId('survie')?.name).toBe('Survie')
    expect(useServersStore().byId('nope')).toBeUndefined()
  })

  it('restart simule un démarrage puis repasse en ligne', () => {
    const store = useServersStore()
    store.restart('modded-create')
    const s = store.byId('modded-create')!
    expect(s.state).toBe('starting')
    expect(s.crash).toBeUndefined()
    expect(s.startupProgress).toBe(0)
    vi.advanceTimersByTime(400)
    expect(store.byId('modded-create')!.startupProgress).toBe(20)
    vi.advanceTimersByTime(2000)
    const after = store.byId('modded-create')!
    expect(after.state).toBe('online')
    expect(after.tps).toBe(20)
    expect(after.memory).not.toBeNull()
  })

  it('start fait de même pour un serveur arrêté', () => {
    const store = useServersStore()
    store.start('test-fabric')
    expect(store.byId('test-fabric')!.state).toBe('starting')
  })

  it('stop arrête un serveur en ligne', () => {
    const store = useServersStore()
    store.stop('survie')
    vi.advanceTimersByTime(1000)
    const s = store.byId('survie')!
    expect(s.state).toBe('stopped')
    expect(s.players.online).toBe(0)
    expect(s.memory).toBeNull()
  })
})
