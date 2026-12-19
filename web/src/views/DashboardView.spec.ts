import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { createMemoryHistory, createRouter } from 'vue-router'
import { i18n } from '@/i18n'
import { routes } from '@/router'
import { mockApi, type Handler } from '@/test/mockApi'
import { fixtureServers } from '@/test/fixtures/servers'
import type { ServerSummary } from '@/domain/server'
import App from '@/App.vue'

let mounted: VueWrapper | undefined
let calls: ReturnType<typeof mockApi>['calls']

async function mountApp(servers: ServerSummary[] = fixtureServers, extra: Record<string, Handler> = {}) {
  ;({ calls } = mockApi({ 'GET /api/servers': () => [200, servers], ...extra }))
  const router = createRouter({ history: createMemoryHistory(), routes })
  await router.push('/')
  mounted = mount(App, { global: { plugins: [i18n, router] }, attachTo: document.body })
  await flushPromises()
  return mounted
}

describe('DashboardView', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    i18n.global.locale.value = 'fr'
  })
  afterEach(() => {
    mounted?.unmount()
    vi.unstubAllGlobals()
  })

  it('affiche la phrase de flotte en titre', async () => {
    const w = await mountApp()
    const summary = w.get('[data-test="fleet-summary"]').text()
    expect(summary).toContain('9 joueurs connectés.')
    expect(summary).toContain('Un serveur a besoin de toi.')
  })

  it('le bouton « Créer » de l’en-tête mène au formulaire de création', async () => {
    const w = await mountApp()
    await w.get('[data-test="hello-create"]').trigger('click')
    await flushPromises()
    expect(w.vm.$router.currentRoute.value.path).toBe('/servers/new')
  })

  it('sur téléphone, la rangée de pilules nomme les quatre sections', async () => {
    const w = await mountApp()
    const links = w.get('nav.phone').findAll('a')
    expect(links.map((a) => a.text())).toEqual(['Serveurs', 'Sauvegardes', 'Journal', 'Réglages'])
    expect(links[0]!.attributes('aria-current')).toBe('page')
  })

  it('pas de bouton « Créer » dans l’en-tête quand la liste est vide (l’état vide a le sien)', async () => {
    const w = await mountApp([])
    expect(w.find('[data-test="hello-create"]').exists()).toBe(false)
    expect(w.find('[data-test="empty-state"]').exists()).toBe(true)
  })

  it('place une AlertCard pour chaque serveur en crash, avant la grille', async () => {
    const w = await mountApp()
    const alerts = w.findAll('[data-test="alert-card"]')
    expect(alerts).toHaveLength(1)
    expect(alerts[0]!.text()).toContain('Modded — Create')
    const html = w.html()
    expect(html.indexOf('data-test="alert-card"')).toBeLessThan(html.indexOf('data-test="server-grid"'))
  })

  it('la grille suit sortForDashboard, sans dupliquer la carte en crash', async () => {
    const w = await mountApp()
    const names = w.findAll('[data-test="server-card"] [data-test="server-name"]').map((n) => n.text())
    expect(names[0]).toBe('Skyblock')
    expect(names).not.toContain('Modded — Create')
    expect(names).toHaveLength(5)
  })

  it('chaque carte affiche sa phrase describeHealth', async () => {
    const w = await mountApp()
    const survie = w.findAll('[data-test="server-card"]').find((c) => c.text().includes('Survie'))!
    expect(survie.get('[data-test="health"]').text()).toBe('Tout est fluide (19,9 TPS)')
  })

  it("l'alerte dit la cause en mots, sans extrait d'exception", async () => {
    const w = await mountApp()
    const alert = w.get('[data-test="alert-card"]')
    expect(alert.text()).toContain('Le mod create-6.0.4.jar a fait planter le serveur.')
    expect(alert.find('code').exists()).toBe(false)
  })

  it('la carte en démarrage montre la progression en grand et le temps restant', async () => {
    const w = await mountApp()
    const card = w.findAll('[data-test="server-card"]').find((c) => c.text().includes('Skyblock'))!
    expect(card.get('.big').text()).toBe('64\u202f%')
    expect(card.get('[data-test="health"]').text()).toBe('Encore environ une minute')
  })

  it('sur une carte en ligne, le libellé mémoire précède sa barre et la phrase de santé', async () => {
    const w = await mountApp()
    const html = w.findAll('[data-test="server-card"]').find((c) => c.text().includes('Survie'))!.html()
    expect(html.indexOf('data-test="memory"')).toBeGreaterThan(-1)
    expect(html.indexOf('data-test="memory"')).toBeLessThan(html.indexOf('role="meter"'))
    expect(html.indexOf('role="meter"')).toBeLessThan(html.indexOf('data-test="health"'))
  })

  it("le seul bouton principal de l'alerte est « Redémarrer »", async () => {
    const w = await mountApp()
    const primaries = w.get('[data-test="alert-card"]').findAll('.btn-primary')
    expect(primaries).toHaveLength(1)
    expect(primaries[0]!.text()).toBe('Redémarrer')
  })

  it('état vide : propose « Créer un serveur » et explique quoi faire', async () => {
    const w = await mountApp([])
    const empty = w.get('[data-test="empty-state"]')
    expect(empty.text()).toContain("Aucun serveur pour l'instant.")
    expect(empty.get('.btn-primary').text()).toBe('Créer un serveur')
  })

  it("plus de bannière de démo : les données viennent de l'API", async () => {
    const w = await mountApp()
    expect(w.find('[data-test="demo-banner"]').exists()).toBe(false)
    expect(calls.some((c) => c.method === 'GET' && c.path === '/api/servers')).toBe(true)
  })

  it('Docker injoignable → message clair à la place de la grille', async () => {
    mockApi({ 'GET /api/servers': () => [503, { error: { code: 'docker_unavailable' } }] })
    const router = createRouter({ history: createMemoryHistory(), routes })
    await router.push('/')
    mounted = mount(App, { global: { plugins: [i18n, router] } })
    await flushPromises()
    expect(mounted.get('[data-test="load-error"]').text()).toContain('Docker')
    expect(mounted.find('[data-test="server-grid"]').exists()).toBe(false)
  })

  it("« Redémarrer » sur l'alerte appelle l'API", async () => {
    const crashed = fixtureServers.find((s) => s.id === 'modded-create')!
    const w = await mountApp(fixtureServers, {
      'POST /api/servers/modded-create/restart': () => [202, { ...crashed, state: 'starting', crash: null }],
    })
    await w.get('[data-test="alert-card"] .btn-primary').trigger('click')
    await flushPromises()
    expect(calls.some((c) => c.method === 'POST' && c.path === '/api/servers/modded-create/restart')).toBe(true)
  })

  it("« Redémarrer » qui échoue sur l'alerte affiche pourquoi", async () => {
    const w = await mountApp(fixtureServers, {
      'POST /api/servers/modded-create/restart': () => [503, { error: { code: 'docker_unavailable' } }],
    })
    await w.get('[data-test="alert-card"] .btn-primary').trigger('click')
    await flushPromises()
    expect(w.get('[data-test="alert-card"] [data-test="action-error"]').text()).toContain('Docker')
  })

  it("carte « démarrage » sans progression connue → pas de grand pourcentage", async () => {
    const starting = { ...fixtureServers[0]!, id: 'x', name: 'X', state: 'starting' as const, players: null, startupProgress: undefined, startupEtaSeconds: undefined }
    const w = await mountApp([starting])
    const card = w.get('[data-test="server-card"]')
    expect(card.find('.big').exists()).toBe(false)
    expect(card.get('[data-test="health"]').text()).toBe('Démarrage en cours…')
  })

  it('changer de langue bascule les textes sans recharger', async () => {
    const w = await mountApp()
    await w.get('[data-test="locale-en"]').trigger('click')
    expect(w.get('[data-test="fleet-summary"]').text()).toContain('9 players online.')
    expect(document.documentElement.lang).toBe('en')
  })
})
