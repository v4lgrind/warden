import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { i18n } from '@/i18n'
import { mockApi } from '@/test/mockApi'
import { browser } from '@/lib/browser'
import { fixtureSettings } from '@/test/fixtures/settings'
import SsoSettings from './SsoSettings.vue'

describe('SsoSettings', () => {
  beforeEach(() => {
    i18n.global.locale.value = 'fr'
  })
  afterEach(() => {
    vi.restoreAllMocks()
    vi.unstubAllGlobals()
    document.body.innerHTML = ''
  })

  it('« Lier mon compte » part vers l’adresse du fournisseur', async () => {
    mockApi({ 'POST /api/auth/oidc/link': () => [200, { url: 'https://id.example.org/authorize?x=1' }] })
    const go = vi.spyOn(browser, 'go').mockImplementation(() => {})
    const w = mount(SsoSettings, { props: { settings: fixtureSettings() }, global: { plugins: [i18n] } })
    expect(w.get('[data-test="sso-link"]').text()).toContain('Lier mon compte Pocket ID')
    await w.get('[data-test="sso-link"]').trigger('click')
    await flushPromises()
    expect(go).toHaveBeenCalledWith('https://id.example.org/authorize?x=1')
  })

  it('compte lié : « Délier » ; sub du fichier : verrouillé, sans bouton', async () => {
    mockApi({})
    const linked = mount(SsoSettings, {
      props: { settings: fixtureSettings({ oidc: { redirectUrl: 'x', linked: { subject: 'abc-123' }, subjectFromFile: false } }) },
      global: { plugins: [i18n] },
    })
    expect(linked.get('[data-test="sso-linked"]').text()).toBe('Lié à ton compte Pocket ID.')
    expect(linked.get('[data-test="sso-subject"]').text()).toBe('abc-123')
    expect(linked.find('[data-test="sso-unlink"]').exists()).toBe(true)
    const fromFile = mount(SsoSettings, {
      props: { settings: fixtureSettings({ oidc: { redirectUrl: 'x', linked: null, subjectFromFile: true } }) },
      global: { plugins: [i18n] },
    })
    expect(fromFile.find('[data-test="sso-link"]').exists()).toBe(false)
    expect(fromFile.text()).toContain('allowed_subject')
  })

  it('adresse de retour à copier', () => {
    mockApi({})
    const w = mount(SsoSettings, { props: { settings: fixtureSettings() }, global: { plugins: [i18n] } })
    expect(w.get('[data-test="sso-redirect"]').text()).toContain('https://warden.example.org/api/auth/oidc/callback')
  })
})
