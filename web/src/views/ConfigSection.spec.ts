import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { createMemoryHistory, createRouter } from 'vue-router'
import { i18n } from '@/i18n'
import { routes } from '@/router'
import { mockApi, type Handler } from '@/test/mockApi'
import { FakeWebSocket } from '@/test/fakeWebSocket'
import { fixtureServers } from '@/test/fixtures/servers'
import { configFixture, paperFixture } from '@/test/fixtures/config'
import App from '@/App.vue'

let mounted: VueWrapper | undefined
let calls: ReturnType<typeof mockApi>['calls']

async function mountConfig(extra: Record<string, Handler> = {}, servers = fixtureServers, path = '/servers/survie/config') {
  ;({ calls } = mockApi({
    'GET /api/servers': () => [200, servers],
    'GET /api/servers/survie/config': () => [200, structuredClone(configFixture)],
    'GET /api/servers/survie/paper': () => [200, structuredClone(paperFixture)],
    ...extra,
  }))
  vi.stubGlobal('WebSocket', FakeWebSocket)
  const router = createRouter({ history: createMemoryHistory(), routes })
  await router.push(path)
  mounted = mount(App, { global: { plugins: [i18n, router] }, attachTo: document.body })
  await flushPromises()
  return mounted
}

const field = (w: VueWrapper, key: string) => w.find(`[data-field="${key}"]`)

describe('ConfigSection', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    i18n.global.locale.value = 'fr'
  })
  afterEach(() => {
    mounted?.unmount()
    vi.unstubAllGlobals()
  })

  it('génère un champ adapté à chaque type, avec libellés traduits', async () => {
    const w = await mountConfig()
    expect(field(w, 'difficulty').text()).toContain('Difficulté')
    expect(field(w, 'difficulty').findAll('option').map((o) => o.text())).toEqual(['Paisible', 'Facile', 'Normal', 'Difficile'])
    expect(field(w, 'max-players').get('input').attributes('type')).toBe('number')
    expect(field(w, 'online-mode').get('[role="switch"]').attributes('aria-checked')).toBe('true')
    expect((field(w, 'motd').get('input').element as HTMLInputElement).value).toBe('§aBienvenue')
    expect(field(w, 'level-seed').text()).toContain('nouveaux mondes')
  })

  it('monde déjà généré : ses réglages de génération sont figés, avec la raison', async () => {
    const w = await mountConfig({ 'GET /api/servers/survie/config': () => [200, { ...structuredClone(configFixture), worldExists: true }] })
    const seed = field(w, 'level-seed')
    expect(seed.get('input').attributes('disabled')).toBeDefined()
    expect(seed.text()).toContain('Fixé à la création du monde : pour le changer, il faut un nouveau monde.')
    expect(seed.text()).not.toContain('nouveaux mondes')
    expect(field(w, 'difficulty').get('select').attributes('disabled')).toBeUndefined()
  })

  it('les réglages avancés sont repliés, puis révélés', async () => {
    const w = await mountConfig()
    expect(field(w, 'entity-broadcast-range-percentage').exists()).toBe(false)
    await w.get('[data-test="show-advanced"]').setValue(true)
    expect(field(w, 'entity-broadcast-range-percentage').exists()).toBe(true)
  })

  it('la recherche filtre par libellé et par clé', async () => {
    const w = await mountConfig()
    await w.get('[data-test="config-search"]').setValue('joueurs')
    expect(field(w, 'max-players').exists()).toBe(true)
    expect(field(w, 'difficulty').exists()).toBe(false)
    await w.get('[data-test="config-search"]').setValue('entity-broadcast')
    expect(field(w, 'entity-broadcast-range-percentage').exists()).toBe(true)
  })

  it('clé gérée par Warden : lecture seule ; clé inconnue : champ texte', async () => {
    const w = await mountConfig()
    await w.get('[data-test="show-advanced"]').setValue(true)
    expect(field(w, 'server-port').get('input').attributes('disabled')).toBeDefined()
    expect(field(w, 'server-port').text()).toContain('Géré par Warden')
    expect((field(w, 'my-plugin-flag').get('input').element as HTMLInputElement).value).toBe('on')
  })

  it("la barre compte les changements, « Annuler » restaure, « Enregistrer » n'envoie que le diff", async () => {
    let saved: unknown
    const w = await mountConfig({
      'PATCH /api/servers/survie/config': (body) => {
        saved = body
        const next = structuredClone(configFixture)
        next.values.difficulty = 'hard'
        next.values['max-players'] = '7'
        return [200, next]
      },
    })
    expect(w.find('[data-test="save-bar"]').exists()).toBe(false)
    await field(w, 'difficulty').get('select').setValue('hard')
    await field(w, 'max-players').get('input').setValue('7')
    expect(w.get('[data-test="save-bar"]').text()).toContain('2 changements')
    await w.get('[data-test="save-cancel"]').trigger('click')
    expect((field(w, 'difficulty').get('select').element as HTMLSelectElement).value).toBe('easy')
    expect(w.find('[data-test="save-bar"]').exists()).toBe(false)
    await field(w, 'difficulty').get('select').setValue('hard')
    await field(w, 'max-players').get('input').setValue('7')
    await w.get('[data-test="save-submit"]').trigger('click')
    await flushPromises()
    expect(saved).toEqual({ changes: { difficulty: 'hard', 'max-players': '7' } })
    expect(w.find('[data-test="save-bar"]').exists()).toBe(false)
    expect(w.text()).toContain('Enregistré.')
    // The confirmation belongs to the tab that was saved.
    await w.get('[data-test="config-tab-paper"]').trigger('click')
    await flushPromises()
    expect(w.text()).not.toContain('Enregistré.')
  })

  it('une erreur 422 s’affiche sous le champ concerné', async () => {
    const w = await mountConfig({
      'PATCH /api/servers/survie/config': () => [422, { error: { code: 'config.out_of_range', field: 'props.max-players' } }],
    })
    await field(w, 'max-players').get('input').setValue('-3')
    await w.get('[data-test="save-submit"]').trigger('click')
    await flushPromises()
    expect(field(w, 'max-players').text()).toContain('hors des limites')
  })

  it('bandeau « Redémarrer maintenant » quand le serveur doit redémarrer', async () => {
    const pendingChanges = ['props.difficulty', 'paper.bukkit.yml:spawn-limits.monsters', 'file.config/sodium.json', 'props.max-players', 'props.motd']
    const servers = fixtureServers.map((s) => (s.id === 'survie' ? { ...s, needsRestart: true, pendingChanges } : s))
    const w = await mountConfig({ 'POST /api/servers/survie/restart': () => [202, { ...servers[0], state: 'stopping', needsRestart: false }] }, servers)
    const banner = w.get('[data-test="restart-banner"]')
    expect(banner.text()).toContain('prochain démarrage')
    expect(banner.text()).toContain('En attente : Difficulté, Limite de monstres, config/sodium.json, Joueurs max et 1 autre')
    await banner.get('.btn-primary').trigger('click')
    await flushPromises()
    expect(calls.some((c) => c.method === 'POST' && c.path === '/api/servers/survie/restart')).toBe(true)
  })

  it('le sous-onglet Paper n’existe que pour un serveur Paper', async () => {
    const w = await mountConfig() // fixture survie is type paper
    await w.get('[data-test="config-tab-paper"]').trigger('click')
    await flushPromises()
    expect(field(w, 'bukkit.yml:spawn-limits.monsters').text()).toContain('Limite de monstres')
    mounted?.unmount()
    const vanilla = fixtureServers.map((s) => (s.id === 'survie' ? { ...s, type: 'vanilla' as const } : s))
    const w2 = await mountConfig({}, vanilla)
    expect(w2.find('[data-test="config-tab-paper"]').exists()).toBe(false)
  })

  it('le rail d’actions revient quand on quitte la configuration sans enregistrer', async () => {
    const w = await mountConfig()
    const rail = () => w.get('[data-test="server-actions"]').classes()
    await field(w, 'difficulty').get('select').setValue('hard')
    expect(rail()).toContain('rail-hidden')
    // Unsaved Server edits still count while another sub-tab is open.
    await w.get('[data-test="config-tab-paper"]').trigger('click')
    await flushPromises()
    expect(rail()).toContain('rail-hidden')
    await w.findAll('[data-test="section-tab"]')[0]!.trigger('click')
    await flushPromises()
    expect(w.find('[data-test="config"]').exists()).toBe(false)
    expect(rail()).not.toContain('rail-hidden')
  })

  it('?tab=warden ouvre le sous-onglet Warden ; le bandeau nomme la RAM', async () => {
    const servers = [{ ...fixtureServers[0]!, needsRestart: true, pendingChanges: ['warden.memory'] }, ...fixtureServers.slice(1)]
    const w = await mountConfig({}, servers, '/servers/survie/config?tab=warden')
    expect(w.find('[data-test="warden-settings"]').exists()).toBe(true)
    expect(w.get('[data-test="config-tab-warden"]').attributes('aria-selected')).toBe('true')
    expect(w.get('[data-test="restart-banner"]').text()).toContain('En attente : RAM')
  })
})
