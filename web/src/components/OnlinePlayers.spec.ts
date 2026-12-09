import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { i18n } from '@/i18n'
import { mockApi } from '@/test/mockApi'
import { fixtureServers } from '@/test/fixtures/servers'
import OnlinePlayers from './OnlinePlayers.vue'

const survie = { ...fixtureServers[0]!, state: 'online' as const }
const steve = { name: 'Steve', gameMode: 'creative', dimension: 'minecraft:the_nether', pos: [-13, 64, 5], health: 17.5, op: true, whitelisted: false }
const alex = { name: 'Alex', gameMode: null, dimension: null, pos: null, health: null, op: false, whitelisted: true }

function setup(players = [steve, alex]) {
  return mockApi({
    'GET /api/servers/survie/players/online': () => [200, players],
    'POST /api/servers/survie/players/Alex/kick': () => [204],
    'POST /api/servers/survie/players/Steve/message': () => [204],
    'POST /api/servers/survie/players/Steve/teleport': () => [204],
  })
}

const mountIt = async (props = {}) => {
  const w = mount(OnlinePlayers, { props: { server: survie, ...props }, global: { plugins: [i18n] }, attachTo: document.body })
  await flushPromises()
  return w
}

describe('OnlinePlayers', () => {
  beforeEach(() => {
    i18n.global.locale.value = 'fr'
    vi.useFakeTimers()
  })
  afterEach(() => {
    vi.useRealTimers()
    vi.unstubAllGlobals()
    document.body.innerHTML = ''
  })

  it('affiche chaque joueur avec ses infos, n/d pour ce qui manque', async () => {
    setup()
    const w = await mountIt()
    const rows = w.findAll('[data-test="online-player"]')
    expect(rows).toHaveLength(2)
    expect(rows[0]!.text()).toContain('Steve')
    expect(rows[0]!.text()).toContain('Créatif')
    expect(rows[0]!.text()).toContain('Nether')
    expect(rows[0]!.text()).toContain('-13 64 5')
    expect(rows[0]!.text()).toContain('vie 17.5')
    expect(rows[0]!.text()).not.toContain('♥')
    expect(rows[1]!.get('.facts').text()).toBe('Infos indisponibles')
    expect(w.get('[data-test="online-count"]').text()).toContain('2')
    w.unmount()
  })

  it('kick : confirmation dans la ligne, avec la raison', async () => {
    const { calls } = setup()
    const w = await mountIt()
    const alexRow = w.findAll('[data-test="online-player"]')[1]!
    await alexRow.get('[data-test="player-more"]').trigger('click')
    await alexRow.get('[data-test="player-action-kick"]').trigger('click')
    expect(alexRow.find('[data-test="player-menu"]').exists()).toBe(false)
    expect(calls.some((c) => c.method === 'POST')).toBe(false)
    await alexRow.get('[data-test="player-reason"]').setValue('triche')
    await alexRow.get('[data-test="confirm-ok"]').trigger('click')
    await flushPromises()
    const kick = calls.find((c) => c.path === '/api/servers/survie/players/Alex/kick')
    expect(kick?.body).toEqual({ text: 'triche' })
    w.unmount()
  })

  it('Message et Mode de jeu visibles, le reste dans « Plus »', async () => {
    setup()
    const w = await mountIt()
    const steveRow = w.findAll('[data-test="online-player"]')[0]!
    expect(steveRow.find('[data-test="player-action-message"]').exists()).toBe(true)
    expect(steveRow.find('[data-test="player-action-gamemode"]').exists()).toBe(true)
    for (const a of ['kick', 'ban', 'deop', 'whitelist', 'teleport']) {
      expect(steveRow.find(`[data-test="player-action-${a}"]`).exists()).toBe(false)
    }
    const more = steveRow.get('[data-test="player-more"]')
    expect(more.attributes('aria-expanded')).toBe('false')
    await more.trigger('click')
    expect(more.attributes('aria-expanded')).toBe('true')
    const menu = steveRow.get('[data-test="player-menu"]')
    expect(menu.text()).toContain('Téléporter vers…')
    expect(menu.text()).toContain('Retirer op')
    expect(menu.text()).toContain('Whitelister')
    expect(menu.text()).toContain('Expulser…')
    expect(menu.text()).toContain('Bannir…')
    document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }))
    await flushPromises()
    expect(steveRow.find('[data-test="player-menu"]').exists()).toBe(false)
    w.unmount()
  })

  it('téléporter : le choix du joueur s’ouvre dans la ligne', async () => {
    const { calls } = setup()
    const w = await mountIt()
    const steveRow = w.findAll('[data-test="online-player"]')[0]!
    await steveRow.get('[data-test="player-more"]').trigger('click')
    await steveRow.get('[data-test="player-menu-teleport"]').trigger('click')
    await steveRow.get('[data-test="player-action-teleport"]').setValue('Alex')
    await flushPromises()
    expect(calls.find((c) => c.path === '/api/servers/survie/players/Steve/teleport')?.body).toEqual({ target: 'Alex' })
    w.unmount()
  })

  it('message vide : rien n’est envoyé', async () => {
    const { calls } = setup()
    const w = await mountIt()
    const steveRow = w.findAll('[data-test="online-player"]')[0]!
    await steveRow.get('[data-test="player-action-message"]').trigger('click')
    await steveRow.get('[data-test="player-message"]').setValue('   ')
    await steveRow.get('form').trigger('submit')
    await flushPromises()
    expect(calls.some((c) => c.method === 'POST')).toBe(false)
    w.unmount()
  })

  it('relit toutes les 2 s, et s’arrête au démontage', async () => {
    const { calls } = setup()
    const w = await mountIt()
    const reads = () => calls.filter((c) => c.path.endsWith('/players/online')).length
    expect(reads()).toBe(1)
    await vi.advanceTimersByTimeAsync(2000)
    expect(reads()).toBe(2)
    w.unmount()
    await vi.advanceTimersByTimeAsync(6000)
    expect(reads()).toBe(2)
  })

  it('une lecture lente n’est pas doublée par les suivantes', async () => {
    const { calls, fetchMock } = setup()
    const w = await mountIt()
    const reads = () => calls.filter((c) => c.path.endsWith('/players/online')).length
    expect(reads()).toBe(1)
    // From now on the server takes forever to answer.
    fetchMock.mockImplementation((input: string) => {
      calls.push({ method: 'GET', path: input, body: undefined, headers: {} })
      return new Promise<Response>(() => {})
    })
    await vi.advanceTimersByTimeAsync(6000)
    expect(reads()).toBe(2)
    w.unmount()
  })

  it('personne en ligne : une phrase', async () => {
    setup([])
    const w = await mountIt()
    expect(w.get('[data-test="online-empty"]').text()).toContain('Personne')
    w.unmount()
  })

  it('le joueur visé est mis en évidence', async () => {
    setup()
    const w = await mountIt({ focus: 'Alex' })
    expect(w.findAll('[data-test="online-player"]')[1]!.classes()).toContain('focused')
    w.unmount()
  })
})
