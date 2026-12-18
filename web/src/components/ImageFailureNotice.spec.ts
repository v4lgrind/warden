import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { createMemoryHistory, createRouter } from 'vue-router'
import { i18n } from '@/i18n'
import { routes } from '@/router'
import { mockApi, type Handler } from '@/test/mockApi'
import { fixtureServers } from '@/test/fixtures/servers'
import type { ServerSummary } from '@/domain/server'
import ImageFailureNotice from './ImageFailureNotice.vue'

const base: ServerSummary = { ...fixtureServers.find((s) => s.id === 'test-fabric')!, state: 'crashed', mcVersion: '26.4' }
const mods = {
  entries: [
    { id: 4, source: 'modrinth', ref: 'sodium', label: 'Sodium', pageUrl: '', fixed: false, enabled: true, addedAt: '2026-12-04T09:00:00Z' },
    { id: 5, source: 'modrinth', ref: 'phosphr', label: '', pageUrl: '', fixed: false, enabled: true, addedAt: '2026-12-04T09:00:00Z' },
  ],
  installed: [], pending: 0, lastStart: null, folder: 'mods',
}

async function notice(server: ServerSummary, extra: Record<string, Handler> = {}) {
  const api = mockApi({
    'GET /api/servers': () => [200, fixtureServers],
    'GET /api/servers/test-fabric/mods': () => [200, mods],
    'POST /api/servers/test-fabric/start': () => [202, base],
    ...extra,
  })
  const router = createRouter({ history: createMemoryHistory(), routes })
  const w = mount(ImageFailureNotice, { props: { server }, global: { plugins: [i18n, router] } })
  await flushPromises()
  return { w, calls: api.calls }
}

describe('ImageFailureNotice', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    i18n.global.locale.value = 'fr'
  })
  afterEach(() => vi.unstubAllGlobals())

  it('download_failed : la phrase dépend du modpack, sans lien vers le fichier refusé', async () => {
    const failure = {
      code: 'download_failed',
      subject: 'Subtle Effects',
      files: [{ mod: 'Subtle Effects', file: 'SubtleEffects-1.15.3.jar', url: 'https://edge.forgecdn.net/files/x/SubtleEffects-1.15.3.jar' }],
    }
    const pack = { source: 'curseforge', ref: 'homestead-cozy', name: 'Homestead', versionLabel: '1.2.0', loader: 'fabric', pageUrl: '' }
    const inPack = (await notice({ ...base, imageFailure: failure, pack })).w
    expect(inPack.text()).toContain('Le site de téléchargement a refusé Subtle Effects. Dans l’onglet Mods, importe son fichier ou exclus-le du pack.')
    expect(inPack.get('[data-test="manual-file"]').find('a').exists()).toBe(false)
    const alone = (await notice({ ...base, imageFailure: failure })).w
    expect(alone.text()).toContain('Le site de téléchargement a refusé Subtle Effects. Retire-le, ou prends-le sur Modrinth.')
  })

  it('après une mise à jour de mods : « Annuler la mise à jour des mods »', async () => {
    const server = {
      ...base,
      imageFailure: { code: 'no_compatible_version', subject: 'Sodium' },
      versionChange: { kind: 'mods' as const, from: '', to: '', at: '2026-12-04T14:02:00Z' },
    }
    const { w } = await notice(server)
    expect(w.get('[data-test="image-rollback"]').text()).toBe('Annuler la mise à jour des mods')
  })

  it('no_compatible_version : la phrase, « Revenir à » et « Retirer »', async () => {
    const server = {
      ...base,
      imageFailure: { code: 'no_compatible_version', subject: 'Sodium' },
      versionChange: { from: '26.3', to: '26.4', at: '2026-12-04T14:02:00Z' },
    }
    const { w, calls } = await notice(server, {
      'DELETE /api/servers/test-fabric/mods/entries/4': () => [204],
      'POST /api/servers/test-fabric/version/rollback': () => [202, base],
    })
    expect(w.get('[data-test="image-failure"]').text()).toContain('Sodium n’existe pas pour 26.4.')
    expect(w.get('[data-test="image-rollback"]').text()).toBe('Revenir à 26.3')
    expect(w.get('[data-test="image-remove"]').text()).toBe('Retirer Sodium')
    await w.get('[data-test="image-remove"]').trigger('click')
    await flushPromises()
    const after = calls.map((c) => `${c.method} ${c.path}`)
    expect(after).toContain('DELETE /api/servers/test-fabric/mods/entries/4')
    expect(after.indexOf('POST /api/servers/test-fabric/start')).toBeGreaterThan(after.indexOf('DELETE /api/servers/test-fabric/mods/entries/4'))
  })

  it('project_not_found : retrouve l’entrée par son identifiant', async () => {
    const { w } = await notice({ ...base, imageFailure: { code: 'project_not_found', subject: 'phosphr' } })
    expect(w.get('[data-test="image-failure"]').text()).toContain('Modrinth ne connaît pas « phosphr ».')
    expect(w.get('[data-test="image-remove"]').text()).toBe('Retirer phosphr')
    expect(w.find('[data-test="image-rollback"]').exists()).toBe(false)
  })

  it('missing_dependency : propose de chercher la dépendance dans l’onglet Mods', async () => {
    const { w, calls } = await notice({ ...base, imageFailure: { code: 'missing_dependency', subject: 'Enchancement', needs: 'enchdesc' } })
    expect(w.get('[data-test="image-failure"]').text()).toContain('Enchancement a besoin de enchdesc, qui manque.')
    const button = w.get('[data-test="image-search-needed"]')
    expect(button.text()).toBe('Chercher enchdesc')
    await button.trigger('click')
    await flushPromises()
    expect(w.vm.$router.currentRoute.value.fullPath).toBe('/servers/test-fabric/mods?q=enchdesc')
    expect(calls.some((c) => c.method === 'POST')).toBe(false)
  })

  it('speaks English', async () => {
    i18n.global.locale.value = 'en'
    const { w } = await notice({ ...base, imageFailure: { code: 'no_compatible_version', subject: 'Sodium' } })
    expect(w.get('[data-test="image-failure"]').text()).toContain('Sodium does not exist for 26.4.')
  })

  it('setup_failed : arrêt avant Minecraft, sans mod nommé', async () => {
    const { w } = await notice({ ...base, imageFailure: { code: 'setup_failed', subject: '' } })
    const text = w.get('[data-test="image-failure"]').text()
    expect(text).toContain('L’image Docker n’a pas pu préparer le serveur')
    expect(text).toContain('Le conteneur s’est arrêté avant de lancer Minecraft : les logs disent pourquoi.')
    expect(w.find('[data-test="image-remove"]').exists()).toBe(false)
  })

  it('manual_download_needed : chaque fichier avec son lien, et où le déposer', async () => {
    const files = [
      { mod: 'Toast Manager', file: 'ToastManager-1.18.2-1.0.1.jar', url: 'https://www.curseforge.com/minecraft/mc-mods/toast-manager/download/3743216' },
      { mod: 'Display Case', file: 'displaycase-1.0.6.jar', url: 'https://www.curseforge.com/minecraft/mc-mods/display-case/download/3709814' },
    ]
    const pack = { source: 'curseforge', ref: 'all-of-fabric-5', name: 'All of Fabric 5', versionLabel: '', loader: 'fabric', pageUrl: '' }
    const { w } = await notice({ ...base, pack, imageFailure: { code: 'manual_download_needed', subject: 'Toast Manager', files } })
    const text = w.get('[data-test="image-failure"]').text()
    expect(text).toContain('Les auteurs de ces mods interdisent leur téléchargement automatique')
    expect(text).toContain('servers/test-fabric/downloads')
    const links = w.findAll('[data-test="manual-file"] a')
    expect(links.map((a) => a.attributes('href'))).toEqual(files.map((f) => f.url))
    expect(links[0]!.attributes('target')).toBe('_blank')
    expect(links[0]!.attributes('rel')).toContain('noopener')
    expect(w.findAll('[data-test="manual-file"]')[1]!.text()).toContain('Display Case')
    expect(w.findAll('[data-test="manual-file"]')[1]!.text()).toContain('displaycase-1.0.6.jar')
  })

  it('manual_download_needed hors modpack : propose de retirer le mod', async () => {
    const files = [{ mod: 'Sodium', file: 'sodium.jar', url: 'https://www.curseforge.com/minecraft/mc-mods/sodium' }]
    const { w } = await notice({ ...base, pack: null, imageFailure: { code: 'manual_download_needed', subject: 'Sodium', files } })
    expect(w.get('[data-test="image-failure"]').text()).toContain('Retire-le, ou prends-le sur Modrinth.')
    expect(w.get('[data-test="image-remove"]').text()).toBe('Retirer Sodium')
  })

  it('« Revenir à » demande confirmation, puis revient', async () => {
    const server = {
      ...base,
      imageFailure: { code: 'no_compatible_version', subject: 'Sodium' },
      versionChange: { from: '26.3', to: '26.4', at: '2026-12-04T14:02:00Z' },
    }
    const { w, calls } = await notice(server, { 'POST /api/servers/test-fabric/version/rollback': () => [202, base] })
    await w.get('[data-test="image-rollback"]').trigger('click')
    await flushPromises()
    expect(calls.some((c) => c.path.endsWith('/version/rollback'))).toBe(false)
    expect(w.get('[data-test="image-rollback-confirm"]').text()).toContain('Revenir à 26.3 ? Tout ce qui a été joué depuis le')
    await w.get('[data-test="confirm-ok"]').trigger('click')
    await flushPromises()
    expect(calls.map((c) => `${c.method} ${c.path}`)).toContain('POST /api/servers/test-fabric/version/rollback')
  })

  it('un échec arrivé page ouverte propose aussi « Retirer »', async () => {
    const { w } = await notice({ ...base })
    await w.setProps({ server: { ...base, imageFailure: { code: 'no_compatible_version', subject: 'Sodium' } } })
    await flushPromises()
    expect(w.get('[data-test="image-remove"]').text()).toBe('Retirer Sodium')
  })
})
