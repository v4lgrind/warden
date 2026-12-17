import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { createMemoryHistory, createRouter } from 'vue-router'
import { i18n } from '@/i18n'
import { routes } from '@/router'
import { mockApi, type Handler } from '@/test/mockApi'
import { fixtureSettings } from '@/test/fixtures/settings'
import SettingsView from './SettingsView.vue'

async function mountSettings(api: Record<string, Handler>, path = '/settings') {
  const mock = mockApi(api)
  const router = createRouter({ history: createMemoryHistory(), routes })
  await router.push(path)
  const w = mount(SettingsView, { global: { plugins: [i18n, router] }, attachTo: document.body })
  await flushPromises()
  return { w, ...mock }
}

describe('SettingsView', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    i18n.global.locale.value = 'fr'
  })
  afterEach(() => {
    vi.unstubAllGlobals()
    document.body.innerHTML = ''
  })

  it('champ verrouillé par une variable d’environnement', async () => {
    const { w } = await mountSettings({ 'GET /api/settings': () => [200, fixtureSettings({ locked: { 'ports.min': 'WARDEN_PORTS_MIN' } })] })
    const input = w.get('[data-test="setting-ports.min"] input')
    expect(input.attributes('disabled')).toBeDefined()
    expect(w.get('[data-test="setting-ports.min"]').text()).toContain('WARDEN_PORTS_MIN')
  })

  it('n’envoie que les champs changés, jamais un secret laissé vide', async () => {
    const { w, calls } = await mountSettings({
      'GET /api/settings': () => [200, fixtureSettings()],
      'PATCH /api/settings': () => [200, fixtureSettings()],
    })
    expect(w.get('[data-test="setting-oidc.client_secret"]').text()).toContain('enregistré')
    await w.get('[data-test="setting-oidc.issuer"] input').setValue('https://id2.example.org')
    await w.get('[data-test="sso-save"]').trigger('click')
    await flushPromises()
    expect(calls.find((c) => c.method === 'PATCH')?.body).toEqual({ 'oidc.issuer': 'https://id2.example.org' })
  })

  it('« Effacer » envoie null pour un secret', async () => {
    const { w, calls } = await mountSettings({
      'GET /api/settings': () => [200, fixtureSettings()],
      'PATCH /api/settings': () => [200, fixtureSettings({ secrets: {} })],
    })
    await w.get('[data-test="setting-oidc.client_secret"] [data-test="secret-clear"]').trigger('click')
    await w.get('[data-test="sso-save"]').trigger('click')
    await flushPromises()
    expect(calls.find((c) => c.method === 'PATCH')?.body).toEqual({ 'oidc.client_secret': null })
  })

  it('bandeaux : redémarrage requis et erreur du fichier', async () => {
    const { w } = await mountSettings({
      'GET /api/settings': () => [200, fixtureSettings({ restartRequired: true, configError: { line: 12, code: 'ports.range_invalid', field: 'ports.min' } })],
    })
    expect(w.get('[data-test="restart-required"]').text()).toContain('Redémarre Warden')
    const err = w.get('[data-test="config-error"]').text()
    expect(err).toContain('ligne 12')
    expect(err).toContain('plage de ports')
  })

  it('erreur de validation traduite après enregistrement', async () => {
    const { w } = await mountSettings({
      'GET /api/settings': () => [200, fixtureSettings()],
      'PATCH /api/settings': () => [422, { error: { code: 'ports.range_invalid', field: 'ports.max' } }],
    })
    await w.get('[data-test="setting-ports.max"] input').setValue('1')
    await w.get('[data-test="general-save"]').trigger('click')
    await flushPromises()
    expect(w.get('[data-test="general-error"]').text()).toContain('plage de ports')
  })

  it('affiche la version de Warden, même si les réglages ne se chargent pas', async () => {
    const { w } = await mountSettings({
      'GET /api/settings': () => [500, { error: { code: 'internal' } }],
      'GET /api/health': () => [200, { status: 'ok', version: '1.2.3' }],
    })
    expect(w.get('[data-test="version"]').text()).toBe('Warden 1.2.3')
  })

  it('retour de liaison : message de réussite', async () => {
    const { w } = await mountSettings({ 'GET /api/settings': () => [200, fixtureSettings()] }, '/settings?sso=linked')
    expect(w.get('[data-test="sso-message"]').text()).toContain('lié')
  })
})
