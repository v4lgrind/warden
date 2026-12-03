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
