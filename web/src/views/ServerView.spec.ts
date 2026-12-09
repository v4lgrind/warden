import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { createMemoryHistory, createRouter } from 'vue-router'
import { i18n } from '@/i18n'
import { routes } from '@/router'
import { mockApi, type Handler } from '@/test/mockApi'
import { FakeWebSocket } from '@/test/fakeWebSocket'
import { fixtureServers } from '@/test/fixtures/servers'
import App from '@/App.vue'

let mounted: VueWrapper | undefined
let calls: ReturnType<typeof mockApi>['calls']
// The overview also opens the vitals socket: console tests look at the console's own.
const consoleWs = () => FakeWebSocket.instances.filter((ws) => ws.url.endsWith('/console'))

async function mountAt(path: string, extra: Record<string, Handler> = {}) {
  ;({ calls } = mockApi({ 'GET /api/servers': () => [200, fixtureServers], ...extra }))
  FakeWebSocket.instances = []
  vi.stubGlobal('WebSocket', FakeWebSocket)
  const router = createRouter({ history: createMemoryHistory(), routes })
  await router.push(path)
  mounted = mount(App, { global: { plugins: [i18n, router] }, attachTo: document.body })
  await flushPromises()
  return mounted
}

describe('ServerView', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    i18n.global.locale.value = 'fr'
  })
  afterEach(() => {
    mounted?.unmount()
    vi.unstubAllGlobals()
  })

  it('en-tête : nom, état et phrase de santé', async () => {
    const w = await mountAt('/servers/survie')
    const header = w.get('[data-test="server-header"]')
    expect(header.get('h1').text()).toBe('Survie')
    expect(header.text()).toContain('En ligne')
    expect(header.get('[data-test="health"]').text()).toBe('Tout est fluide (19,9 TPS)')
  })

  it.each([
    ['survie', 'Redémarrer', ['Arrêter']],
    ['test-fabric', 'Démarrer', []],
    ['modded-create', 'Redémarrer', ["Voir ce qui s'est passé"]],
    ['skyblock', null, ['Arrêter']],
  ])("actions de %s selon l'état", async (id, primary, secondaries) => {
    const w = await mountAt(`/servers/${id}`)
    const actions = w.get('[data-test="server-actions"]')
    const primaries = actions.findAll('.btn-primary').map((b) => b.text())
    expect(primaries).toEqual(primary ? [primary] : [])
    expect(actions.findAll('.btn-secondary').map((b) => b.text())).toEqual(secondaries)
  })

  it('état vital dans la voix des cartes, sans tuiles KPI', async () => {
    const w = await mountAt('/servers/survie')
    const vitals = w.get('[data-test="vitals"]')
    expect(vitals.get('.big').text()).toBe('6')
    expect(vitals.text()).toContain('joueurs sur 20')
    expect(vitals.get('[data-test="memory"]').text()).toBe('2,6 sur 4 Go')
    FakeWebSocket.instances.find((ws) => ws.url.endsWith('/vitals'))!.receive({
      at: '2026-12-03T14:00:00Z', tickAvgMs: 8, tickP95Ms: 12, tickTargetMs: 50, tps: 20,
      cpuCores: 0.8, onlineCpus: 4, memUsedMb: 2662, memLimitMb: 4096, players: { online: 6, max: 20 },
    })
    await flushPromises()
    expect(vitals.text()).toContain('0,8 cœur sur 4')
    expect(w.findAll('[data-test="stat-value"]')).toHaveLength(0)
  })

  it('serveur en panne : en-tête traité en alerte, avec la cause en mots', async () => {
    const w = await mountAt('/servers/modded-create')
    const header = w.get('[data-test="server-header"]')
    expect(header.classes()).toContain('is-crashed')
    expect(header.get('[data-test="crash-cause"]').text()).toContain('Le mod create-6.0.4.jar a fait planter le serveur.')
    expect(header.find('[data-test="crash-icon"]').exists()).toBe(true)
  })

  it('console : ouvre le WebSocket du serveur et affiche les lignes reçues', async () => {
    const w = await mountAt('/servers/survie')
    const ws = consoleWs().at(-1)!
    expect(ws.url).toMatch(/\/api\/servers\/survie\/console$/)
    ws.receive({ type: 'line', text: '[10:00:00 INFO]: Done (4.8s)!' })
    await flushPromises()
    expect(w.findAll('[data-test="console-line"]').map((l) => l.text())).toContain('[10:00:00 INFO]: Done (4.8s)!')
  })

  it('console : envoie la commande, affiche la réponse, ↑ rappelle la précédente', async () => {
    const w = await mountAt('/servers/survie')
    const ws = consoleWs().at(-1)!
    const input = w.get('[data-test="console-input"]')
    await input.setValue('say salut')
    await w.get('[data-test="console-form"]').trigger('submit')
    expect(JSON.parse(ws.sent.at(-1)!)).toEqual({ type: 'command', text: 'say salut' })
    ws.receive({ type: 'reply', text: 'There are 6 of a max of 20 players online' })
    await flushPromises()
    const lines = w.findAll('[data-test="console-line"]').map((l) => l.text())
    expect(lines).toContain('> say salut')
    expect(lines).toContain('There are 6 of a max of 20 players online')
    expect((input.element as HTMLInputElement).value).toBe('')
    await input.trigger('keydown', { key: 'ArrowUp' })
    expect((input.element as HTMLInputElement).value).toBe('say salut')
  })

  it('console : erreur server_not_running → message traduit', async () => {
    const w = await mountAt('/servers/survie')
    consoleWs().at(-1)!.receive({ type: 'error', code: 'server_not_running' })
    await flushPromises()
    expect(w.get('[data-test="console"]').text()).toContain("Le serveur n'est pas en marche")
  })

  it('console : après une reconnexion, l’historique renvoyé n’est pas dupliqué', async () => {
    vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] })
    try {
      const w = await mountAt('/servers/survie')
      consoleWs().at(-1)!.receive({ type: 'line', text: 'Done (4.8s)!' })
      await flushPromises()
      consoleWs().at(-1)!.close(1006) // proxy timeout, Warden restart…
      await vi.advanceTimersByTimeAsync(1100)
      await flushPromises()
      expect(consoleWs()).toHaveLength(2)
      consoleWs().at(-1)!.receive({ type: 'line', text: 'Done (4.8s)!' }) // backlog sent again
      await flushPromises()
      const done = w.findAll('[data-test="console-line"]').filter((l) => l.text() === 'Done (4.8s)!')
      expect(done).toHaveLength(1)
    } finally {
      vi.useRealTimers()
    }
  })

  it('console : champ bloqué tant que la console n’est pas connectée (rien de perdu)', async () => {
    vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] })
    try {
      const w = await mountAt('/servers/survie')
      const input = w.get('[data-test="console-input"]')
      expect(input.attributes('disabled')).toBeUndefined()
      consoleWs().at(-1)!.close(1006)
      await flushPromises()
      // Between two connections a command would be dropped: the field waits.
      expect(input.attributes('disabled')).toBeDefined()
      await vi.advanceTimersByTimeAsync(1100)
      await flushPromises()
      expect(input.attributes('disabled')).toBeUndefined()
    } finally {
      vi.useRealTimers()
    }
  })

  it('console : session terminée (4401) → retour à la connexion', async () => {
    const { apiEvents } = await import('@/api/client')
    const seen = vi.fn<() => void>()
    apiEvents.addEventListener('unauthenticated', seen)
    await mountAt('/servers/survie')
    consoleWs().at(-1)!.close(4401)
    await flushPromises()
    apiEvents.removeEventListener('unauthenticated', seen)
    expect(seen).toHaveBeenCalledOnce()
    expect(consoleWs()).toHaveLength(1)
  })

  it('une action qui échoue affiche pourquoi', async () => {
    const w = await mountAt('/servers/survie', {
      'POST /api/servers/survie/restart': () => [503, { error: { code: 'docker_unavailable' } }],
    })
    await w.get('[data-test="server-actions"] .btn-primary').trigger('click')
    await flushPromises()
    expect(w.get('[data-test="action-error"]').text()).toContain('Docker')
  })

  it('suppression : confirmation inactive tant que le nom ne correspond pas, puis DELETE et retour', async () => {
    const w = await mountAt('/servers/survie', { 'DELETE /api/servers/survie': () => [204] })
    await w.get('[data-test="danger-open"]').trigger('click')
    const confirm = w.get('[data-test="danger-confirm"]')
    expect(confirm.attributes('disabled')).toBeDefined()
    await w.get('[data-test="danger-name"]').setValue('survie')
    expect(confirm.attributes('disabled')).toBeDefined()
    await w.get('[data-test="danger-name"]').setValue('Survie')
    expect(confirm.attributes('disabled')).toBeUndefined()
    await confirm.trigger('click')
    await flushPromises()
    expect(calls.at(-1)).toMatchObject({ method: 'DELETE', path: '/api/servers/survie', body: { confirm: 'Survie' } })
    expect(w.vm.$router.currentRoute.value.path).toBe('/')
  })

  it("arrêter appelle l'API", async () => {
    const survie = fixtureServers[0]!
    const w = await mountAt('/servers/survie', {
      'POST /api/servers/survie/stop': () => [202, { ...survie, state: 'stopping' }],
    })
    const stop = w.get('[data-test="server-actions"]').findAll('.btn-secondary').find((b) => b.text() === 'Arrêter')!
    await stop.trigger('click')
    await flushPromises()
    expect(calls.some((c) => c.method === 'POST' && c.path === '/api/servers/survie/stop')).toBe(true)
  })

  it('id inconnu → page introuvable avec retour au tableau de bord', async () => {
    const w = await mountAt('/servers/nope')
    const nf = w.get('[data-test="not-found"]')
    expect(nf.get('a').attributes('href')).toBe('/')
  })

  it('section inconnue → page introuvable', async () => {
    const w = await mountAt('/servers/survie/nope')
    expect(w.find('[data-test="not-found"]').exists()).toBe(true)
  })

  it('un échec de l’image remplace l’encart de crash', async () => {
    const servers = fixtureServers.map((sv) =>
      sv.id === 'test-fabric'
        ? { ...sv, state: 'crashed', crash: { reason: 'image:no_compatible_version', attempt: 0, maxAttempts: 3 },
            imageFailure: { code: 'no_compatible_version', subject: 'Sodium' },
            lastCrash: { eventId: 7, at: '2026-12-04T14:00:00Z', cause: 'image:no_compatible_version' } }
        : sv,
    )
    const w = await mountAt('/servers/test-fabric', {
      'GET /api/servers': () => [200, servers],
      'GET /api/servers/test-fabric/mods': () => [200, { entries: [], installed: [], pending: 0, lastStart: null, folder: 'mods' }],
    })
    expect(w.get('[data-test="crash-cause"]').text()).toContain('L’image Docker n’a pas pu préparer les mods.')
    expect(w.get('[data-test="image-failure"]').text()).toContain('Sodium n’existe pas pour 1.21.10.')
    expect(w.find('[data-test="crash-notice"]').exists()).toBe(false)
  })

  it('serveur moddable sans mod : lien « Ajouter des mods » vers l’onglet Mods', async () => {
    const servers = fixtureServers.map((sv) =>
      sv.id === 'test-fabric' ? { ...sv, mods: { loader: 'fabric', count: 0, pack: null } } : sv,
    )
    const w = await mountAt('/servers/test-fabric', { 'GET /api/servers': () => [200, servers] })
    expect(w.get('[data-test="add-mods"]').attributes('href')).toBe('/servers/test-fabric/mods')
    const w2 = await mountAt('/servers/survie')
    expect(w2.find('[data-test="add-mods"]').exists()).toBe(false)
  })

  it('en-tête : résumé des mods', async () => {
    const servers = fixtureServers.map((sv) =>
      sv.id === 'test-fabric' ? { ...sv, mods: { loader: 'fabric', count: 42, pack: null } } : sv,
    )
    const w = await mountAt('/servers/test-fabric', { 'GET /api/servers': () => [200, servers] })
    expect(w.get('[data-test="server-header"] [data-test="server-sub"]').text()).toBe('Fabric 1.21.10 · 42 mods · port 25568')
  })

  it('onglet Mods → la section des mods (plus de « bientôt disponible »)', async () => {
    const w = await mountAt('/servers/survie/mods')
    expect(w.text()).not.toContain('J4')
    expect(w.find('.mods-section').exists()).toBe(true)
    expect(w.get('[aria-current="page"][data-test="section-tab"]').text()).toBe('Mods')
  })

  it('pas d’onglet Tâches : elles vivent dans Configuration › Warden', async () => {
    const w = await mountAt('/servers/survie')
    const tabs = w.findAll('[data-test="section-tab"]').map((t) => t.text())
    expect(tabs).not.toContain('Tâches')
    expect(w.text()).not.toContain('J5')
  })
})

describe('ServerView — serveur hors ligne', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    i18n.global.locale.value = 'fr'
  })
  afterEach(() => {
    mounted?.unmount()
    vi.unstubAllGlobals()
  })

  it('pas de tuiles de mesure vides quand le serveur est en panne ou arrêté', async () => {
    for (const id of ['modded-create', 'test-fabric']) {
      const w = await mountAt(`/servers/${id}`)
      expect(w.find('[data-test="vitals"]').exists()).toBe(false)
    }
  })
})
