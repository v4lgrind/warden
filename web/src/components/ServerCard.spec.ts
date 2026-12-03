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
