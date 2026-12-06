import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { createMemoryHistory, createRouter } from 'vue-router'
import { i18n } from '@/i18n'
import { routes } from '@/router'
import { mockApi } from '@/test/mockApi'
import { fixtureServers } from '@/test/fixtures/servers'
import type { ServerSummary } from '@/domain/server'
import CrashNotice from './CrashNotice.vue'

const survie = fixtureServers[0]!

// Today at 14:05 local time: shown as a time of day.
const at = new Date(new Date().setHours(14, 5, 0, 0)).toISOString()

function withCrash(over: Partial<ServerSummary> = {}, cause = 'oom'): ServerSummary {
  return { ...survie, lastCrash: { eventId: 42, at, cause }, ...over }
}

async function mountNotice(server: ServerSummary) {
  const router = createRouter({ history: createMemoryHistory(), routes })
  await router.push('/servers/survie')
  const w = mount(CrashNotice, { props: { server }, global: { plugins: [i18n, router] } })
  return { w, router }
}

describe('CrashNotice', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    i18n.global.locale.value = 'fr'
  })
  afterEach(() => vi.unstubAllGlobals())

  it('crash rattrapé : heure, cause, « redémarré seul » et action mémoire pour OOM', async () => {
    mockApi({})
    const { w, router } = await mountNotice(withCrash())
    const text = w.get('[data-test="crash-notice"]').text()
    expect(text).toContain('A planté à 14:05 (manque de mémoire)')
    expect(text).toContain('redémarré seul')
    await w.get('[data-test="crash-raise-memory"]').trigger('click')
    await flushPromises()
    expect(router.currentRoute.value.fullPath).toBe('/servers/survie/config?tab=warden')
  })

  it('pas d’action mémoire hors OOM, pas de « redémarré seul » si arrêté', async () => {
    mockApi({})
    const { w } = await mountNotice(withCrash({ state: 'stopped' }, 'exited:1'))
    expect(w.text()).toContain('(code 1)')
    expect(w.text()).not.toContain('redémarré seul')
    expect(w.find('[data-test="crash-raise-memory"]').exists()).toBe(false)
  })

  it('masqué sans lastCrash, et quand le serveur est en panne (l’en-tête parle)', async () => {
    mockApi({})
    expect((await mountNotice({ ...survie, lastCrash: null })).w.find('[data-test="crash-notice"]').exists()).toBe(false)
    expect((await mountNotice(withCrash({ state: 'crashed' }))).w.find('[data-test="crash-notice"]').exists()).toBe(false)
  })

  it('masqué pour un échec d’image : Warden ne relance pas, l’admin l’a réglé lui-même', async () => {
    mockApi({})
    const { w } = await mountNotice(withCrash({}, 'image:no_compatible_version'))
    expect(w.find('[data-test="crash-notice"]').exists()).toBe(false)
  })

  it('« Vu » appelle l’API et masque l’encart', async () => {
    const { calls } = mockApi({
      'POST /api/servers/survie/crash/seen': () => [204],
      'GET /api/servers': () => [200, fixtureServers],
    })
    const { w } = await mountNotice(withCrash())
    await w.get('[data-test="crash-seen"]').trigger('click')
    await flushPromises()
    expect(calls.some((c) => c.method === 'POST' && c.path === '/api/servers/survie/crash/seen')).toBe(true)
    expect(w.find('[data-test="crash-notice"]').exists()).toBe(false)
  })
})
