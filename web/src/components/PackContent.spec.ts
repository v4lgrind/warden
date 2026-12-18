import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createMemoryHistory, createRouter } from 'vue-router'
import { i18n } from '@/i18n'
import { mockApi } from '@/test/mockApi'
import { jar } from '@/test/fixtures/mods'
import type { PackMod, PackView } from '@/api/mods'
import PackContent from './PackContent.vue'

const mod = (over: Partial<PackMod>): PackMod => ({
  projectId: '1',
  fileId: '10',
  fileName: 'mod.jar',
  name: 'Mod',
  pageUrl: '',
  clientOnly: false,
  bundled: false,
  status: 'installed',
  ...over,
})
const pack = (over: Partial<PackView> = {}): PackView => ({
  mods: [
    mod({ projectId: '1023913', name: 'Subtle Effects', fileName: 'SubtleEffects-1.15.3.jar', status: 'failed' }),
    mod({ projectId: '306612', name: 'Fabric API', fileName: 'fabric-api-0.92.jar', file: 'fabric-api-0.92.jar' }),
    mod({ projectId: '238222', name: 'JEI', fileName: 'jei.jar', file: 'jei.jar' }),
    mod({ projectId: '555', name: 'Old Mod', fileName: 'old.jar', status: 'excluded' }),
    mod({ projectId: '', name: 'Bundled', fileName: 'bundled.jar', file: 'bundled.jar', bundled: true }),
  ],
  excluded: [{ projectId: '555', name: 'Old Mod' }],
  ...over,
})

function show(p: PackView, extra: Record<string, () => [number, unknown?]> = {}) {
  const { calls } = mockApi({ 'PATCH /api/servers/survie/mods/pack/1023913': () => [204], ...extra })
  const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/:p(.*)*', component: { template: '<div/>' } }] })
  const installed = [jar({ file: 'fabric-api-0.92.jar', origin: 'pack', dependencyOf: ['JEI'] }), jar({ file: 'jei.jar', origin: 'pack' })]
  const w = mount(PackContent, { props: { serverId: 'survie', pack: p, installed }, global: { plugins: [i18n, router] } })
  return { w, calls }
}

describe('PackContent', () => {
  beforeEach(() => {
    i18n.global.locale.value = 'fr'
  })
  afterEach(() => vi.unstubAllGlobals())

  it('problems on top, the excluded next, the rest folded with a count', () => {
    const { w } = show(pack())
    expect(w.get('[data-test="pack-count"]').text()).toBe('Mods du pack : 5. Installés : 3.')
    const problems = w.get('[data-test="pack-problems"]')
    expect(problems.text()).toContain('Subtle Effects')
    expect(problems.text()).toContain('échec du téléchargement')
    expect(problems.text()).toContain('SubtleEffects-1.15.3.jar')
    expect(w.get('[data-test="pack-excluded"]').text()).toContain('Old Mod')
    expect(w.get('[data-test="pack-rest"] summary').text()).toBe('3 autres mods du pack')
  })

  it('a mod nobody needs is excluded at once', async () => {
    const { w, calls } = show(pack())
    await w.get('[data-test="pack-problems"] [data-test="pack-exclude"]').trigger('click')
    await flushPromises()
    expect(calls.find((c) => c.method === 'PATCH')?.body).toEqual({ enabled: false })
    expect(w.emitted('changed')).toHaveLength(1)
  })

  it('a mod others need asks first, naming them', async () => {
    const { w, calls } = show(pack())
    const fabric = w.findAll('[data-test="pack-rest"] [data-test="pack-row"]').find((r) => r.text().includes('Fabric API'))!
    await fabric.get('[data-test="pack-exclude"]').trigger('click')
    expect(fabric.text()).toContain('Exclure Fabric API du pack ? JEI en dépend.')
    expect(calls.some((c) => c.method === 'PATCH')).toBe(false)
  })

  it('a bundled jar cannot be excluded; the filter narrows the list', async () => {
    const { w } = show(pack())
    const bundled = w.findAll('[data-test="pack-row"]').find((r) => r.text().includes('Bundled'))!
    expect(bundled.find('[data-test="pack-exclude"]').exists()).toBe(false)
    expect(bundled.text()).not.toContain('du pack ?') // no question left open on it
    await w.get('#pack-search').setValue('jei')
    expect(w.findAll('[data-test="pack-rest"] [data-test="pack-row"]').map((r) => r.text())).toHaveLength(1)
  })

  it('an excluded mod is put back', async () => {
    const { w, calls } = show(pack(), { 'PATCH /api/servers/survie/mods/pack/555': () => [204] })
    await w.get('[data-test="pack-include"]').trigger('click')
    await flushPromises()
    expect(calls.find((c) => c.path.endsWith('/555'))?.body).toEqual({ enabled: true })
  })

  it('without a CurseForge key: the invitation, and exclusion by slug', async () => {
    const { w, calls } = show(pack({ mods: [], excluded: [], unavailable: 'cf_key' }), {
      'PATCH /api/servers/survie/mods/pack/subtle-effects': () => [204],
    })
    expect(w.get('[data-test="pack-unavailable"]').text()).toContain('clé CurseForge')
    await w.get('#pack-slug').setValue(' Subtle-Effects ')
    await w.get('[data-test="pack-slug"]').trigger('submit')
    await flushPromises()
    expect(calls.some((c) => c.method === 'PATCH' && c.path.endsWith('/subtle-effects'))).toBe(true)
  })

  it('the file of a failed mod can be imported from its row', async () => {
    const { w, calls } = show(pack(), {
      'POST /api/servers/survie/mods/files': () => [
        201,
        [{ file: 'SubtleEffects-1.15.3.jar', folder: 'downloads', packMod: 'Subtle Effects' }],
      ],
    })
    const input = w.get('[data-test="pack-problems"] [data-test="pack-import"]')
    Object.defineProperty(input.element, 'files', { value: [new File(['x'], 'subtle.jar')] })
    await input.trigger('change')
    await flushPromises()
    expect(calls.find((c) => c.method === 'POST')?.body).toBeInstanceOf(FormData)
    expect(w.emitted('changed')).toHaveLength(1)
  })
})
