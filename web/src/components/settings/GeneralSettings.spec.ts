import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { i18n } from '@/i18n'
import { mockApi } from '@/test/mockApi'
import { fixtureSettings } from '@/test/fixtures/settings'
import GeneralSettings from './GeneralSettings.vue'

const SECRET = '$2a$10$fakeCurseForgeKeyForTests'

describe('GeneralSettings — CurseForge', () => {
  beforeEach(() => {
    i18n.global.locale.value = 'fr'
  })
  afterEach(() => {
    vi.unstubAllGlobals()
    document.body.innerHTML = ''
  })

  it('never shows a stored key: only that one is set', () => {
    mockApi({})
    const w = mount(GeneralSettings, { props: { settings: fixtureSettings({ secrets: { 'curseforge.api_key': true } }) }, global: { plugins: [i18n] } })
    const field = w.get('[data-test="setting-curseforge.api_key"]')
    expect((field.get('input').element as HTMLInputElement).value).toBe('')
    expect(field.get('input').attributes('type')).toBe('password')
    expect(field.text()).toContain('Clé enregistrée')
    expect(w.get('[data-test="cf-console"]').attributes('href')).toBe('https://console.curseforge.com/')
  })

  it.each([
    ['ok', 'La clé marche'],
    ['refused', 'CurseForge refuse cette clé'],
    ['unreachable', 'CurseForge ne répond pas'],
    ['missing', 'Aucune clé'],
  ])('tests the typed key and says the result (%s)', async (status, said) => {
    const { calls } = mockApi({ 'POST /api/settings/curseforge/test': () => [200, { status }] })
    const w = mount(GeneralSettings, { props: { settings: fixtureSettings() }, global: { plugins: [i18n] } })
    await w.get('[data-test="setting-curseforge.api_key"] input').setValue(SECRET)
    await w.get('[data-test="cf-test"]').trigger('click')
    await flushPromises()
    expect(calls.find((c) => c.path === '/api/settings/curseforge/test')?.body).toEqual({ key: SECRET })
    expect(w.get('[data-test="cf-test-result"]').text()).toContain(said)
    expect(w.text()).not.toContain(SECRET)
  })

  it('tests the stored key when nothing is typed; a key forced by the environment is locked', async () => {
    const { calls } = mockApi({ 'POST /api/settings/curseforge/test': () => [200, { status: 'ok' }] })
    const w = mount(GeneralSettings, {
      props: { settings: fixtureSettings({ secrets: { 'curseforge.api_key': true }, locked: { 'curseforge.api_key': 'WARDEN_CURSEFORGE_API_KEY' } }) },
      global: { plugins: [i18n] },
    })
    expect(w.get('[data-test="setting-curseforge.api_key"] input').attributes('disabled')).toBeDefined()
    expect(w.text()).toContain('WARDEN_CURSEFORGE_API_KEY')
    await w.get('[data-test="cf-test"]').trigger('click')
    await flushPromises()
    expect(calls.find((c) => c.path === '/api/settings/curseforge/test')?.body).toEqual({})
  })
})
