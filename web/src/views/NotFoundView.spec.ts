import { describe, expect, it } from 'vitest'
import { mount, RouterLinkStub } from '@vue/test-utils'
import { i18n } from '@/i18n'
import NotFoundView from './NotFoundView.vue'

describe('NotFoundView', () => {
  it('propose de revenir aux serveurs', () => {
    i18n.global.locale.value = 'fr'
    const w = mount(NotFoundView, { global: { plugins: [i18n], stubs: { RouterLink: RouterLinkStub } } })
    expect(w.text()).toContain('Page introuvable')
    expect(w.getComponent(RouterLinkStub).text()).toBe('Retour aux serveurs')
  })
})
