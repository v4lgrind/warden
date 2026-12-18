import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { i18n } from '@/i18n'
import { mockApi } from '@/test/mockApi'
import ModImport from './ModImport.vue'

const send = async (answer: [number, unknown?]) => {
  mockApi({ 'POST /api/servers/survie/mods/files': () => answer })
  const w = mount(ModImport, { props: { serverId: 'survie' }, global: { plugins: [i18n] } })
  await w.get('[data-test="mod-import"]').trigger('drop', { dataTransfer: { files: [new File(['x'], 'mine.jar')] } })
  await flushPromises()
  return w
}

describe('ModImport', () => {
  beforeEach(() => {
    i18n.global.locale.value = 'fr'
  })
  afterEach(() => vi.unstubAllGlobals())

  it('a dropped jar goes to the server', async () => {
    const w = await send([201, [{ file: 'mine.jar', folder: 'mods' }]])
    expect(w.get('[data-test="import-done"]').text()).toBe('mine.jar ajouté : il tournera au prochain démarrage.')
    expect(w.emitted('changed')).toHaveLength(1)
  })

  it('a jar that fills a pack gap says so', async () => {
    const w = await send([201, [{ file: 'SubtleEffects-1.15.3.jar', folder: 'downloads', packMod: 'Subtle Effects' }]])
    expect(w.get('[data-test="import-done"]').text()).toContain('comble le trou de Subtle Effects')
  })

  it('a refusal is explained', async () => {
    const w = await send([422, { error: { code: 'mod_wrong_loader', field: 'file' } }])
    expect(w.get('[data-test="import-error"]').text()).toBe('Ce mod est fait pour un autre loader que celui du serveur.')
    expect(w.emitted('changed')).toBeUndefined()
  })
})
