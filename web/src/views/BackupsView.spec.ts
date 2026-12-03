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

const plain = (s: string) => s.replace(/[\u202f\u00a0]/g, ' ')

async function mountView() {
  let erased = false
  ;({ calls } = mockApi({
    'GET /api/servers': () => [200, fixtureServers],
    'GET /api/backups': () => [
      200,
      {
        disk: { freeBytes: 50e9, totalBytes: 100e9 },
        servers: [{ id: 'survie', name: 'Survie', count: 3, sizeBytes: 150e6, lastOk: '2026-12-03T04:00:00Z', nextRun: '2026-12-04T04:00:00Z' }],
        deleted: erased ? [] : [{ id: 12, serverName: 'Vieux monde', sizeBytes: 80e6, createdAt: '2026-11-20T10:00:00Z' }],
      },
    ],
    'DELETE /api/backups/12': () => {
      erased = true
      return [204]
    },
  }))
  const router = createRouter({ history: createMemoryHistory(), routes })
  await router.push('/backups')
  mounted = mount(App, { global: { plugins: [i18n, router] }, attachTo: document.body })
  await flushPromises()
  return mounted
}

describe('BackupsView', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    i18n.global.locale.value = 'fr'
  })
  afterEach(() => {
    mounted?.unmount()
    vi.unstubAllGlobals()
  })

  it('une ligne par serveur avec lien vers son onglet', async () => {
    const w = await mountView()
    const r = w.get('[data-test="server-backups"]')
    expect(r.text()).toContain('Survie')
    expect(plain(r.text())).toContain('150 Mo')
    expect(r.get('a').attributes('href')).toBe('/servers/survie/backups')
  })

  it('serveurs supprimés : télécharger, effacer après confirmation', async () => {
    const w = await mountView()
    const r = w.get('[data-test="deleted-row"]')
    expect(r.text()).toContain('Vieux monde')
    expect(r.get('a[download]').attributes('href')).toBe('/api/backups/12/download')
    await r.get('[data-test="erase"]').trigger('click')
    await w.get('[data-test="deleted-row"] [data-test="confirm-ok"]').trigger('click')
    await flushPromises()
    expect(calls.some((c) => c.method === 'DELETE' && c.path === '/api/backups/12')).toBe(true)
    expect(w.find('[data-test="deleted-row"]').exists()).toBe(false)
  })
})
