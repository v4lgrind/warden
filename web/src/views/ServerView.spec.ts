import { beforeEach, describe, expect, it } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { createMemoryHistory, createRouter } from 'vue-router'
import { i18n } from '@/i18n'
import { routes } from '@/router'
import App from '@/App.vue'

async function mountAt(path: string) {
  const router = createRouter({ history: createMemoryHistory(), routes })
  await router.push(path)
  const wrapper = mount(App, { global: { plugins: [i18n, router] } })
  await flushPromises()
  return wrapper
}

describe('ServerView', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    i18n.global.locale.value = 'fr'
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
    expect(vitals.get('[data-test="memory"]').text()).toBe('Mémoire : 2,6 sur 4 Go')
    expect(vitals.text()).toContain('Processeur : 38 %')
    expect(w.findAll('[data-test="stat-value"]')).toHaveLength(0)
  })

  it('serveur en panne : en-tête traité en alerte, avec la cause en mots', async () => {
    const w = await mountAt('/servers/modded-create')
    const header = w.get('[data-test="server-header"]')
    expect(header.classes()).toContain('is-crashed')
    expect(header.get('[data-test="crash-cause"]').text()).toContain('Le mod create-6.0.4.jar a fait planter le serveur.')
    expect(header.find('[data-test="crash-icon"]').exists()).toBe(true)
  })

  it('aperçu console : 8 lignes de démo et un champ de commande', async () => {
    const w = await mountAt('/servers/survie')
    expect(w.findAll('[data-test="console-line"]')).toHaveLength(8)
    expect(w.find('[data-test="console-input"]').exists()).toBe(true)
  })

  it('envoyer une commande l’ajoute à la console', async () => {
    const w = await mountAt('/servers/survie')
    await w.get('[data-test="console-input"]').setValue('say salut')
    await w.get('[data-test="console-form"]').trigger('submit')
    const lines = w.findAll('[data-test="console-line"]').map((l) => l.text())
    expect(lines.some((l) => l.includes('> say salut'))).toBe(true)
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

  it('onglet Mods → bientôt disponible, au jalon J4', async () => {
    const w = await mountAt('/servers/survie/mods')
    expect(w.text()).toContain('J4')
    expect(w.get('[aria-current="page"][data-test="section-tab"]').text()).toBe('Mods')
  })
})

describe('ServerView — serveur hors ligne', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    i18n.global.locale.value = 'fr'
  })

  it('pas de tuiles de mesure vides quand le serveur est en panne ou arrêté', async () => {
    for (const id of ['modded-create', 'test-fabric']) {
      const w = await mountAt(`/servers/${id}`)
      expect(w.find('[data-test="vitals"]').exists()).toBe(false)
    }
  })
})
