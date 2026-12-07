import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { i18n } from '@/i18n'
import { FakeWebSocket } from '@/test/fakeWebSocket'
import { fixtureServers } from '@/test/fixtures/servers'
import { createMemoryHistory, createRouter } from 'vue-router'
import VitalsCard from './VitalsCard.vue'

const survie = fixtureServers[0]!
const full = {
  at: '2026-12-03T14:00:00Z',
  tickAvgMs: 12.3,
  tickP95Ms: 21.4,
  tickTargetMs: 50,
  tps: 20,
  cpuCores: 1.5,
  onlineCpus: 4,
  memUsedMb: 2662,
  memLimitMb: 4096,
  players: { online: 2, max: 20, names: ['Alex', 'Steve'] },
}

async function mountCard() {
  FakeWebSocket.instances = []
  vi.stubGlobal('WebSocket', FakeWebSocket)
  const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/:p(.*)*', component: { template: '<div />' } }] })
  const w = mount(VitalsCard, { props: { server: survie }, global: { plugins: [i18n, router] } })
  await flushPromises()
  return w
}

describe('VitalsCard', () => {
  beforeEach(() => {
    i18n.global.locale.value = 'fr'
  })
  afterEach(() => vi.unstubAllGlobals())

  it('ouvre le flux du serveur et affiche les mesures', async () => {
    const w = await mountCard()
    expect(FakeWebSocket.last().url).toMatch(/\/api\/servers\/survie\/vitals$/)
    FakeWebSocket.last().receive(full)
    await flushPromises()
    expect(w.get('[data-test="vital-tick"]').text()).toContain('12,3 ms sur 50')
    expect(w.get('[data-test="vital-tick"]').text()).toContain('P95 : 21,4 ms')
    expect(w.get('[data-test="vital-tps"]').text()).toContain('20')
    expect(w.get('[data-test="vital-cpu"]').text()).toContain('1,5 cœur sur 4')
    expect(w.get('[data-test="memory"]').text()).toBe('2,6 sur 4 Go')
    expect(w.get('.big').text()).toBe('2')
    expect(w.get('[data-test="player-names"]').text()).toBe('Alex, Steve')
  })

  it('chaque pseudo mène à sa ligne dans l’onglet Joueurs', async () => {
    const w = await mountCard()
    FakeWebSocket.last().receive(full)
    await flushPromises()
    const links = w.findAll('[data-test="player-link"]')
    expect(links.map((l) => l.attributes('href'))).toEqual(['/servers/survie/players?player=Alex', '/servers/survie/players?player=Steve'])
  })

  it('processeur au repos : « moins de 0,1 cœur », jamais « 0 cœur »', async () => {
    const w = await mountCard()
    FakeWebSocket.last().receive({ ...full, cpuCores: 0.02 })
    await flushPromises()
    expect(w.get('[data-test="vital-cpu"]').text()).toContain('Moins de 0,1 cœur sur 4')
  })

  it('n/d pour les valeurs absentes', async () => {
    const w = await mountCard()
    FakeWebSocket.last().receive({ ...full, tickAvgMs: null, tickP95Ms: null, tickTargetMs: null, tps: null, cpuCores: null })
    await flushPromises()
    expect(w.get('[data-test="vital-tick"]').text()).toContain('n/d')
    expect(w.get('[data-test="vital-tps"]').text()).toContain('n/d')
    expect(w.get('[data-test="vital-cpu"]').text()).toContain('n/d')
  })

  it('avertit au-delà de 40 ms par tick', async () => {
    const w = await mountCard()
    FakeWebSocket.last().receive({ ...full, tickAvgMs: 38 })
    await flushPromises()
    expect(w.get('[data-test="vital-tick"]').classes()).not.toContain('warn')
    FakeWebSocket.last().receive({ ...full, tickAvgMs: 45 })
    await flushPromises()
    expect(w.get('[data-test="vital-tick"]').classes()).toContain('warn')
  })

  it('ferme le flux au démontage', async () => {
    const w = await mountCard()
    const ws = FakeWebSocket.last()
    w.unmount()
    expect(ws.readyState).toBe(3)
    expect(FakeWebSocket.instances).toHaveLength(1)
  })
})
