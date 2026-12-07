import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { createMemoryHistory, createRouter } from 'vue-router'
import { i18n } from '@/i18n'
import { routes } from '@/router'
import { mockApi } from '@/test/mockApi'
import { fixtureServers } from '@/test/fixtures/servers'
import App from '@/App.vue'

let mounted: VueWrapper | undefined
let calls: ReturnType<typeof mockApi>['calls']

const events = {
  items: [
    { id: 30, at: '2026-12-03T14:05:00Z', kind: 'crash', server: 'survie', details: { cause: 'oom', attempt: 1 } },
    { id: 29, at: '2026-12-03T04:00:00Z', kind: 'backup_done', server: 'survie', details: { kind: 'auto', sizeBytes: 55875291 } },
    { id: 28, at: '2026-12-03T04:00:00Z', kind: 'save_on_failed', server: 'survie', details: null },
  ],
  next: 29,
}
const older = { items: [{ id: 12, at: '2026-12-02T04:00:00Z', kind: 'backup_failed', server: 'survie', details: { reason: 'disk_full' } }], next: null }
const actions = { items: [{ id: 5, at: '2026-12-03T09:00:00Z', action: 'server.stop', target: 'survie', actor: 'admin', details: null }], next: null }

async function mountJournal() {
  ;({ calls } = mockApi({
    'GET /api/servers': () => [200, fixtureServers],
    'GET /api/journal?source=events': () => [200, events],
    'GET /api/journal?source=events&before=29': () => [200, older],
    'GET /api/journal?source=actions': () => [200, actions],
    'GET /api/journal?source=events&server=survie': () => [200, events],
  }))
  const router = createRouter({ history: createMemoryHistory(), routes })
  await router.push('/journal')
  mounted = mount(App, { global: { plugins: [i18n, router] }, attachTo: document.body })
  await flushPromises()
  return mounted
}

const rows = (w: VueWrapper) => w.findAll('[data-test="journal-row"]').map((r) => r.text())

const plain = (s: string) => s.replace(/[\u202f\u00a0]/g, ' ')

describe('JournalView', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    i18n.global.locale.value = 'fr'
  })
  afterEach(() => {
    mounted?.unmount()
    vi.unstubAllGlobals()
  })

  it('événements en phrases, avec le nom du serveur', async () => {
    const w = await mountJournal()
    expect(rows(w)[0]).toContain('Survie a planté (manque de mémoire).')
    expect(plain(rows(w)[1] ?? '')).toContain('Sauvegarde auto de Survie terminée (55,9 Mo).')
    const saveOn = w.findAll('[data-test="journal-row"]')[2]
    expect(saveOn?.text()).toContain('Survie n’enregistre plus le monde : tape save-on dans la console.')
    expect(saveOn?.classes()).toContain('bad')
  })

  it('changements de version et échecs de l’image, FR et EN', async () => {
    const versionEvents = {
      items: [
        { id: 44, at: '2026-12-04T15:02:00Z', kind: 'image_failed', server: 'survie', details: { code: 'no_compatible_version', subject: 'Sodium' } },
        { id: 43, at: '2026-12-04T15:01:00Z', kind: 'version_failed', server: 'survie', details: { to: '26.4', reason: 'disk_full' } },
        { id: 42, at: '2026-12-04T15:00:00Z', kind: 'version_rolled_back', server: 'survie', details: { from: '26.4', to: '26.3' } },
        { id: 41, at: '2026-12-04T14:00:00Z', kind: 'version_changed', server: 'survie', details: { from: '26.3', to: '26.4', backupId: 3 } },
        { id: 40, at: '2026-12-04T13:59:00Z', kind: 'backup_done', server: 'survie', details: { kind: 'upgrade', sizeBytes: 7900000 } },
      ],
      next: null,
    }
    ;({ calls } = mockApi({
      'GET /api/servers': () => [200, fixtureServers],
      'GET /api/journal?source=events': () => [200, versionEvents],
    }))
    const router = createRouter({ history: createMemoryHistory(), routes })
    await router.push('/journal')
    mounted = mount(App, { global: { plugins: [i18n, router] }, attachTo: document.body })
    await flushPromises()
    const w = mounted
    expect(rows(w)[0]).toContain('Survie n’a pas démarré : Sodium n’a pas pu être installé.')
    expect(rows(w)[1]).toContain('Survie n’a pas pu passer en 26.4')
    expect(rows(w)[2]).toContain('Survie est revenu de 26.4 à 26.3.')
    expect(rows(w)[3]).toContain('Survie est passé de 26.3 à 26.4')
    expect(plain(rows(w)[4] ?? '')).toContain('Sauvegarde avant changement de version de Survie terminée (7,9 Mo).')
    const r = w.findAll('[data-test="journal-row"]')
    expect(r[0]?.classes()).toContain('bad')
    expect(r[1]?.classes()).toContain('bad')
    i18n.global.locale.value = 'en'
    await flushPromises()
    expect(rows(w)[3]).toContain('Survie moved from 26.3 to 26.4')
  })

  it('alertes sur motif et notifications ratées', async () => {
    const j5 = {
      items: [
        { id: 52, at: '2026-12-07T10:01:00Z', kind: 'log_pattern', server: 'survie', details: { name: 'Grief', pattern: 'grief', line: '<bob> grief!', suppressed: 3 } },
        { id: 51, at: '2026-12-07T10:00:00Z', kind: 'log_pattern', server: 'survie', details: { name: '', pattern: 'joined', line: 'Alex joined', suppressed: 0 } },
        { id: 50, at: '2026-12-07T09:00:00Z', kind: 'notify_failed', server: 'survie', details: { destination: 'Discord des amis', reason: 'timeout' } },
      ],
      next: null,
    }
    ;({ calls } = mockApi({
      'GET /api/servers': () => [200, fixtureServers],
      'GET /api/journal?source=events': () => [200, j5],
    }))
    const router = createRouter({ history: createMemoryHistory(), routes })
    await router.push('/journal')
    mounted = mount(App, { global: { plugins: [i18n, router] }, attachTo: document.body })
    await flushPromises()
    const w = mounted
    expect(rows(w)[0]).toContain('Alerte « Grief » sur Survie : <bob> grief! (et 3 autres fois)')
    expect(rows(w)[1]).toContain('Alerte « joined » sur Survie : Alex joined')
    expect(rows(w)[1]).not.toContain('autres fois')
    expect(rows(w)[2]).toContain('La notification vers « Discord des amis » n’a pas pu partir (délai dépassé).')
    expect(w.findAll('[data-test="journal-row"]')[2]?.classes()).toContain('warn')
  })

  it('tâches planifiées', async () => {
    const tasks = {
      items: [
        { id: 62, at: '2026-12-07T04:00:00Z', kind: 'task_done', server: 'survie', details: { taskId: 1, action: 'restart' } },
        { id: 61, at: '2026-12-07T03:00:00Z', kind: 'task_done', server: 'survie', details: { taskId: 2, action: 'command', command: 'save-all', output: 'Saved' } },
        { id: 60, at: '2026-12-07T02:00:00Z', kind: 'task_failed', server: 'survie', details: { taskId: 2, action: 'command', error: 'rcon_failed' } },
        { id: 59, at: '2026-12-07T01:00:00Z', kind: 'task_skipped', server: 'survie', details: { taskId: 1, action: 'restart', state: 'stopped' } },
      ],
      next: null,
    }
    ;({ calls } = mockApi({
      'GET /api/servers': () => [200, fixtureServers],
      'GET /api/journal?source=events': () => [200, tasks],
    }))
    const router = createRouter({ history: createMemoryHistory(), routes })
    await router.push('/journal')
    mounted = mount(App, { global: { plugins: [i18n, router] }, attachTo: document.body })
    await flushPromises()
    const w = mounted
    expect(rows(w)[0]).toContain('Survie a redémarré (tâche planifiée).')
    expect(rows(w)[1]).toContain('Tâche planifiée sur Survie : save-all exécutée.')
    expect(rows(w)[2]).toContain('La tâche planifiée de Survie a échoué (la console ne répond pas).')
    expect(rows(w)[3]).toContain('Tâche planifiée de Survie sautée : le serveur n’était pas en ligne.')
    expect(w.findAll('[data-test="journal-row"]')[2]?.classes()).toContain('warn')
  })

  it('bascule vers « Tes actions »', async () => {
    const w = await mountJournal()
    await w.get('[data-test="source-actions"]').trigger('click')
    await flushPromises()
    expect(calls.at(-1)?.path).toBe('/api/journal?source=actions')
    expect(rows(w)).toHaveLength(1)
    expect(rows(w)[0]).toContain('Tu as arrêté Survie.')
  })

  it('« Voir plus » ajoute la page suivante', async () => {
    const w = await mountJournal()
    await w.get('[data-test="journal-more"]').trigger('click')
    await flushPromises()
    expect(rows(w)).toHaveLength(4)
    expect(rows(w)[3]).toContain('La sauvegarde de Survie a échoué')
    expect(w.find('[data-test="journal-more"]').exists()).toBe(false)
  })

  it('filtre par serveur', async () => {
    const w = await mountJournal()
    await w.get('[data-test="journal-server"]').setValue('survie')
    await flushPromises()
    expect(calls.at(-1)?.path).toBe('/api/journal?source=events&server=survie')
  })
})
