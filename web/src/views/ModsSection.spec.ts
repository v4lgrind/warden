import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { createMemoryHistory, createRouter } from 'vue-router'
import { i18n } from '@/i18n'
import { routes } from '@/router'
import { mockApi, type Handler } from '@/test/mockApi'
import { FakeWebSocket } from '@/test/fakeWebSocket'
import { fixtureServers } from '@/test/fixtures/servers'
import type { ModsView } from '@/api/mods'
import { entry, jar } from '@/test/fixtures/mods'
import { useServersStore } from '@/stores/servers'
import App from '@/App.vue'

let mounted: VueWrapper | undefined
let calls: ReturnType<typeof mockApi>['calls']

const view = (): ModsView => ({
  entries: [
    entry({ id: 1, ref: 'chunky:ch-1', label: 'Chunky', pageUrl: 'https://modrinth.com/mod/chunky', addedAt: '2026-12-04T09:00:00Z', versionLabel: '1.5' }),
    entry({ id: 2, ref: 'lithium:AbCd1234', label: 'Lithium', fixed: true, addedAt: '2026-12-04T11:00:00Z', versionLabel: '0.15.0' }),
  ],
  installed: [
    jar({ file: 'Chunky-1.5.jar', origin: 'entry', entryId: 1, id: 'chunky', name: 'Chunky', version: '1.5', authors: ['pop4959'], depends: ['fabric-api'], dependencyOf: ['Sodium Extra', 'Krypton'] }),
    jar({ file: 'fabric-api-0.150.jar', origin: 'dependency', id: 'fabric-api', name: 'Fabric API', dependencyOf: ['Chunky'] }),
    jar({ file: 'handmade.jar', origin: 'manual', id: 'handmade', name: 'Handmade', description: 'Made by hand' }),
    jar({ file: 'broken.jar', origin: 'manual', unreadable: true }),
  ],
  pending: 1,
  lastStart: '2026-12-04T10:00:00Z',
  folder: 'mods',
  checkedAt: null,
  cfKey: true,
  pack: null,
})

async function mountMods(extra: Record<string, Handler> = {}, path = '/servers/test-fabric/mods') {
  ;({ calls } = mockApi({
    'GET /api/servers': () => [200, fixtureServers],
    'GET /api/servers/test-fabric/mods': () => [200, view()],
    ...extra,
  }))
  vi.stubGlobal('WebSocket', FakeWebSocket)
  const router = createRouter({ history: createMemoryHistory(), routes })
  await router.push(path)
  mounted = mount(App, { global: { plugins: [i18n, router] }, attachTo: document.body })
  await flushPromises()
  return mounted
}

const rows = (w: VueWrapper, group: string) => w.findAll(`[data-group="${group}"] [data-test="mod-row"]`)

describe('ModsSection', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    i18n.global.locale.value = 'fr'
  })
  afterEach(() => {
    mounted?.unmount()
    vi.unstubAllGlobals()
    localStorage.clear()
  })

  it('a modpack server: the pack card lists its mods, not the « Modpack » group', async () => {
    const v = view()
    v.installed.push(jar({ file: 'jei.jar', origin: 'pack', name: 'JEI' }))
    v.pack = {
      mods: [
        { projectId: '238222', fileId: '1', fileName: 'jei.jar', name: 'JEI', pageUrl: '', clientOnly: false, bundled: false, status: 'installed', file: 'jei.jar' },
      ],
      excluded: [],
    }
    const w = await mountMods({ 'GET /api/servers/test-fabric/mods': () => [200, v] })
    expect(w.get('[data-test="pack-content"]').text()).toContain('Mods du pack : 1. Installés : 1.')
    expect(w.get('#mods-pack').text()).toBe('Contenu du modpack')
    expect(rows(w, 'pack')).toHaveLength(0)
    expect(w.find('[data-group="pack"]').exists()).toBe(false)
    expect(w.find('[data-test="mod-import"]').exists()).toBe(true)
  })

  it('a pack that cannot be listed: its jars stay under « Modpack »', async () => {
    const v = view()
    v.installed.push(jar({ file: 'jei.jar', origin: 'pack', name: 'JEI' }))
    v.pack = { mods: [], excluded: [], unavailable: 'cf_key' }
    const w = await mountMods({ 'GET /api/servers/test-fabric/mods': () => [200, v] })
    expect(w.get('[data-test="pack-unavailable"]').text()).toContain('clé CurseForge')
    expect(rows(w, 'pack')).toHaveLength(1)
  })

  it('searches Modrinth and adds a hit', async () => {
    const w = await mountMods({
      'GET /api/servers/test-fabric/mods/search': () => [200, [
        { source: 'modrinth', slug: 'lithium', projectId: 'gvQq', title: 'Lithium', author: 'jellysquid', description: 'Fast', iconUrl: '', downloads: 1200, serverSide: 'optional', distributable: true, added: true },
        { source: 'modrinth', slug: 'ledger', projectId: 'LVN9', title: 'Ledger', author: 'Potatoboy', description: 'Logs', iconUrl: '', downloads: 50, serverSide: 'required', distributable: true, added: false },
      ]],
      'POST /api/servers/test-fabric/mods': () => [201, { id: 3 }],
    })
    await w.find('[data-test="mod-search"] input').setValue('lo')
    await w.find('[data-test="mod-search"]').trigger('submit')
    await flushPromises()
    const hits = w.findAll('[data-test="search-hit"]')
    expect(hits).toHaveLength(2)
    expect(hits[0]!.text()).toContain('Ajouté')
    expect(hits[0]!.find('[data-test="add-hit"]').exists()).toBe(false)
    await hits[1]!.find('[data-test="add-hit"]').trigger('click')
    await flushPromises()
    const post = calls.find((c) => c.method === 'POST' && c.path === '/api/servers/test-fabric/mods')
    expect(post?.body).toEqual({ input: 'ledger', label: 'Ledger' })
    expect(w.findAll('[data-test="search-hit"]')[1]!.text()).toContain('Ajouté')
  })

  it('shows the error under the paste field for a link it does not know', async () => {
    const w = await mountMods({
      'POST /api/servers/test-fabric/mods': () => [422, { error: { code: 'mod_ref_invalid', field: 'input' } }],
    })
    await w.find('[data-test="mod-paste"] input').setValue('https://evil.example/x')
    await w.find('[data-test="mod-paste"]').trigger('submit')
    await flushPromises()
    expect(w.find('[data-test="paste-error"]').text()).toMatch(/lien/i)
    expect(w.find('[data-test="cf-deps"]').exists()).toBe(true)
  })

  it('lists requested mods, pinned ones and what arrives at the next start', async () => {
    const w = await mountMods()
    const entries = w.findAll('[data-test="entry"]')
    expect(entries).toHaveLength(2)
    expect(entries[1]!.text()).toContain('Verrouillé')
    expect(entries[1]!.text()).toContain('au prochain démarrage')
    expect(entries[0]!.text()).not.toContain('au prochain démarrage')
    expect(w.find('[data-test="mods-pending"]').text()).toContain('1 mod')
    expect(w.find('[data-test="last-start"]').exists()).toBe(true)
  })

  it('groups the jars and names who depends on what', async () => {
    const w = await mountMods()
    expect(rows(w, 'entry')).toHaveLength(1)
    expect(rows(w, 'dependency')[0]!.find('[data-test="mod-dependency-of"]').text()).toContain('Chunky')
    expect(rows(w, 'manual')).toHaveLength(2)
    expect(rows(w, 'manual')[1]!.find('[data-test="mod-unreadable"]').exists()).toBe(true)
    // Only hand-copied jars can be switched off or deleted here.
    expect(rows(w, 'entry')[0]!.find('[data-test="file-toggle"]').exists()).toBe(false)
    expect(rows(w, 'manual')[0]!.find('[data-test="file-toggle"]').exists()).toBe(true)
  })

  it('confirms in the row before removing, naming the mods that depend on it', async () => {
    const w = await mountMods({ 'DELETE /api/servers/test-fabric/mods/entries/1': () => [204] })
    await w.findAll('[data-test="entry"]')[0]!.find('[data-test="entry-remove"]').trigger('click')
    await flushPromises()
    const confirm = w.find('[data-test="entry"] [role="group"]')
    expect(confirm.text()).toContain('Retirer Chunky')
    expect(confirm.text()).toContain('Sodium Extra et Krypton en dépendent')
    await confirm.find('[data-test="confirm-ok"]').trigger('click')
    await flushPromises()
    expect(calls.some((c) => c.method === 'DELETE' && c.path === '/api/servers/test-fabric/mods/entries/1')).toBe(true)
  })

  it('asks before switching off a mod others depend on, not otherwise', async () => {
    const w = await mountMods({
      'PATCH /api/servers/test-fabric/mods/entries/1': () => [204],
      'PATCH /api/servers/test-fabric/mods/entries/2': () => [204],
    })
    await w.findAll('[data-test="entry"]')[1]!.find('[data-test="entry-toggle"]').trigger('click')
    await flushPromises()
    expect(calls.some((c) => c.method === 'PATCH' && c.path.endsWith('/entries/2'))).toBe(true)
    await w.findAll('[data-test="entry"]')[0]!.find('[data-test="entry-toggle"]').trigger('click')
    await flushPromises()
    expect(calls.some((c) => c.method === 'PATCH' && c.path.endsWith('/entries/1'))).toBe(false)
    const confirm = w.find('[data-test="entry"] [role="group"]')
    expect(confirm.text()).toContain('Désactiver Chunky')
    expect(confirm.text()).toContain('Sodium Extra et Krypton en dépendent')
    await confirm.find('[data-test="confirm-ok"]').trigger('click')
    await flushPromises()
    expect(calls.find((c) => c.method === 'PATCH' && c.path.endsWith('/entries/1'))?.body).toEqual({ enabled: false })
  })

  it('names the mods waiting for a restart', async () => {
    const servers = fixtureServers.map((s) =>
      s.id === 'test-fabric' ? { ...s, state: 'online' as const, needsRestart: true, pendingChanges: ['mods.Lithium'] } : s,
    )
    ;({ calls } = mockApi({
      'GET /api/servers': () => [200, servers],
      'GET /api/servers/test-fabric/mods': () => [200, view()],
    }))
    vi.stubGlobal('WebSocket', FakeWebSocket)
    const router = createRouter({ history: createMemoryHistory(), routes })
    await router.push('/servers/test-fabric/mods')
    mounted = mount(App, { global: { plugins: [i18n, router] }, attachTo: document.body })
    await flushPromises()
    expect(mounted.text()).toContain('mod Lithium')
  })

  it('reloads the list when the server comes back online after a restart', async () => {
    let state: 'starting' | 'online' = 'starting'
    let lastStart: string | null = null
    ;({ calls } = mockApi({
      'GET /api/servers': () => [200, fixtureServers.map((s) => (s.id === 'test-fabric' ? { ...s, state } : s))],
      'GET /api/servers/test-fabric/mods': () => [200, lastStart ? view() : { ...view(), installed: [], lastStart: null }],
    }))
    vi.stubGlobal('WebSocket', FakeWebSocket)
    const router = createRouter({ history: createMemoryHistory(), routes })
    await router.push('/servers/test-fabric/mods')
    mounted = mount(App, { global: { plugins: [i18n, router] }, attachTo: document.body })
    await flushPromises()
    expect(rows(mounted, 'entry')).toHaveLength(0)

    ;[state, lastStart] = ['online', '2026-12-04T10:00:00Z']
    await useServersStore().refresh()
    await flushPromises()
    expect(rows(mounted, 'entry').map((r) => r.text())).toEqual([expect.stringContaining('Chunky')])
  })

  it('switches a hand-copied jar off', async () => {
    const w = await mountMods({ 'PATCH /api/servers/test-fabric/mods/files/handmade.jar': () => [204] })
    await rows(w, 'manual')[0]!.find('[data-test="file-toggle"]').trigger('click')
    await flushPromises()
    const patch = calls.find((c) => c.method === 'PATCH')
    expect(patch?.body).toEqual({ enabled: false })
  })

  it('tells a vanilla server takes no mods', async () => {
    const w = await mountMods({}, '/servers/creatif/mods')
    expect(w.find('[data-test="mods-vanilla"]').exists()).toBe(true)
    expect(w.find('[data-test="mod-search"]').exists()).toBe(false)
  })

  it('speaks English', async () => {
    i18n.global.locale.value = 'en'
    const w = await mountMods()
    expect(w.findAll('[data-test="entry"]')[1]!.text()).toContain('Locked')
  })

  it('?q= lance la recherche à l’ouverture (venue de « Chercher » dans l’encart)', async () => {
    const w = await mountMods({ 'GET /api/servers/test-fabric/mods/search': () => [200, []] }, '/servers/test-fabric/mods?q=enchdesc')
    await flushPromises()
    expect((w.get('#mod-search').element as HTMLInputElement).value).toBe('enchdesc')
    expect(calls.some((c) => c.path.startsWith('/api/servers/test-fabric/mods/search') && c.path.includes('q=enchdesc'))).toBe(true)
  })

  it('remembers the search site and searches CurseForge with it', async () => {
    let w = await mountMods({ 'GET /api/servers/test-fabric/mods/search': () => [200, []] })
    await w.get('[data-test="source-curseforge"]').setValue(true)
    expect(localStorage.getItem('warden.modSource')).toBe('curseforge')
    await w.get('#mod-search').setValue('waystones')
    await w.get('[data-test="mod-search"]').trigger('submit')
    await flushPromises()
    expect(calls.some((c) => c.path.includes('/mods/search') && c.path.includes('source=curseforge'))).toBe(true)
    w.unmount()
    w = await mountMods()
    expect((w.get('[data-test="source-curseforge"]').element as HTMLInputElement).checked).toBe(true)
  })

  it('without a CurseForge key, CurseForge points to the settings', async () => {
    localStorage.setItem('warden.modSource', 'curseforge')
    const w = await mountMods({ 'GET /api/servers/test-fabric/mods': () => [200, { ...view(), cfKey: false }] })
    expect(w.get('[data-test="cf-no-key"]').text()).toContain('clé CurseForge')
    expect(w.get('[data-test="cf-no-key"] a').attributes('href')).toBe('/settings#general')
    expect(w.find('#mod-search').exists()).toBe(false)
  })

  it('marks a CurseForge mod its author keeps off other tools, and adds the others by slug', async () => {
    localStorage.setItem('warden.modSource', 'curseforge')
    const w = await mountMods({
      'GET /api/servers/test-fabric/mods/search': () => [200, [
        { source: 'curseforge', slug: 'closed', projectId: '1', title: 'Closed', author: 'a', description: '', iconUrl: '', downloads: 3, serverSide: '', distributable: false, added: false },
        { source: 'curseforge', slug: 'waystones', projectId: '245755', title: 'Waystones', author: 'b', description: '', iconUrl: '', downloads: 9, serverSide: '', distributable: true, added: false },
      ]],
      'POST /api/servers/test-fabric/mods': () => [201, { id: 3 }],
    })
    await w.get('#mod-search').setValue('w')
    await w.get('[data-test="mod-search"]').trigger('submit')
    await flushPromises()
    const [closed, open] = w.findAll('[data-test="search-hit"]')
    expect(closed!.find('[data-test="add-hit"]').exists()).toBe(false)
    expect(closed!.get('[data-test="hit-closed"]').text()).toContain('interdit')
    expect(closed!.get('a').attributes('href')).toBe('https://www.curseforge.com/minecraft/mc-mods/closed')
    await open!.get('[data-test="add-hit"]').trigger('click')
    await flushPromises()
    expect(calls.find((c) => c.method === 'POST' && c.path === '/api/servers/test-fabric/mods')?.body).toEqual({ input: 'curseforge:waystones', label: 'Waystones' })
  })

  it('updates everything with the count, confirms the dependencies, then offers to restart', async () => {
    const up = (label: string) => ({ versionId: 'v', label, date: '2026-12-10T00:00:00Z' })
    const v = view()
    v.entries = [
      ...v.entries.map((e) => ({ ...e, update: up('9.9') })),
      entry({ id: 3, label: 'Sodium', update: up('0.9.4') }),
      entry({ id: 4, label: 'Balm', kind: 'dependency', update: null }),
    ]
    const w = await mountMods({
      'GET /api/servers/test-fabric/mods': () => [200, v],
      'POST /api/servers/test-fabric/mods/updates/preview': () => [200, { changes: [{ name: 'Sodium', from: '0.9.1', to: '0.9.4' }], addedDeps: ['Balm'], removedDeps: [] }],
      'POST /api/servers/test-fabric/mods/updates': () => [200, { restartNeeded: true }],
      'POST /api/servers/test-fabric/restart': () => [200, fixtureServers.find((s) => s.id === 'test-fabric')],
    })
    const all = w.get('[data-test="update-all"]')
    expect(all.text()).toBe('Tout mettre à jour (2)')
    await all.trigger('click')
    await flushPromises()
    expect(calls.find((c) => c.path.endsWith('/updates/preview'))?.body).toEqual({ entryIds: [] })
    const confirm = w.get('[data-test="update-confirm"]')
    expect(confirm.text()).toContain('Sodium 0.9.1 → 0.9.4')
    expect(confirm.text()).toContain('Ajoute : Balm')
    await confirm.get('[data-test="confirm-ok"]').trigger('click')
    await flushPromises()
    expect(calls.find((c) => c.method === 'POST' && c.path.endsWith('/mods/updates'))?.body).toEqual({ entryIds: [] })
    await w.get('[data-test="restart-now"] button').trigger('click')
    await flushPromises()
    expect(calls.some((c) => c.method === 'POST' && c.path === '/api/servers/test-fabric/restart')).toBe(true)
  })

  it('tells when the updates were checked and checks again on demand', async () => {
    const twoHours = new Date(Date.now() - 2 * 3600_000).toISOString()
    const w = await mountMods({
      'GET /api/servers/test-fabric/mods': () => [200, { ...view(), checkedAt: twoHours }],
      'POST /api/servers/test-fabric/mods/check': () => [204],
    })
    expect(w.get('[data-test="checked-at"]').text()).toBe('Vérifié il y a 2 heures')
    await w.get('[data-test="check-now"]').trigger('click')
    await flushPromises()
    expect(calls.some((c) => c.method === 'POST' && c.path.endsWith('/mods/check'))).toBe(true)
  })

  it('names the dependencies that leave with a removed mod', async () => {
    const w = await mountMods({
      'GET /api/servers/test-fabric/mods/entries/2/remove-preview': () => [200, { dependencies: ['Balm'] }],
    })
    await w.findAll('[data-test="entry"]')[1]!.get('[data-test="entry-remove"]').trigger('click')
    await flushPromises()
    expect(w.get('[data-test="entry"] [role="group"]').text()).toContain('Partira aussi : Balm')
  })

  it('links a jar Warden does not know through the search', async () => {
    const w = await mountMods({
      'GET /api/servers/test-fabric/mods/search': () => [200, [
        { source: 'modrinth', slug: 'handmade', projectId: 'HaNd', title: 'Handmade', author: 'me', description: '', iconUrl: '', downloads: 1, serverSide: '', distributable: true, added: false },
      ]],
      'PUT /api/servers/test-fabric/mods/files/handmade.jar/link': () => [204],
    })
    await rows(w, 'manual')[0]!.get('[data-test="mod-link"]').trigger('click')
    await flushPromises()
    expect((w.get('#mod-search').element as HTMLInputElement).value).toBe('Handmade')
    expect(w.get('[data-test="link-mode"]').text()).toContain('handmade.jar')
    await w.get('[data-test="link-hit"]').trigger('click')
    await flushPromises()
    expect(calls.find((c) => c.method === 'PUT')?.body).toEqual({ source: 'modrinth', projectId: 'HaNd' })
  })

  it('the no-result line spans the whole list (not squeezed into the icon column)', async () => {
    const w = await mountMods({ 'GET /api/servers/test-fabric/mods/search': () => [200, []] })
    await w.get('#mod-search').setValue('zzz')
    await w.get('[data-test="mod-search"]').trigger('submit')
    await flushPromises()
    expect(w.get('[data-test="no-hits"]').classes()).toContain('no-hits')
  })
})
