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

function show(p: PackView, extra: Record<string, () => [number, unknown?]> = {}, source = 'curseforge') {
  const { calls, fetchMock } = mockApi({ 'PATCH /api/servers/survie/mods/pack/1023913': () => [204], ...extra })
  const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/:p(.*)*', component: { template: '<div/>' } }] })
  const installed = [jar({ file: 'fabric-api-0.92.jar', origin: 'pack', dependencyOf: ['JEI'] }), jar({ file: 'jei.jar', origin: 'pack' })]
  const w = mount(PackContent, { props: { serverId: 'survie', pack: p, installed, source }, global: { plugins: [i18n, router] } })
  return { w, calls, fetchMock }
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

  it('a mod others need says so on its row, asks first, then excludes', async () => {
    const { w, calls } = show(pack(), { 'PATCH /api/servers/survie/mods/pack/306612': () => [204] })
    const fabric = () => w.findAll('[data-test="pack-rest"] [data-test="pack-row"]').find((r) => r.text().includes('Fabric API'))!
    expect(fabric().get('[data-test="pack-needed-by"]').text()).toBe('Dépendance de JEI')
    await fabric().get('[data-test="pack-exclude"]').trigger('click')
    expect(fabric().text()).toContain('Exclure Fabric API du pack ? JEI en dépend. Le serveur risque de ne pas démarrer sans lui.')
    expect(calls.some((c) => c.method === 'PATCH')).toBe(false)
    await fabric().get('[data-test="confirm-ok"]').trigger('click')
    await flushPromises()
    expect(calls.find((c) => c.method === 'PATCH')).toMatchObject({
      path: '/api/servers/survie/mods/pack/306612',
      body: { enabled: false },
    })
  })

  it('one action at a time: the other buttons wait for it', async () => {
    const { w, fetchMock } = show(pack())
    let release!: () => void
    fetchMock.mockImplementationOnce(() => new Promise((r) => (release = () => r(new Response(null, { status: 204 })))))
    await w.get('[data-test="pack-problems"] [data-test="pack-exclude"]').trigger('click')
    expect(w.get('[data-test="pack-include"]').attributes('disabled')).toBeDefined()
    await w.get('[data-test="pack-include"]').trigger('click')
    expect(fetchMock).toHaveBeenCalledTimes(1)
    release()
    await flushPromises()
    expect(w.get('[data-test="pack-include"]').attributes('disabled')).toBeUndefined()
  })

  it('a jar carried in the zip is excluded by its file name, and put back the same way', async () => {
    const { w, calls } = show(pack(), { 'PATCH /api/servers/survie/mods/pack/bundled.jar': () => [204] })
    const row = w.findAll('[data-test="pack-rest"] [data-test="pack-row"]').find((r) => r.text().includes('Bundled'))!
    await row.get('[data-test="pack-exclude"]').trigger('click')
    await flushPromises()
    expect(calls.find((c) => c.method === 'PATCH')).toMatchObject({
      path: '/api/servers/survie/mods/pack/bundled.jar',
      body: { enabled: false },
    })
    const { w: w2, calls: calls2 } = show(
      pack({
        mods: [mod({ projectId: '', name: 'My Mod', fileName: 'My Mod 1.0.jar', bundled: true, status: 'excluded' })],
        excluded: [{ projectId: '', name: 'My Mod', fileName: 'My Mod 1.0.jar', bundled: true }],
      }),
      { 'PATCH /api/servers/survie/mods/pack/My%20Mod%201.0.jar': () => [204] },
    )
    expect(w2.findAll('[data-test="pack-excluded"] [data-test="pack-row"]')).toHaveLength(1) // not listed twice
    await w2.get('[data-test="pack-include"]').trigger('click')
    await flushPromises()
    expect(calls2.find((c) => c.method === 'PATCH')).toMatchObject({
      path: '/api/servers/survie/mods/pack/My%20Mod%201.0.jar',
      body: { enabled: true },
    })
  })

  it('a jar from the zip renamed by a new pack version stays listed, to be put back', () => {
    const { w } = show(pack({ excluded: [{ projectId: '', name: 'Old', fileName: 'old-1.0.jar', bundled: true }] }))
    const rows = w.findAll('[data-test="pack-excluded"] [data-test="pack-row"]')
    expect(rows).toHaveLength(2) // Old Mod (by project) and the jar no line names any more
    expect(rows[1]!.text()).toContain('Old')
    expect(rows[1]!.find('[data-test="pack-include"]').exists()).toBe(true)
  })

  it('the filter narrows the list', async () => {
    const { w } = show(pack())
    await w.get('#pack-search').setValue('jei')
    const left = w.findAll('[data-test="pack-rest"] [data-test="pack-row"]')
    expect(left).toHaveLength(1)
    expect(left[0]!.text()).toContain('JEI')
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
    expect(w.get('[data-test="pack-message"]').text()).toBe('SubtleEffects-1.15.3.jar est prêt : l’image le prendra au prochain démarrage.')
  })

  it('a file that is not the expected one is said on the row', async () => {
    const { w } = show(pack(), { 'POST /api/servers/survie/mods/files': () => [201, [{ file: 'other.jar', folder: 'mods' }]] })
    const input = w.get('[data-test="pack-problems"] [data-test="pack-import"]')
    Object.defineProperty(input.element, 'files', { value: [new File(['x'], 'other.jar')] })
    await input.trigger('change')
    await flushPromises()
    expect(w.get('[data-test="pack-message"]').text()).toContain('ce n’est pas le fichier attendu (SubtleEffects-1.15.3.jar)')
  })

  it('a missing row offers a Modrinth search; one rest mod reads in the singular', async () => {
    const { w } = show(pack({ mods: pack().mods.slice(0, 2) }))
    await w.get('[data-test="pack-search"]').trigger('click')
    expect(w.emitted('search')).toEqual([['Subtle Effects']])
    expect(w.get('[data-test="pack-rest"] summary').text()).toBe('1 autre mod du pack')
  })

  it('a Modrinth pack row has no import: its image takes nothing from downloads/', () => {
    const { w } = show(pack(), {}, 'modrinth')
    expect(w.find('[data-test="pack-problems"] [data-test="pack-import"]').exists()).toBe(false)
    expect(w.find('[data-test="pack-problems"] [data-test="pack-exclude"]').exists()).toBe(true)
  })
})
