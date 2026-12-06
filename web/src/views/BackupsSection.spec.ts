import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { createMemoryHistory, createRouter } from 'vue-router'
import { i18n } from '@/i18n'
import { routes } from '@/router'
import { mockApi, type Handler } from '@/test/mockApi'
import { FakeWebSocket } from '@/test/fakeWebSocket'
import { fixtureServers } from '@/test/fixtures/servers'
import App from '@/App.vue'

let mounted: VueWrapper | undefined
let calls: ReturnType<typeof mockApi>['calls']

const page = (over: Record<string, unknown> = {}) => ({
  items: [
    { id: 7, kind: 'manual', note: 'avant Create', sizeBytes: 52_428_800, createdAt: '2026-12-03T10:00:00Z' },
    { id: 6, kind: 'auto', note: '', sizeBytes: 50_000_000, createdAt: '2026-12-03T04:00:00Z' },
  ],
  schedule: { spec: '0 4 * * *', keep: 7, nextRuns: ['2026-12-04T04:00:00Z', '2026-12-05T04:00:00Z', '2026-12-06T04:00:00Z'] },
  disk: { freeBytes: 50e9, totalBytes: 100e9 },
  running: false,
  ...over,
})

async function mountBackups(extra: Record<string, Handler> = {}, data = page()) {
  ;({ calls } = mockApi({
    'GET /api/servers': () => [200, fixtureServers],
    'GET /api/servers/survie/backups': () => [200, data],
    ...extra,
  }))
  vi.stubGlobal('WebSocket', FakeWebSocket)
  const router = createRouter({ history: createMemoryHistory(), routes })
  await router.push('/servers/survie/backups')
  mounted = mount(App, { global: { plugins: [i18n, router] }, attachTo: document.body })
  await flushPromises()
  return mounted
}

// Intl separates numbers and units with a narrow no-break space.
const plain = (s: string) => s.replace(/[\u202f\u00a0]/g, ' ')
const row = (w: VueWrapper, id: number) => w.get(`[data-test="backup-row"][data-id="${id}"]`)

describe('BackupsSection', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    i18n.global.locale.value = 'fr'
  })
  afterEach(() => {
    mounted?.unmount()
    vi.unstubAllGlobals()
  })

  it('liste : type, note, taille, téléchargement', async () => {
    const w = await mountBackups()
    const r = row(w, 7)
    expect(r.text()).toContain('Manuelle')
    expect(r.text()).toContain('avant Create')
    expect(plain(r.text())).toContain('52,4 Mo')
    expect(r.get('a[download]').attributes('href')).toBe('/api/backups/7/download')
    expect(row(w, 6).text()).toContain('Auto')
  })

  it('une sauvegarde avant changement de version porte son étiquette', async () => {
    const w = await mountBackups({}, page({ items: [{ id: 9, kind: 'upgrade', note: '', sizeBytes: 7_900_000, createdAt: '2026-12-04T11:10:00Z' }] }))
    expect(row(w, 9).text()).toContain('Avant version')
  })

  it('restaurer se confirme dans la ligne', async () => {
    const w = await mountBackups({ 'POST /api/servers/survie/backups/7/restore': () => [202] })
    await row(w, 7).get('[data-test="restore"]').trigger('click')
    expect(row(w, 7).text()).toContain("L'état actuel sera sauvegardé avant. Restaurer ?")
    expect(calls.some((c) => c.method === 'POST' && c.path.endsWith('/restore'))).toBe(false)
    await row(w, 7).get('[data-test="confirm-cancel"]').trigger('click')
    expect(row(w, 7).find('[data-test="confirm-ok"]').exists()).toBe(false)
    await row(w, 7).get('[data-test="restore"]').trigger('click')
    await row(w, 7).get('[data-test="confirm-ok"]').trigger('click')
    await flushPromises()
    expect(calls.some((c) => c.method === 'POST' && c.path === '/api/servers/survie/backups/7/restore')).toBe(true)
  })

  it('supprimer se confirme dans la ligne', async () => {
    const w = await mountBackups({ 'DELETE /api/servers/survie/backups/6': () => [204] })
    await row(w, 6).get('[data-test="delete"]').trigger('click')
    await row(w, 6).get('[data-test="confirm-ok"]').trigger('click')
    await flushPromises()
    expect(calls.some((c) => c.method === 'DELETE' && c.path === '/api/servers/survie/backups/6')).toBe(true)
  })

  it('avertissement disque sous 10 %', async () => {
    expect((await mountBackups()).find('[data-test="disk-warning"]').exists()).toBe(false)
    mounted?.unmount()
    const w = await mountBackups({}, page({ disk: { freeBytes: 9e9, totalBytes: 100e9 } }))
    expect(plain(w.get('[data-test="disk-warning"]').text())).toContain('9 Go')
  })

  it('sauvegarder maintenant avec une note, puis « en cours » pendant le sondage', async () => {
    const w = await mountBackups({ 'POST /api/servers/survie/backups': () => [202] })
    await w.get('[data-test="backup-note"]').setValue('avant mise à jour')
    await w.get('[data-test="backup-now"]').trigger('click')
    await flushPromises()
    expect(calls.find((c) => c.method === 'POST' && c.path === '/api/servers/survie/backups')?.body).toEqual({ note: 'avant mise à jour' })
    expect(w.get('[data-test="backup-running"]').text()).toBe('Sauvegarde en cours…')
  })

  it('enregistrer le planning', async () => {
    const w = await mountBackups({ 'PUT /api/servers/survie/backups/schedule': () => [204] })
    await w.get('[data-value="every6h"]').trigger('click')
    await w.get('[data-test="schedule-save"]').trigger('click')
    await flushPromises()
    expect(calls.find((c) => c.method === 'PUT')?.body).toEqual({ spec: '0 */6 * * *', keep: 7 })
  })
})
