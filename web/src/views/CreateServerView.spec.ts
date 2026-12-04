import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { createMemoryHistory, createRouter } from 'vue-router'
import { i18n } from '@/i18n'
import { routes } from '@/router'
import { mockApi, type Handler } from '@/test/mockApi'
import { fixtureServers } from '@/test/fixtures/servers'
import App from '@/App.vue'

let mounted: VueWrapper | undefined
let calls: ReturnType<typeof mockApi>['calls']

const versions = {
  'GET /api/versions': (): [number, unknown] => [200, { latest: '26.3', versions: [{ id: '26.3', type: 'release' }, { id: '26.2', type: 'release' }] }],
  'GET /api/versions?snapshots=1': (): [number, unknown] => [
    200,
    { latest: '26.3', versions: [{ id: '26.4-pre-3', type: 'snapshot' }, { id: '26.3', type: 'release' }] },
  ],
  'GET /api/servers/defaults': (): [number, unknown] => [
    200,
    { memoryMb: { vanilla: 2048, paper: 2048, fabric: 3072, neoforge: 4096, modpack: 6144 }, port: 25567, backupSchedule: '0 4 * * *', backupKeep: 7 },
  ],
  'GET /api/versions?type=paper': (): [number, unknown] => [200, { latest: '26.3', versions: [{ id: '26.3', type: 'release' }] }],
  'GET /api/versions?type=neoforge': (): [number, unknown] => [200, { latest: '26.1.2', versions: [{ id: '26.1.2', type: 'release' }, { id: '1.21.1', type: 'release' }] }],
  'GET /api/servers': (): [number, unknown] => [200, []],
}

async function mountCreate(extra: Record<string, Handler> = {}) {
  ;({ calls } = mockApi({ ...versions, ...extra }))
  const router = createRouter({ history: createMemoryHistory(), routes })
  await router.push('/servers/new')
  mounted = mount(App, { global: { plugins: [i18n, router] }, attachTo: document.body })
  await flushPromises()
  return mounted
}

async function fill(w: VueWrapper) {
  await w.get('input[name="name"]').setValue('Survie')
  await w.get('input[name="eula"]').setValue(true)
}

describe('CreateServerView', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    i18n.global.locale.value = 'fr'
  })
  afterEach(() => {
    mounted?.unmount()
    vi.unstubAllGlobals()
  })

  it('pré-remplit la dernière version stable, 2 Go et le port libre', async () => {
    const w = await mountCreate()
    expect((w.get('select[name="version"]').element as HTMLSelectElement).value).toBe('26.3')
    expect(w.findAll('select[name="version"] option').map((o) => o.text())).toEqual(['26.3', '26.2'])
    expect((w.get('input[name="memory"]').element as HTMLInputElement).value).toBe('2')
    expect((w.get('input[name="port"]').element as HTMLInputElement).value).toBe('25567')
  })

  it('les snapshots apparaissent avec la case', async () => {
    const w = await mountCreate()
    await w.get('input[name="snapshots"]').setValue(true)
    await flushPromises()
    expect(w.findAll('select[name="version"] option').map((o) => o.text())).toContain('26.4-pre-3')
  })

  it('EULA non cochée → bouton inactif', async () => {
    const w = await mountCreate()
    await w.get('input[name="name"]').setValue('Survie')
    expect(w.get('[data-test="create-submit"]').attributes('disabled')).toBeDefined()
    await w.get('input[name="eula"]').setValue(true)
    expect(w.get('[data-test="create-submit"]').attributes('disabled')).toBeUndefined()
  })

  it('erreur 422 port_taken affichée sous le port', async () => {
    const w = await mountCreate({ 'POST /api/servers': () => [422, { error: { code: 'port_taken', field: 'port' } }] })
    await fill(w)
    await w.get('form').trigger('submit')
    await flushPromises()
    expect(w.get('[data-test="error-port"]').text()).toContain('déjà utilisé')
  })

  it('succès → envoie le bon corps puis ouvre la page du serveur', async () => {
    const created = { ...fixtureServers[0]!, id: 'survie', state: 'starting' }
    const w = await mountCreate({ 'POST /api/servers': () => [202, created] })
    await fill(w)
    await w.get('input[name="memory"]').setValue('3')
    await w.get('form').trigger('submit')
    await flushPromises()
    expect(calls.find((c) => c.method === 'POST')!.body).toEqual({
      name: 'Survie', type: 'vanilla', version: '26.3', memoryMb: 3072, port: 25567, eula: true,
      backupSchedule: '0 4 * * *', backupKeep: 7,
    })
    expect(w.vm.$router.currentRoute.value.path).toBe('/servers/survie')
  })

  it('choisir NeoForge recharge les versions et pré-remplit 4 Go', async () => {
    const w = await mountCreate({ 'POST /api/servers': () => [202, { ...fixtureServers[0]!, id: 'modde' }] })
    await w.get('input[name="type"][value="neoforge"]').setValue(true)
    await flushPromises()
    expect(w.findAll('select[name="version"] option').map((o) => o.text())).toEqual(['26.1.2', '1.21.1'])
    expect((w.get('input[name="memory"]').element as HTMLInputElement).value).toBe('4')
    expect(w.find('input[name="snapshots"]').exists()).toBe(false)
    await fill(w)
    await w.get('form').trigger('submit')
    await flushPromises()
    expect(calls.find((c) => c.method === 'POST')!.body).toMatchObject({ type: 'neoforge', version: '26.1.2', memoryMb: 4096 })
  })

  it('choisir Paper : versions Paper, 2 Go', async () => {
    const w = await mountCreate()
    await w.get('input[name="type"][value="paper"]').setValue(true)
    await flushPromises()
    expect(w.findAll('select[name="version"] option').map((o) => o.text())).toEqual(['26.3'])
    expect((w.get('input[name="memory"]').element as HTMLInputElement).value).toBe('2')
  })

  it('envoie le planning de sauvegarde par défaut, résumé en une ligne', async () => {
    const w = await mountCreate({ 'POST /api/servers': () => [202, fixtureServers[0]!] })
    expect(w.get('[data-test="backup-summary"]').text()).toBe('Sauvegardes : chaque nuit à 4 h, 7 gardées')
    await fill(w)
    await w.get('form').trigger('submit')
    await flushPromises()
    expect(calls.find((c) => c.method === 'POST')!.body).toMatchObject({ backupSchedule: '0 4 * * *', backupKeep: 7 })
  })

  it('le planning se modifie à la création', async () => {
    const w = await mountCreate({ 'POST /api/servers': () => [202, fixtureServers[0]!] })
    await w.get('[data-test="backup-edit"]').trigger('click')
    await w.get('[data-value="off"]').trigger('click')
    expect(w.get('[data-test="backup-summary"]').text()).toBe('Sauvegardes : désactivées')
    await fill(w)
    await w.get('form').trigger('submit')
    await flushPromises()
    expect(calls.find((c) => c.method === 'POST')!.body).toMatchObject({ backupSchedule: '' })
  })

  it('options du monde : résumé, puis hardcore, graine et type envoyés', async () => {
    const w = await mountCreate({ 'POST /api/servers': () => [202, fixtureServers[0]!] })
    expect(w.get('[data-test="world-summary"]').text()).toBe('Monde : Normal, graine au hasard')
    expect(w.find('[data-field="hardcore"]').exists()).toBe(false)
    await w.get('[data-test="world-edit"]').trigger('click')
    expect(w.text()).toContain('Fixées à la création du monde')
    await w.get('[data-field="hardcore"] [role="switch"]').trigger('click')
    await w.get('[data-field="level-seed"] input').setValue(' 12345 ')
    await w.get('[data-field="level-type"] select').setValue('minecraft:flat')
    expect(w.get('[data-test="world-summary"]').text()).toBe('Monde : Plat, hardcore, graine 12345')
    await fill(w)
    await w.get('form').trigger('submit')
    await flushPromises()
    expect(calls.find((c) => c.method === 'POST')!.body).toMatchObject({
      world: { hardcore: 'true', 'level-seed': '12345', 'level-type': 'minecraft:flat' },
    })
  })

  it('une option du monde refusée : le bloc s’ouvre, l’erreur est sous le champ', async () => {
    const w = await mountCreate({ 'POST /api/servers': () => [422, { error: { code: 'config.not_allowed', field: 'world.level-type' } }] })
    await fill(w)
    await w.get('form').trigger('submit')
    await flushPromises()
    expect(w.get('[data-field="level-type"]').text()).toContain('Valeur non autorisée.')
  })
})

describe('CreateServerView — modpack', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    i18n.global.locale.value = 'fr'
  })
  afterEach(() => {
    mounted?.unmount()
    vi.unstubAllGlobals()
  })

  const preview = {
    projectSlug: 'cobblemon', projectTitle: 'Cobblemon', versionId: 'Xy12', versionNumber: '1.6.1', mcVersion: '1.21.1', loader: 'fabric',
  }

  it('Modrinth : aperçu du pack, pas de version de Minecraft, 6 Go, corps POST', async () => {
    const w = await mountCreate({
      'GET /api/modpacks/preview': () => [200, preview],
      'POST /api/servers': () => [202, { ...fixtureServers[0], id: 'cobble' }],
    })
    await w.get('input[name="start"][value="modpack"]').setValue(true)
    await flushPromises()
    expect(w.find('select[name="version"]').exists()).toBe(false)
    // The pack brings its loader: no server type to pick.
    expect(w.find('input[name="type"]').exists()).toBe(false)
    expect((w.get('input[name="memory"]').element as HTMLInputElement).value).toBe('6')
    await w.get('input[name="pack-ref"]').setValue('https://modrinth.com/modpack/cobblemon')
    await w.get('input[name="pack-ref"]').trigger('change')
    await flushPromises()
    expect(calls.some((c) => c.path.startsWith('/api/modpacks/preview?source=modrinth&ref=https%3A%2F%2Fmodrinth.com'))).toBe(true)
    expect(w.get('[data-test="pack-preview"]').text()).toBe('Cobblemon 1.6.1 · Minecraft 1.21.1 · Fabric')
    await fill(w)
    await w.get('form').trigger('submit')
    await flushPromises()
    const post = calls.find((c) => c.method === 'POST' && c.path === '/api/servers')
    expect(post?.body).toMatchObject({ type: 'modpack', memoryMb: 6144, pack: { source: 'modrinth', ref: 'https://modrinth.com/modpack/cobblemon' } })
  })

  it('CurseForge : version de Minecraft obligatoire, erreur sous le champ', async () => {
    const w = await mountCreate({
      'POST /api/servers': () => [422, { error: { code: 'version_unknown', field: 'pack.mcVersion' } }],
    })
    await w.get('input[name="start"][value="modpack"]').setValue(true)
    await w.get('input[name="pack-source"][value="curseforge"]').setValue(true)
    await flushPromises()
    await fill(w)
    await w.get('input[name="pack-ref"]').setValue('all-the-mods-9')
    expect(w.get('[data-test="create-submit"]').attributes('disabled')).toBeDefined()
    await w.get('select[name="pack-mcversion"]').setValue('26.2')
    await w.get('form').trigger('submit')
    await flushPromises()
    const post = calls.find((c) => c.method === 'POST' && c.path === '/api/servers')
    expect(post?.body).toMatchObject({ type: 'modpack', pack: { source: 'curseforge', ref: 'all-the-mods-9', mcVersion: '26.2' } })
    expect(w.get('[data-test="error-pack-mcVersion"]').text()).toMatch(/version/i)
    expect(calls.some((c) => c.path.startsWith('/api/modpacks/preview'))).toBe(false)
  })

  it('revenir à « Serveur vide » rend les types et la version', async () => {
    const w = await mountCreate()
    expect(w.findAll('input[name="type"]').map((i) => (i.element as HTMLInputElement).value)).toEqual(['vanilla', 'paper', 'fabric', 'neoforge'])
    await w.get('input[name="start"][value="modpack"]').setValue(true)
    await flushPromises()
    await w.get('input[name="start"][value="empty"]').setValue(true)
    await flushPromises()
    expect(w.find('input[name="pack-ref"]').exists()).toBe(false)
    expect((w.get('select[name="version"]').element as HTMLSelectElement).value).toBe('26.3')
  })

  it('envoie un fichier .mrpack puis le cite dans la création', async () => {
    const w = await mountCreate({
      'POST /api/servers/packfile': () => [201, { token: 'a'.repeat(32) + '.mrpack' }],
      'POST /api/servers': () => [202, { ...fixtureServers[0], id: 'cobble' }],
    })
    await w.get('input[name="start"][value="modpack"]').setValue(true)
    await flushPromises()
    const input = w.get('input[name="pack-file"]')
    Object.defineProperty(input.element, 'files', { value: [new File(['PK'], 'pack.mrpack')] })
    await input.trigger('change')
    await flushPromises()
    expect(w.get('[data-test="pack-file-name"]').text()).toContain('pack.mrpack')
    await fill(w)
    await w.get('form').trigger('submit')
    await flushPromises()
    const post = calls.find((c) => c.method === 'POST' && c.path === '/api/servers')
    expect(post?.body).toMatchObject({ pack: { source: 'modrinth', upload: 'a'.repeat(32) + '.mrpack' } })
  })
})
