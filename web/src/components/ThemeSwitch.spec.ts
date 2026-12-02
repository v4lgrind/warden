import { beforeEach, describe, expect, it } from 'vitest'
import { mount } from '@vue/test-utils'
import { i18n } from '@/i18n'
import ThemeSwitch from './ThemeSwitch.vue'

describe('ThemeSwitch', () => {
  beforeEach(() => {
    window.localStorage.clear()
    i18n.global.locale.value = 'fr'
  })

  it('propose Auto, Clair et Sombre avec des libellés accessibles', () => {
    const w = mount(ThemeSwitch, { global: { plugins: [i18n] } })
    const labels = w.findAll('button').map((b) => b.attributes('aria-label'))
    expect(labels).toEqual(['Thème automatique', 'Thème clair', 'Thème sombre'])
  })

  it('cliquer sur Sombre applique le thème et marque le bouton', async () => {
    const w = mount(ThemeSwitch, { global: { plugins: [i18n] } })
    await w.get('[data-test="theme-dark"]').trigger('click')
    expect(document.documentElement.dataset.theme).toBe('dark')
    expect(w.get('[data-test="theme-dark"]').attributes('aria-pressed')).toBe('true')
    expect(w.get('[data-test="theme-auto"]').attributes('aria-pressed')).toBe('false')
  })
})
