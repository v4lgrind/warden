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

async function mountPlayers(extra: Record<string, Handler> = {}, servers = fixtureServers) {
  ;({ calls } = mockApi({
    'GET /api/servers': () => [200, servers],
    'GET /api/servers/survie/lists/whitelist': () => [200, [{ name: 'Notch', uuid: '069a79f4-44e9-4726-a5be-fca90e38aaf5' }]],
    'GET /api/servers/survie/lists/ops': () => [200, []],
    'GET /api/servers/survie/lists/bans': () => [200, [{ name: 'Griefer', uuid: 'x', reason: 'griefing' }]],
    'GET /api/servers/survie/lists/ipbans': () => [200, []],
    ...extra,
  }))
  vi.stubGlobal('WebSocket', FakeWebSocket)
  const router = createRouter({ history: createMemoryHistory(), routes })
  await router.push('/servers/survie/players')
  mounted = mount(App, { global: { plugins: [i18n, router] }, attachTo: document.body })
  await flushPromises()
  return mounted
}

describe('PlayersSection', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    i18n.global.locale.value = 'fr'
  })
  afterEach(() => {
    mounted?.unmount()
    vi.unstubAllGlobals()
  })

  it('affiche les quatre listes et leurs entrées', async () => {
    const w = await mountPlayers()
    expect(w.get('[data-list="whitelist"]').text()).toContain('Notch')
    expect(w.get('[data-list="bans"]').text()).toContain('griefing')
    expect(w.get('[data-list="ops"]').text()).toContain('Personne')
    expect(w.get('[data-test="lists-effect"]').text()).toContain('immédiatement') // survie is online
  })

  it('ajouter puis retirer appelle l’API et recharge la liste', async () => {
    const w = await mountPlayers({
      'POST /api/servers/survie/lists/ops': () => [204],
      'DELETE /api/servers/survie/lists/whitelist/Notch': () => [204],
    })
    const ops = w.get('[data-list="ops"]')
    await ops.get('input[name="name"]').setValue('Notch')
    await ops.get('form').trigger('submit')
    await flushPromises()
    expect(calls.find((c) => c.method === 'POST')).toMatchObject({ path: '/api/servers/survie/lists/ops', body: { name: 'Notch' } })
    await w.get('[data-list="whitelist"] [data-test="remove-Notch"]').trigger('click')
    await flushPromises()
    expect(calls.some((c) => c.method === 'DELETE' && c.path === '/api/servers/survie/lists/whitelist/Notch')).toBe(true)
  })

  it('pseudo introuvable → message traduit sous le champ', async () => {
    const w = await mountPlayers({
      'POST /api/servers/survie/lists/whitelist': () => [422, { error: { code: 'player_not_found', field: 'name' } }],
    })
    const wl = w.get('[data-list="whitelist"]')
    await wl.get('input[name="name"]').setValue('personne_ici')
    await wl.get('form').trigger('submit')
    await flushPromises()
    expect(wl.text()).toContain('Aucun joueur Minecraft ne porte ce pseudo.')
  })

  it('serveur arrêté → effet au prochain démarrage', async () => {
    const stopped = fixtureServers.map((s) => (s.id === 'survie' ? { ...s, state: 'stopped' as const } : s))
    const w = await mountPlayers({}, stopped)
    expect(w.get('[data-test="lists-effect"]').text()).toContain('prochain démarrage')
  })
})
