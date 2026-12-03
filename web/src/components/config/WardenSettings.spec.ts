import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { i18n } from '@/i18n'
import { mockApi } from '@/test/mockApi'
import { fixtureServers } from '@/test/fixtures/servers'
import WardenSettings from './WardenSettings.vue'

const survie = { ...fixtureServers[0]!, autostart: true }

describe('WardenSettings', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    i18n.global.locale.value = 'fr'
  })
  afterEach(() => vi.unstubAllGlobals())

  it('affiche nom, RAM en Go et démarrage avec la machine', () => {
    mockApi({})
    const w = mount(WardenSettings, { props: { server: survie }, global: { plugins: [i18n] } })
    expect((w.get('input[name="name"]').element as HTMLInputElement).value).toBe('Survie')
    expect((w.get('input[name="memory"]').element as HTMLInputElement).value).toBe('4')
    expect((w.get('[data-test="autostart"]').element as HTMLInputElement).checked).toBe(true)
    expect(w.find('[data-test="save-bar"]').exists()).toBe(false)
  })

  it('n’envoie que les champs modifiés', async () => {
    const { calls } = mockApi({
      'PATCH /api/servers/survie/settings': () => [200, { ...survie, memoryMb: 6144 }],
      'GET /api/servers': () => [200, fixtureServers],
    })
    const w = mount(WardenSettings, { props: { server: survie }, global: { plugins: [i18n] } })
    await w.get('input[name="memory"]').setValue('6')
    await w.get('[data-test="autostart"]').setValue(false)
    expect(w.get('[data-test="save-bar"]').text()).toContain('2 changements')
    await w.get('[data-test="save-submit"]').trigger('click')
    await flushPromises()
    const patch = calls.find((c) => c.method === 'PATCH')
    expect(patch?.body).toEqual({ memoryMb: 6144, autostart: false })
  })

  it('erreur de champ affichée sous le champ', async () => {
    mockApi({ 'PATCH /api/servers/survie/settings': () => [409, { error: { code: 'name_taken', field: 'name' } }] })
    const w = mount(WardenSettings, { props: { server: survie }, global: { plugins: [i18n] } })
    await w.get('input[name="name"]').setValue('Créatif')
    await w.get('[data-test="save-submit"]').trigger('click')
    await flushPromises()
    expect(w.get('[data-test="error-name"]').text()).toBe('Un serveur porte déjà ce nom.')
  })
})
