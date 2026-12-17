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

  const hit = (o: object) => ({
    source: 'modrinth', slug: 'cobblemon', projectId: 'P1', title: 'Cobblemon', author: 'CobbledStudios', description: 'Des Pokémon.',
    iconUrl: '', downloads: 11690784, serverSide: 'required', distributable: true, added: false, ...o,
  })
  const packVersions = [
    { id: 'vBeta', label: '1.7.0-beta', mcVersion: '26.3', loader: 'fabric', type: 'beta' },
    { id: 'Xy12', label: '1.6.1', mcVersion: '1.21.1', loader: 'fabric', type: 'release' },
    { id: 'Xy11', label: '1.6.0', mcVersion: '1.21.1', loader: 'fabric', type: 'release' },
  ]
  const found = (hits: object[], version = ''): Handler => () => [200, { hits, version }]
  const withKey: Record<string, Handler> = {
    'GET /api/servers/defaults': () => [200, { ...(versions['GET /api/servers/defaults']()[1] as object), cfKey: true }],
  }

  async function mountPack(extra: Record<string, Handler> = {}) {
    const w = await mountCreate({
      'GET /api/modpacks/search': found([hit({})]),
      'GET /api/modpacks/versions': () => [200, packVersions],
      'POST /api/servers': () => [202, { ...fixtureServers[0], id: 'cobble' }],
      ...extra,
    })
    await w.get('input[name="start"][value="modpack"]').setValue(true)
    await flushPromises()
    return w
  }
  async function lookFor(w: VueWrapper, text: string) {
    await w.get('input[name="pack-search"]').setValue(text)
    await w.get('input[name="pack-search"]').trigger('change')
    await flushPromises()
  }
  const blocked = (w: VueWrapper) => w.get('[data-test="create-submit"]').attributes('disabled') !== undefined
  const posted = () => calls.find((c) => c.method === 'POST' && c.path === '/api/servers')?.body

  it('Modrinth : chercher, choisir, prendre la dernière version stable, créer', async () => {
    const w = await mountPack()
    expect(w.find('select[name="version"]').exists()).toBe(false)
    // The pack brings its loader: no server type to pick.
    expect(w.find('input[name="type"]').exists()).toBe(false)
    expect((w.get('input[name="memory"]').element as HTMLInputElement).value).toBe('6')
    await fill(w)
    expect(blocked(w)).toBe(true)
    expect(w.get('[data-test="create-why"]').text()).toBe('Choisis d’abord un modpack.')

    await lookFor(w, 'cobblemon')
    expect(calls.some((c) => c.path === '/api/modpacks/search?source=modrinth&q=cobblemon')).toBe(true)
    expect(w.get('[data-test="pack-hit"]').text()).toContain('Cobblemon')
    expect(w.get('[data-test="pack-hit"]').text()).toContain('par CobbledStudios')
    expect(blocked(w)).toBe(true)
    await w.get('[data-test="pack-pick"]').trigger('click')
    await flushPromises()

    expect(w.get('[data-test="pack-chosen"]').text()).toContain('Cobblemon')
    const select = w.get('select[name="pack-version"]')
    expect(select.findAll('option').map((o) => o.text())).toEqual([
      '1.7.0-beta · Minecraft 26.3 · bêta', '1.6.1 · Minecraft 1.21.1', '1.6.0 · Minecraft 1.21.1',
    ])
    expect((select.element as HTMLSelectElement).value).toBe('Xy12')
    expect((w.get('input[name="name"]').element as HTMLInputElement).value).toBe('Survie')
    expect(blocked(w)).toBe(false)
    await w.get('form').trigger('submit')
    await flushPromises()
    expect(posted()).toMatchObject({ type: 'modpack', memoryMb: 6144, pack: { source: 'modrinth', ref: 'cobblemon', version: 'Xy12' } })
  })

  it('un lien collé change de site et garde la version qu’il nomme', async () => {
    const w = await mountPack({
      ...withKey,
      'GET /api/modpacks/search': found([hit({ source: 'curseforge', slug: 'atm10', title: 'All the Mods 10' })], 'Xy11'),
    })
    await lookFor(w, 'https://www.curseforge.com/minecraft/modpacks/atm10/files/11')
    expect((w.get('input[name="pack-source"][value="curseforge"]').element as HTMLInputElement).checked).toBe(true)
    expect(w.findAll('[data-test="pack-hit"]')).toHaveLength(1)
    await w.get('[data-test="pack-pick"]').trigger('click')
    await flushPromises()
    expect(calls.some((c) => c.path === '/api/modpacks/versions?source=curseforge&ref=atm10&version=Xy11')).toBe(true)
    expect((w.get('select[name="pack-version"]').element as HTMLSelectElement).value).toBe('Xy11')
  })

  it('dit quand le pack n’existe pas, et quand le site ne répond pas (Réessayer)', async () => {
    let answer: [number, unknown] = [422, { error: { code: 'pack_not_found', field: 'ref' } }]
    const w = await mountPack({ 'GET /api/modpacks/search': () => answer })
    await lookFor(w, 'https://modrinth.com/modpack/coblemon')
    expect(w.get('[data-test="error-pack-ref"]').text()).toContain('Aucun modpack à cette adresse')
    answer = [200, { hits: [], version: '' }]
    await lookFor(w, 'zzz')
    expect(w.get('[data-test="pack-none"]').text()).toContain('zzz')
    answer = [502, { error: { code: 'modrinth_unavailable' } }]
    await lookFor(w, 'cobblemon')
    expect(w.get('[data-test="error-pack-ref"]').text()).toContain('Modrinth ne répond pas')
    answer = [200, { hits: [hit({})], version: '' }]
    await w.get('[data-test="pack-retry"]').trigger('click')
    await flushPromises()
    expect(w.findAll('[data-test="pack-hit"]')).toHaveLength(1)
  })

  it('une réponse en retard n’écrase pas la recherche suivante', async () => {
    const w = await mountPack()
    const late: ((r: Response) => void)[] = []
    const real = globalThis.fetch
    vi.stubGlobal('fetch', (path: string, init?: RequestInit) =>
      path.includes('/modpacks/search') ? new Promise<Response>((done) => late.push(done)) : real(path, init))
    await lookFor(w, 'old')
    await lookFor(w, 'new')
    const answer = (title: string) => new Response(JSON.stringify({ hits: [hit({ title })], version: '' }), { headers: { 'Content-Type': 'application/json' } })
    late[1]!(answer('New'))
    await flushPromises()
    late[0]!(answer('Old'))
    await flushPromises()
    expect(w.get('[data-test="pack-hit"]').text()).toContain('New')
  })

  it('changer de site pendant une recherche : la réponse en retard ne ramène pas l’ancien', async () => {
    const w = await mountPack()
    let answer: (r: Response) => void = () => {}
    const real = globalThis.fetch
    vi.stubGlobal('fetch', (path: string, init?: RequestInit) =>
      path.includes('/modpacks/search') ? new Promise<Response>((done) => (answer = done)) : real(path, init))
    await lookFor(w, 'cobblemon')
    await w.get('input[name="pack-source"][value="curseforge"]').setValue(true)
    answer(new Response(JSON.stringify({ hits: [hit({})], version: '' }), { headers: { 'Content-Type': 'application/json' } }))
    await flushPromises()
    expect(w.find('[data-test="pack-no-key"]').exists()).toBe(true)
  })

  it('montre quatre résultats, puis les autres', async () => {
    const hits = Array.from({ length: 6 }, (_, i) => hit({ slug: `p${i}`, projectId: `P${i}` }))
    const w = await mountPack({ 'GET /api/modpacks/search': found(hits) })
    await lookFor(w, 'cobblemon')
    expect(w.findAll('[data-test="pack-hit"]')).toHaveLength(4)
    await w.get('[data-test="pack-more"]').trigger('click')
    expect(w.findAll('[data-test="pack-hit"]')).toHaveLength(6)
  })

  it('« client seulement » : averti, mais créable', async () => {
    const w = await mountPack({ 'GET /api/modpacks/search': found([hit({ serverSide: 'unsupported' })]) })
    await fill(w)
    await lookFor(w, 'better mc')
    expect(w.get('[data-test="pack-hit"]').text()).toContain('pas pour un serveur')
    await w.get('[data-test="pack-pick"]').trigger('click')
    await flushPromises()
    expect(w.get('[data-test="pack-chosen"]').text()).toContain('Il risque de ne pas démarrer')
    expect(blocked(w)).toBe(false)
  })

  it('téléchargement interdit : le zip est obligatoire', async () => {
    const token = 'b'.repeat(32) + '.zip'
    const w = await mountPack({
      ...withKey,
      'GET /api/modpacks/search': found([hit({ source: 'curseforge', slug: 'closed', distributable: false })]),
      'POST /api/servers/packfile': () => [201, { token }],
    })
    await w.get('input[name="pack-source"][value="curseforge"]').setValue(true)
    await fill(w)
    await lookFor(w, 'closed')
    await w.get('[data-test="pack-pick"]').trigger('click')
    await flushPromises()
    expect(blocked(w)).toBe(true)
    expect(w.get('[data-test="create-why"]').text()).toBe('Envoie d’abord le zip du modpack.')
    const input = w.get('input[name="pack-file"]')
    Object.defineProperty(input.element, 'files', { value: [new File(['PK'], 'closed.zip')] })
    await input.trigger('change')
    await flushPromises()
    expect(blocked(w)).toBe(false)
    await w.get('form').trigger('submit')
    await flushPromises()
    expect(posted()).toMatchObject({ pack: { source: 'curseforge', ref: 'closed', version: 'Xy12', mcVersion: '1.21.1', upload: token } })
  })

  it('6 Go même si « modpack » est choisi avant la fin du chargement', async () => {
    let release = () => {}
    const held = new Promise<void>((done) => (release = done))
    ;({ calls } = mockApi(versions))
    const real = globalThis.fetch
    vi.stubGlobal('fetch', async (path: string, init?: RequestInit) => {
      if (path === '/api/servers/defaults') await held
      return real(path, init)
    })
    const router = createRouter({ history: createMemoryHistory(), routes })
    await router.push('/servers/new')
    const w = (mounted = mount(App, { global: { plugins: [i18n, router] }, attachTo: document.body }))
    await flushPromises()
    await w.get('input[name="start"][value="modpack"]').setValue(true)
    release()
    await flushPromises()
    expect((w.get('input[name="memory"]').element as HTMLInputElement).value).toBe('6')
  })

  it('« Changer » oublie le pack et le fichier envoyé', async () => {
    const w = await mountPack()
    await fill(w)
    await lookFor(w, 'cobblemon')
    await w.get('[data-test="pack-pick"]').trigger('click')
    await flushPromises()
    await w.get('[data-test="pack-change"]').trigger('click')
    expect((w.get('input[name="pack-search"]').element as HTMLInputElement).value).toBe('cobblemon')
    expect(blocked(w)).toBe(true)
  })

  it('CurseForge sans clé : lien et version de Minecraft à la main, erreur sous le champ', async () => {
    const w = await mountPack({
      'POST /api/servers': () => [422, { error: { code: 'version_unknown', field: 'pack.mcVersion' } }],
    })
    await w.get('input[name="pack-source"][value="curseforge"]').setValue(true)
    await flushPromises()
    expect(w.get('[data-test="pack-no-key"]').text()).toContain('ajoute une clé CurseForge')
    await fill(w)
    await w.get('input[name="pack-ref"]').setValue('all-the-mods-9')
    expect(blocked(w)).toBe(true)
    await w.get('select[name="pack-mcversion"]').setValue('26.2')
    await w.get('form').trigger('submit')
    await flushPromises()
    expect(posted()).toMatchObject({ type: 'modpack', pack: { source: 'curseforge', ref: 'all-the-mods-9', mcVersion: '26.2' } })
    expect(w.get('[data-test="error-pack-mcVersion"]').text()).toMatch(/version/i)
    expect(calls.some((c) => c.path.startsWith('/api/modpacks/search'))).toBe(false)
  })

  it('un lien CurseForge collé sans clé passe dans le formulaire à la main', async () => {
    const w = await mountPack({ 'GET /api/modpacks/search': () => [409, { error: { code: 'curseforge_key_missing' } }] })
    await lookFor(w, 'https://www.curseforge.com/minecraft/modpacks/atm10')
    expect((w.get('input[name="pack-ref"]').element as HTMLInputElement).value).toBe('https://www.curseforge.com/minecraft/modpacks/atm10')
  })

  it('revenir à « Serveur vide » rend les types et la version', async () => {
    const w = await mountCreate()
    expect(w.findAll('input[name="type"]').map((i) => (i.element as HTMLInputElement).value)).toEqual(['vanilla', 'paper', 'fabric', 'neoforge'])
    await w.get('input[name="start"][value="modpack"]').setValue(true)
    await flushPromises()
    await w.get('input[name="start"][value="empty"]').setValue(true)
    await flushPromises()
    expect(w.find('input[name="pack-search"]').exists()).toBe(false)
    expect((w.get('select[name="version"]').element as HTMLSelectElement).value).toBe('26.3')
  })

  it('envoie un fichier .mrpack puis le cite dans la création', async () => {
    const w = await mountCreate({
      'POST /api/servers/packfile': () => [201, { token: 'a'.repeat(32) + '.mrpack' }],
      'POST /api/servers': () => [202, { ...fixtureServers[0], id: 'cobble' }],
    })
    await w.get('input[name="start"][value="modpack"]').setValue(true)
    await flushPromises()
    await w.get('[data-test="pack-own-file"]').trigger('click')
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
