import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { createMemoryHistory, createRouter } from 'vue-router'
import { i18n } from '@/i18n'
import { routes } from '@/router'
import { mockApi } from '@/test/mockApi'
import { FakeWebSocket } from '@/test/fakeWebSocket'
import { fixtureServers } from '@/test/fixtures/servers'
import App from '@/App.vue'

let mounted: VueWrapper | undefined
let calls: ReturnType<typeof mockApi>['calls']

const entries = Array.from({ length: 10 }, (_, i) => ({
  n: i + 1,
  time: i === 0 ? '03Dec2026 14:00:00.123' : `14:00:0${i}`,
  thread: 'Server thread',
  level: i === 2 || i === 8 ? 'ERROR' : i === 5 ? 'WARN' : 'INFO',
  text: `ligne ${i + 1}`,
}))

async function mountLogs() {
  ;({ calls } = mockApi({
    'GET /api/servers': () => [200, fixtureServers],
    'GET /api/servers/survie/logs': () => [
      200,
      [
        { name: 'latest.log', size: 1200, modified: '2026-12-03T14:00:00Z' },
        { name: '2026-12-02-1.log.gz', size: 800, modified: '2026-12-02T23:59:00Z' },
      ],
    ],
    'GET /api/servers/survie/logs/latest.log': () => [200, { entries, hasMore: false, errorLines: [3, 9] }],
    'GET /api/servers/survie/logs/2026-12-02-1.log.gz': () => [200, { entries: [], hasMore: false, errorLines: [] }],
    'POST /api/servers/survie/logs/seen': () => [204],
  }))
  vi.stubGlobal('WebSocket', FakeWebSocket)
  const router = createRouter({ history: createMemoryHistory(), routes })
  await router.push('/servers/survie/logs')
  mounted = mount(App, { global: { plugins: [i18n, router] }, attachTo: document.body })
  await flushPromises()
  return mounted
}

const reads = () => calls.filter((c) => c.method === 'GET' && c.path.startsWith('/api/servers/survie/logs/'))

describe('LogsSection', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    i18n.global.locale.value = 'fr'
  })
  afterEach(() => {
    mounted?.unmount()
    vi.unstubAllGlobals()
    vi.useRealTimers()
  })

  it('ouvre le plus récent et marque les logs comme vus', async () => {
    const w = await mountLogs()
    expect((w.get('[data-test="log-file"]').element as HTMLSelectElement).value).toBe('latest.log')
    expect(w.findAll('[data-test="log-entry"]')).toHaveLength(10)
    expect(calls.some((c) => c.method === 'POST' && c.path === '/api/servers/survie/logs/seen')).toBe(true)
  })

  it('filtre par niveau', async () => {
    const w = await mountLogs()
    await w.get('[data-test="level-info"]').trigger('click')
    await flushPromises()
    expect(w.get('[data-test="level-info"]').attributes('aria-pressed')).toBe('false')
    expect(reads().at(-1)?.path).toContain('level=warn%2Cerror')
  })

  it('« Erreur suivante » saute d’une erreur à l’autre', async () => {
    const w = await mountLogs()
    await w.get('[data-test="next-error"]').trigger('click')
    expect(w.get('[data-n="3"]').classes()).toContain('focused')
    await w.get('[data-test="next-error"]').trigger('click')
    expect(w.get('[data-n="9"]').classes()).toContain('focused')
    expect(w.get('[data-n="3"]').classes()).not.toContain('focused')
  })

  it('recherche après 300 ms de pause', async () => {
    const w = await mountLogs()
    vi.useFakeTimers()
    const before = reads().length
    await w.get('[data-test="log-search"]').setValue('ligne 4')
    vi.advanceTimersByTime(299)
    expect(reads()).toHaveLength(before)
    vi.advanceTimersByTime(1)
    vi.useRealTimers()
    await flushPromises()
    expect(reads().at(-1)?.path).toContain('q=ligne+4')
  })

  it('changer de fichier recharge', async () => {
    const w = await mountLogs()
    await w.get('[data-test="log-file"]').setValue('2026-12-02-1.log.gz')
    await flushPromises()
    expect(reads().at(-1)?.path).toMatch(/^\/api\/servers\/survie\/logs\/2026-12-02-1\.log\.gz/)
    expect(w.text()).toContain('Aucune ligne')
  })

  it('montre l’heure seule, l’horodatage complet au survol', async () => {
    const w = await mountLogs()
    const time = w.get('[data-test="log-entry"] .time')
    expect(time.text()).toBe('14:00:00')
    expect(time.attributes('title')).toBe('03Dec2026 14:00:00.123')
  })
})
