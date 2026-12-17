import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { i18n } from '@/i18n'
import { mockApi, type Handler } from '@/test/mockApi'
import AccountSettings from './AccountSettings.vue'

function mountAccount(api: Record<string, Handler>) {
  const mock = mockApi(api)
  // Attached: a submit button outside its form only works in the document.
  const w = mount(AccountSettings, { global: { plugins: [i18n, createPinia()] }, attachTo: document.body })
  const fill = async (current: string, password: string) => {
    await w.get('input[name="current"]').setValue(current)
    await w.get('input[name="password"]').setValue(password)
    await w.get('form').trigger('submit')
    await flushPromises()
  }
  return { w, fill, ...mock }
}

describe('AccountSettings', () => {
  beforeEach(() => {
    i18n.global.locale.value = 'fr'
  })
  afterEach(() => {
    vi.unstubAllGlobals()
    document.body.innerHTML = ''
  })

  it('change le mot de passe, le dit et vide les champs', async () => {
    const { w, fill, calls } = mountAccount({ 'PUT /api/auth/password': () => [204] })
    expect(w.get('[data-test="account-save"]').attributes('disabled')).toBeDefined()
    await fill('ancien mot de passe', 'nouveau mot de passe')
    expect(calls[0]?.body).toEqual({ current: 'ancien mot de passe', password: 'nouveau mot de passe' })
    expect(w.get('[data-test="account-message"]').text()).toContain('Mot de passe changé')
    expect((w.get('input[name="current"]').element as HTMLInputElement).value).toBe('')
    expect((w.get('input[name="password"]').element as HTMLInputElement).value).toBe('')
  })

  it('mot de passe actuel faux → message sous le champ, saisie gardée', async () => {
    const { w, fill } = mountAccount({ 'PUT /api/auth/password': () => [422, { error: { code: 'current_password_wrong', field: 'current' } }] })
    await fill('faux', 'nouveau mot de passe')
    expect(w.get('[data-test="error-current"]').text()).toBe('Mot de passe actuel incorrect.')
    expect(w.find('[data-test="account-message"]').exists()).toBe(false)
    expect((w.get('input[name="password"]').element as HTMLInputElement).value).toBe('nouveau mot de passe')
  })

  it('nouveau mot de passe trop court → rien envoyé', async () => {
    const { w, fill, calls } = mountAccount({})
    await fill('ancien mot de passe', '123456789')
    expect(w.get('[data-test="error-password"]').text()).toContain('10 caractères')
    expect(calls).toHaveLength(0)
  })

  it('déconnecte les autres appareils', async () => {
    const { w, calls } = mountAccount({ 'POST /api/auth/logout-others': () => [204] })
    await w.get('[data-test="account-logout-others"]').trigger('click')
    await flushPromises()
    expect(calls[0]?.path).toBe('/api/auth/logout-others')
    expect(w.get('[data-test="account-message"]').text()).toBe('Tes autres appareils sont déconnectés.')
  })
})
