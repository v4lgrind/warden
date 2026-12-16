import { describe, expect, it } from 'vitest'
import { describeCause, describeCrash, describeHealth, sortForDashboard, summarizeFleet, type ServerSummary } from './server'
import { fixtureServers } from '@/test/fixtures/servers'

function server(over: Partial<ServerSummary> = {}): ServerSummary {
  return {
    id: 's',
    name: 'S',
    type: 'paper',
    mcVersion: '1.21.10',
    port: 25565,
    state: 'online',
    players: { online: 1, max: 20 },
    memoryMb: 2048,
    memory: { usedMb: 1300, limitMb: 2000 },
    cpuPercent: 10,
    tps: 20,
    stateSince: '2026-12-02T09:00:00Z',
    ...over,
  }
}

describe('describeHealth', () => {
  it('crash → tentative / max', () => {
    expect(describeHealth(server({ state: 'crashed', crash: { reason: 'x', attempt: 2, maxAttempts: 3 } }))).toEqual({
      key: 'health.crashed',
      params: { attempt: 2, max: 3 },
    })
  })
  it('démarrage avec estimation → minutes restantes (arrondi au-dessus)', () => {
    expect(describeHealth(server({ state: 'starting', startupProgress: 64, startupEtaSeconds: 50 }))).toEqual({
      key: 'health.starting_eta',
      params: { minutes: 1 },
    })
    expect(describeHealth(server({ state: 'starting', startupEtaSeconds: 130 })).params).toEqual({ minutes: 3 })
  })
  it('démarrage sans estimation', () => {
    expect(describeHealth(server({ state: 'starting' }))).toEqual({ key: 'health.starting', params: {} })
  })
  it('arrêt en cours', () => {
    expect(describeHealth(server({ state: 'stopping' })).key).toBe('health.stopping')
  })
  it('arrêté → depuis quand', () => {
    expect(describeHealth(server({ state: 'stopped' }))).toEqual({
      key: 'health.stopped',
      params: { since: '2026-12-02T09:00:00Z' },
    })
  })
  it('en ligne, TPS 19,9 et mémoire 65 % → fluide', () => {
    expect(describeHealth(server({ tps: 19.9 }))).toEqual({ key: 'health.smooth', params: { tps: 19.9 } })
  })
  it('TPS 18,7 → un peu lent', () => {
    expect(describeHealth(server({ tps: 18.7 })).key).toBe('health.slightly_slow')
  })
  it('TPS 15 → lag', () => {
    expect(describeHealth(server({ tps: 15 })).key).toBe('health.lagging')
  })
  it('mémoire ≥ 90 % prime sur fluide', () => {
    expect(describeHealth(server({ tps: 20, memory: { usedMb: 1800, limitMb: 2000 } }))).toEqual({
      key: 'health.memory_high',
      params: { percent: 90 },
    })
  })
  it('TPS inconnu → prêt, avec le port où se connecter', () => {
    expect(describeHealth(server({ tps: null, port: 25600 }))).toEqual({ key: 'health.ready', params: { port: 25600 } })
  })
})

describe('summarizeFleet', () => {
  it('aucun serveur', () => {
    expect(summarizeFleet([]).key).toBe('fleet.empty')
  })
  it('données de démo : un crash et 9 joueurs', () => {
    expect(summarizeFleet(fixtureServers)).toEqual({ key: 'fleet.needs_you', params: { players: 9, crashed: 1 } })
  })
  it('tout va bien', () => {
    const list = [server({ id: 'a', players: { online: 2, max: 10 } }), server({ id: 'b', players: { online: 3, max: 10 } })]
    expect(summarizeFleet(list)).toEqual({ key: 'fleet.all_good', params: { players: 5, online: 2 } })
  })
})

describe('sortForDashboard', () => {
  it('crash, puis transition, puis en ligne, puis arrêté ; alphabétique à égalité', () => {
    const list = [
      server({ id: 'z', name: 'Zeta', state: 'stopped' }),
      server({ id: 'b', name: 'Bravo', state: 'online' }),
      server({ id: 'a', name: 'Alpha', state: 'online' }),
      server({ id: 's', name: 'Start', state: 'starting' }),
      server({ id: 'c', name: 'Crash', state: 'crashed' }),
    ]
    expect(sortForDashboard(list).map((s) => s.id)).toEqual(['c', 's', 'a', 'b', 'z'])
  })
  it('ne modifie pas la liste reçue', () => {
    const list = [server({ id: 'b', name: 'B' }), server({ id: 'a', name: 'A' })]
    sortForDashboard(list)
    expect(list.map((s) => s.id)).toEqual(['b', 'a'])
  })
})

describe('describeCrash', () => {
  it('cause connue : le mod fautif, en mots', () => {
    const s = server({ state: 'crashed', crash: { reason: 'java.lang.X', mod: 'create-6.0.4.jar', attempt: 1, maxAttempts: 3 } })
    expect(describeCrash(s)).toEqual({ key: 'crash.mod_failed', params: { mod: 'create-6.0.4.jar' } })
  })
  it('échec de l’image : pas de relance, ni de compte de tentatives', () => {
    const s = server({ state: 'crashed', crash: { reason: 'image:no_compatible_version', attempt: 0, maxAttempts: 3 } })
    expect(describeHealth(s)).toEqual({ key: 'health.crashed_image', params: {} })
    expect(describeCrash(s)).toEqual({ key: 'crash.image_failed', params: {} })
  })

  it('cause inconnue : renvoie aux logs', () => {
    const s = server({ state: 'crashed', crash: { reason: 'java.lang.X', attempt: 1, maxAttempts: 3 } })
    expect(describeCrash(s)).toEqual({ key: 'crash.unknown', params: {} })
  })
})

describe('describeCause', () => {
  it('bloqué après un rapport de plantage : dit en peu de mots', () => {
    expect(describeCause('crash_report')).toEqual({ key: 'crash_short.crash_report', params: {} })
  })
})

describe('J1 : données de l\u2019API réelle', () => {
  it('crash sans tentatives de redémarrage → phrase simple', () => {
    expect(describeHealth(server({ state: 'crashed', crash: { reason: 'exited:1', attempt: 0, maxAttempts: 0 } }))).toEqual({
      key: 'health.crashed_plain',
      params: {},
    })
  })
  it.each([
    ['image_pull_failed', { key: 'crash.image_pull_failed', params: {} }],
    ['port_in_use', { key: 'crash.port_in_use', params: {} }],
    ['exited:137', { key: 'crash.exited', params: { code: 137 } }],
    ['oom', { key: 'crash.oom', params: {} }],
    ['unhealthy', { key: 'crash.unhealthy', params: {} }],
    ['start_failed', { key: 'crash.start_failed', params: {} }],
    ['crash_report', { key: 'crash.crash_report', params: {} }],
    ['something_new', { key: 'crash.unknown', params: {} }],
  ])('describeCrash(%s)', (reason, phrase) => {
    expect(describeCrash(server({ state: 'crashed', crash: { reason, attempt: 0, maxAttempts: 0 } }))).toEqual(phrase)
  })
  it('joueurs inconnus (players null) comptent pour zéro', () => {
    const list = [server({ id: 'a', players: null }), server({ id: 'b', players: { online: 3, max: 10 } })]
    expect(summarizeFleet(list)).toEqual({ key: 'fleet.all_good', params: { players: 3, online: 2 } })
  })
})

describe('J3 : ne répond plus et cause courte', () => {
  it('describeHealth unresponsive → minutes depuis le début du silence', () => {
    const s = server({ state: 'unresponsive', stateSince: '2026-12-03T10:00:00Z' })
    expect(describeHealth(s, Date.parse('2026-12-03T10:07:30Z'))).toEqual({ key: 'health.unresponsive', params: { minutes: 7 } })
    expect(describeHealth(s, Date.parse('2026-12-03T10:00:10Z')).params.minutes).toBe(1)
  })
  it('describeCause : cause courte pour l\'encart de crash', () => {
    expect(describeCause('oom')).toEqual({ key: 'crash_short.oom', params: {} })
    expect(describeCause('exited:137')).toEqual({ key: 'crash_short.killed', params: {} })
    expect(describeCause('exited:1')).toEqual({ key: 'crash_short.exited', params: { code: 1 } })
    expect(describeCause('unhealthy')).toEqual({ key: 'crash_short.unhealthy', params: {} })
    expect(describeCause('weird')).toEqual({ key: 'crash_short.unknown', params: {} })
  })
  it('un serveur qui ne répond plus passe avant ceux en ligne', () => {
    const list = [server({ id: 'a', name: 'A' }), server({ id: 'b', name: 'B', state: 'unresponsive' })]
    expect(sortForDashboard(list).map((s) => s.id)).toEqual(['b', 'a'])
  })
})
