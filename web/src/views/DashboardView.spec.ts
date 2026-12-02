import { beforeEach, describe, expect, it } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { createMemoryHistory, createRouter } from 'vue-router'
import { i18n } from '@/i18n'
import { routes } from '@/router'
import { useServersStore } from '@/stores/servers'
import App from '@/App.vue'

async function mountApp() {
  const router = createRouter({ history: createMemoryHistory(), routes })
  await router.push('/')
  const wrapper = mount(App, { global: { plugins: [i18n, router] }, attachTo: document.body })
  await flushPromises()
  return wrapper
}

describe('DashboardView', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    i18n.global.locale.value = 'fr'
  })

  it('affiche la phrase de flotte en titre', async () => {
    const w = await mountApp()
    const summary = w.get('[data-test="fleet-summary"]').text()
    expect(summary).toContain('9 joueurs connectés.')
    expect(summary).toContain('Un serveur a besoin de toi.')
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

  it("le seul bouton principal de l'alerte est « Redémarrer »", async () => {
    const w = await mountApp()
    const primaries = w.get('[data-test="alert-card"]').findAll('.btn-primary')
    expect(primaries).toHaveLength(1)
    expect(primaries[0]!.text()).toBe('Redémarrer')
  })

  it('état vide : propose « Créer un serveur » et explique quoi faire', async () => {
    const w = await mountApp()
    useServersStore().servers = []
    await flushPromises()
    const empty = w.get('[data-test="empty-state"]')
    expect(empty.text()).toContain("Aucun serveur pour l'instant.")
    expect(empty.get('.btn-primary').text()).toBe('Créer un serveur')
  })

  it('la bannière de démo est visible', async () => {
    const w = await mountApp()
    expect(w.get('[data-test="demo-banner"]').text()).toContain('démonstration')
  })

  it('changer de langue bascule les textes sans recharger', async () => {
    const w = await mountApp()
    await w.get('[data-test="locale-en"]').trigger('click')
    expect(w.get('[data-test="fleet-summary"]').text()).toContain('9 players online.')
    expect(document.documentElement.lang).toBe('en')
  })
})
