import { beforeEach, describe, expect, it } from 'vitest'
import { mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { createMemoryHistory, createRouter } from 'vue-router'
import { i18n } from '@/i18n'
import { routes } from '@/router'
import { fixtureServers } from '@/test/fixtures/servers'
import ServerCard from './ServerCard.vue'

const survie = fixtureServers[0]!
const router = createRouter({ history: createMemoryHistory(), routes })

describe('ServerCard', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    i18n.global.locale.value = 'fr'
  })

  it('badges « A planté » et « Erreurs dans les logs »', () => {
    const w = mount(ServerCard, {
      props: { server: { ...survie, logAlert: true, lastCrash: { eventId: 1, at: '2026-12-03T14:05:00Z', cause: 'oom' } } },
      global: { plugins: [i18n, router] },
    })
    expect(w.get('[data-test="badge-crash"]').text()).toBe('A planté')
    expect(w.get('[data-test="badge-logs"]').text()).toBe('Erreurs dans les logs')
  })

  it('aucun badge sans crash ni erreur', () => {
    const w = mount(ServerCard, { props: { server: survie }, global: { plugins: [i18n, router] } })
    expect(w.find('[data-test="badge-crash"]').exists()).toBe(false)
    expect(w.find('[data-test="badge-logs"]').exists()).toBe(false)
  })

  it('état « ne répond plus »', () => {
    const w = mount(ServerCard, {
      props: { server: { ...survie, state: 'unresponsive', stateSince: new Date(Date.now() - 4 * 60_000).toISOString() } },
      global: { plugins: [i18n, router] },
    })
    expect(w.text()).toContain('Ne répond plus')
    expect(w.get('[data-test="health"]').text()).toBe('Ne répond plus depuis 4 min')
  })
})

describe('ServerCard — mods', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    i18n.global.locale.value = 'fr'
  })
  const sub = (server: object) =>
    mount(ServerCard, { props: { server: { ...survie, port: 25641, mcVersion: '26.3', ...server } }, global: { plugins: [i18n, router] } })
      .get('[data-test="server-sub"]')
      .text()

  it('le nombre de mods dans le sous-titre, sans répéter le loader', () => {
    expect(sub({ type: 'fabric', mods: { loader: 'fabric', count: 42, pack: null } })).toBe('Fabric 26.3 · 42 mods · port 25641')
    expect(sub({ type: 'paper', mods: { loader: 'paper', count: 12, pack: null } })).toBe('Paper 26.3 · 12 plugins · port 25641')
    expect(sub({ type: 'modpack', mods: { loader: 'fabric', count: 186, pack: { name: 'Cobblemon', version: '1.6.1' } } })).toBe(
      'Modpack Cobblemon 26.3 · 186 mods · port 25641',
    )
  })

  it('pas de nombre tant que les mods n’ont pas été comptés, ni pour Vanilla', () => {
    expect(sub({ type: 'fabric', mods: { loader: 'fabric', count: null, pack: null } })).toBe('Fabric 26.3 · port 25641')
    expect(sub({ type: 'vanilla', mods: null })).toBe('Vanilla 26.3 · port 25641')
    expect(sub({ type: 'modpack', mods: { loader: 'fabric', count: null, pack: { name: 'Cobblemon', version: '' } } })).toBe(
      'Modpack Cobblemon 26.3 · port 25641',
    )
  })
})
