import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { i18n } from '@/i18n'
import { mockApi, type Handler } from '@/test/mockApi'
import { fixtureServers } from '@/test/fixtures/servers'
import type { ServerSummary } from '@/domain/server'
import VersionPanel from './VersionPanel.vue'

const fabric: ServerSummary = { ...fixtureServers.find((s) => s.id === 'test-fabric')! }
const versions = {
  'GET /api/versions?type=fabric': (): [number, unknown] => [
    200,
    { latest: '26.3', versions: [{ id: '26.3', type: 'release' }, { id: '1.21.10', type: 'release' }, { id: '1.20.4', type: 'release' }] },
  ],
  'GET /api/servers': (): [number, unknown] => [200, fixtureServers],
}

function panel(server: ServerSummary, extra: Record<string, Handler> = {}) {
  const api = mockApi({ ...versions, ...extra })
  const w = mount(VersionPanel, { props: { server }, global: { plugins: [i18n] }, attachTo: document.body })
  return { w, calls: api.calls }
}

describe('VersionPanel', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    i18n.global.locale.value = 'fr'
  })
  afterEach(() => vi.unstubAllGlobals())

  it('en étapes : choix, aperçu d’une descente, confirmation → POST', async () => {
    const { w, calls } = panel(fabric, {
      'POST /api/servers/test-fabric/version/preview': () => [
        200,
        { from: '1.21.10', to: '1.20.4', downgrade: true, mods: [{ name: 'Lithium', entryId: 1, from: '0.15.0', to: '', status: 'locked' }, { name: 'handmade.jar', file: 'handmade.jar', from: '', to: '', status: 'unchecked' }], unreachable: [] },
      ],
      'POST /api/servers/test-fabric/version': () => [202, fabric],
    })
    expect(w.get('[data-test="version-line"]').text()).toBe('Version : 1.21.10')
    await w.get('[data-test="version-change"]').trigger('click')
    await flushPromises()
    expect(w.findAll('select[name="target-version"] option').map((o) => o.text())).toEqual(['26.3', '1.20.4'])
    await w.get('select[name="target-version"]').setValue('1.20.4')
    await w.get('[data-test="version-preview"]').trigger('click')
    await flushPromises()
    expect(calls.find((c) => c.path.endsWith('/version/preview'))?.body).toEqual({ mcVersion: '1.20.4' })
    const text = w.get('[data-test="version-summary"]').text()
    expect(text).toContain('sauvegarde')
    const mods = w.get('[data-test="version-mods"]').text()
    expect(mods).toContain('Lithium : reste en 0.15.0 (verrouillé)')
    expect(mods).toContain('handmade.jar (ajouté à la main) : non vérifiable')
    expect(w.get('[data-test="version-downgrade"]').text()).toContain('plus ancienne')
    expect(w.find('[data-test="version-rollback-instead"]').exists()).toBe(false)
    await w.get('[data-test="version-confirm"]').trigger('click')
    await flushPromises()
    expect(calls.find((c) => c.method === 'POST' && c.path === '/api/servers/test-fabric/version')?.body).toEqual({ mcVersion: '1.20.4' })
    expect(w.find('[data-test="version-summary"]').exists()).toBe(false)
  })

  it('une descente vers la version d’avant propose « Revenir à »', async () => {
    const { w } = panel(fabric, {
      'POST /api/servers/test-fabric/version/preview': () => [
        200,
        { from: '1.21.10', to: '1.20.4', downgrade: true, mods: [], unreachable: [], rollbackTo: '1.20.4' },
      ],
    })
    await w.get('[data-test="version-change"]').trigger('click')
    await flushPromises()
    await w.get('select[name="target-version"]').setValue('1.20.4')
    await w.get('[data-test="version-preview"]').trigger('click')
    await flushPromises()
    expect(w.get('[data-test="version-rollback-instead"]').text()).toBe('Revenir à 1.20.4')
  })

  it('« Revenir à » avec confirmation dans la ligne → POST rollback', async () => {
    const server = { ...fabric, versionChange: { from: '1.20.4', to: '1.21.10', at: '2026-12-04T14:02:00Z' } }
    const { w, calls } = panel(server, { 'POST /api/servers/test-fabric/version/rollback': () => [202, fabric] })
    await w.get('[data-test="version-rollback"]').trigger('click')
    const confirm = w.get('[data-test="version-rollback-confirm"]')
    expect(confirm.text()).toContain('Tout ce qui a été joué depuis le')
    expect(confirm.text()).toContain('sera perdu')
    await confirm.get('[data-test="confirm-ok"]').trigger('click')
    await flushPromises()
    expect(calls.some((c) => c.method === 'POST' && c.path === '/api/servers/test-fabric/version/rollback')).toBe(true)
  })

  it('après une mise à jour de mods : « Annuler la mise à jour des mods »', async () => {
    const server = { ...fabric, versionChange: { kind: 'mods' as const, from: '', to: '', at: '2026-12-04T14:02:00Z' } }
    const { w } = panel(server)
    expect(w.get('[data-test="version-rollback"]').text()).toBe('Annuler la mise à jour des mods')
    await w.get('[data-test="version-rollback"]').trigger('click')
    const confirm = w.get('[data-test="version-rollback-confirm"]')
    expect(confirm.text()).toContain('Annuler la mise à jour des mods ? Tout ce qui a été joué depuis le')
    expect(confirm.get('[data-test="confirm-ok"]').text()).toBe('Annuler la mise à jour des mods')
  })

  it('modpack : les versions du pack en liste, sans celle qui tourne', async () => {
    const server = {
      ...fabric,
      type: 'modpack' as const,
      pack: { source: 'modrinth', ref: 'cobblemon', name: 'Cobblemon', versionLabel: '1.6.1', loader: 'fabric', pageUrl: '' },
    }
    const { w, calls } = panel(server, {
      'GET /api/modpacks/versions': () => [200, [
        { id: 'v3', label: '1.7-beta', mcVersion: '26.3', loader: 'fabric', type: 'beta' },
        { id: 'v2', label: '1.6.2', mcVersion: '1.21.1', loader: 'fabric', type: 'release' },
        { id: 'v1', label: '1.6.1', mcVersion: '1.21.1', loader: 'fabric', type: 'release' },
      ]],
      'POST /api/servers/test-fabric/version/preview': () => [200, { from: '1.6.1', to: '1.6.2', downgrade: false, mods: [], unreachable: [] }],
    })
    expect(w.get('[data-test="version-line"]').text()).toBe('Modpack : Cobblemon 1.6.1')
    await w.get('[data-test="version-change"]').trigger('click')
    await flushPromises()
    expect(calls.some((c) => c.path === '/api/modpacks/versions?source=modrinth&ref=cobblemon')).toBe(true)
    const select = w.get('select[name="target-pack-version"]')
    expect(select.findAll('option').map((o) => o.text())).toEqual(['1.7-beta · Minecraft 26.3 · bêta', '1.6.2 · Minecraft 1.21.1'])
    expect((select.element as HTMLSelectElement).value).toBe('v2')
    await w.get('[data-test="version-preview"]').trigger('click')
    await flushPromises()
    expect(calls.find((c) => c.path.endsWith('/version/preview'))?.body).toEqual({ packVersion: 'v2', mcVersion: '1.21.1' })
    expect(w.find('[data-test="version-downgrade"]').exists()).toBe(false)
  })

  it('modpack CurseForge : un fichier qui porte déjà le nom du pack ne le répète pas', () => {
    const pack = { source: 'curseforge', ref: 'atm10', name: 'All the Mods 10', versionLabel: 'All the Mods 10-4.1', loader: '', pageUrl: '' }
    const { w } = panel({ ...fabric, type: 'modpack', pack })
    expect(w.get('[data-test="version-line"]').text()).toBe('Modpack : All the Mods 10-4.1')
  })

  it('modpack CurseForge sans clé : la version du pack et sa version de Minecraft à la main', async () => {
    const server = {
      ...fabric,
      type: 'modpack' as const,
      mcVersion: '1.21.10',
      pack: { source: 'curseforge', ref: 'atm10', name: 'All the Mods 10', versionLabel: '5120', loader: 'neoforge', pageUrl: '' },
    }
    const { w, calls } = panel(server, {
      'GET /api/modpacks/versions': () => [409, { error: { code: 'curseforge_key_missing' } }],
      'GET /api/versions': () => [200, { latest: '26.3', versions: [{ id: '26.3', type: 'release' }, { id: '1.21.10', type: 'release' }] }],
      'POST /api/servers/test-fabric/version/preview': () => [200, { from: '5120', to: '5200', downgrade: false, mods: [], unreachable: [] }],
    })
    await w.get('[data-test="version-change"]').trigger('click')
    await flushPromises()
    const mc = w.get('select[name="target-pack-mcversion"]')
    expect((mc.element as HTMLSelectElement).value).toBe('1.21.10')
    expect(w.get('[data-test="version-preview"]').attributes('disabled')).toBeDefined()
    await w.get('input[name="target-pack-version"]').setValue('5200')
    await mc.setValue('26.3')
    await w.get('[data-test="version-preview"]').trigger('click')
    await flushPromises()
    expect(calls.find((c) => c.path.endsWith('/version/preview'))?.body).toEqual({ packVersion: '5200', mcVersion: '26.3' })
  })

  it('speaks English', async () => {
    i18n.global.locale.value = 'en'
    const { w } = panel(fabric)
    expect(w.get('[data-test="version-line"]').text()).toBe('Version: 1.21.10')
  })

  it('une ligne par mod avec son statut, et le bouton dit combien seront désactivés', async () => {
    const mods = [
      { name: 'Sodium', entryId: 1, from: '0.9.1', to: '0.9.4', status: 'follows' },
      { name: 'Only 26.2', entryId: 2, from: '1.0', to: '', status: 'none' },
      { name: 'Lithium', entryId: 3, from: '0.15.0', to: '', status: 'locked' },
      { name: 'mystery.jar', file: 'mystery.jar', from: '', to: '', status: 'unchecked' },
      { name: 'Chunky', file: 'Chunky-1.5.66.jar', from: '1.5.66', to: '1.5.120', status: 'follows' },
      { name: 'Jei', entryId: 4, from: '19.1', to: '', status: 'unreachable' },
      { name: 'spark', entryId: 5, from: '1.10.187', to: '', status: 'locked_risky' },
    ]
    const { w } = panel(fabric, {
      'POST /api/servers/test-fabric/version/preview': () => [200, { from: '1.21.10', to: '26.3', downgrade: false, mods, unreachable: ['curseforge'] }],
    })
    await w.get('[data-test="version-change"]').trigger('click')
    await flushPromises()
    await w.get('select[name="target-version"]').setValue('26.3')
    await w.get('[data-test="version-preview"]').trigger('click')
    await flushPromises()
    const lines = w.findAll('[data-test="compat-line"]').map((l) => l.text())
    expect(lines).toEqual([
      'Sodium : passera en 0.9.4',
      'Only 26.2 : pas de version compatible, sera désactivé',
      'Lithium : reste en 0.15.0 (verrouillé)',
      'mystery.jar (ajouté à la main) : non vérifiable',
      'Chunky (ajouté à la main) : existe en 1.5.120, à changer toi-même',
      'Jei : site injoignable, garde sa version',
      'spark : reste en 1.10.187 (verrouillé), mais cette version n’est pas prévue pour 26.3 : le serveur risque de planter',
    ])
    expect(w.findAll('[data-test="compat-line"]').at(6)?.classes()).toContain('is-locked_risky')
    expect(w.get('[data-test="compat-unreachable"]').text()).toContain('CurseForge')
    expect(w.get('[data-test="version-confirm"]').text()).toBe('Passer en 26.3 et désactiver 1 mod')
  })

  it('sans mod désactivé, le bouton reste simple', async () => {
    const { w } = panel(fabric, {
      'POST /api/servers/test-fabric/version/preview': () => [
        200,
        { from: '1.21.10', to: '26.3', downgrade: false, mods: [{ name: 'Sodium', entryId: 1, from: '0.9.1', to: '0.9.4', status: 'follows' }], unreachable: [] },
      ],
    })
    await w.get('[data-test="version-change"]').trigger('click')
    await flushPromises()
    await w.get('select[name="target-version"]').setValue('26.3')
    await w.get('[data-test="version-preview"]').trigger('click')
    await flushPromises()
    expect(w.get('[data-test="version-confirm"]').text()).toBe('Passer en 26.3')
    expect(w.find('[data-test="compat-unreachable"]').exists()).toBe(false)
  })
})
