import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { createMemoryHistory, createRouter } from 'vue-router'
import { i18n } from '@/i18n'
import { routes } from '@/router'
import { mockApi, type Handler } from '@/test/mockApi'
import { FakeWebSocket } from '@/test/fakeWebSocket'
import { fixtureServers } from '@/test/fixtures/servers'
import { configFixture } from '@/test/fixtures/config'
import App from '@/App.vue'

// CodeMirror does not run in jsdom: a fake editor stands in for it.
const editor = vi.hoisted(() => ({ doc: '', onChange: (() => {}) as (doc: string) => void, errorLine: 0 }))
vi.mock('@/components/config/codeEditor', () => ({
  createEditor: (_el: HTMLElement, doc: string, _lang: string, onChange: (d: string) => void) => {
    editor.doc = doc
    editor.onChange = onChange
    return {
      setDoc: (d: string) => (editor.doc = d),
      markError: (line: number) => (editor.errorLine = line),
      destroy: () => {},
    }
  },
}))

let mounted: VueWrapper | undefined

async function mountFiles(extra: Record<string, Handler> = {}) {
  mockApi({
    'GET /api/servers': () => [200, fixtureServers],
    'GET /api/servers/survie/config': () => [200, structuredClone(configFixture)],
    'GET /api/servers/survie/files': () => [200, [
      { path: 'config/sodium.json', size: 8, modified: '2026-12-02T10:00:00Z' },
      { path: 'plugins/Essentials/config.yml', size: 20, modified: '2026-12-02T10:00:00Z' },
    ]],
    ...extra,
  })
  vi.stubGlobal('WebSocket', FakeWebSocket)
  const router = createRouter({ history: createMemoryHistory(), routes })
  await router.push('/servers/survie/config')
  mounted = mount(App, { global: { plugins: [i18n, router] }, attachTo: document.body })
  await flushPromises()
  await mounted.get('[data-test="config-tab-files"]').trigger('click')
  await flushPromises()
  return mounted
}

describe('FilesPanel', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    i18n.global.locale.value = 'fr'
    editor.errorLine = 0
  })
  afterEach(() => {
    mounted?.unmount()
    vi.unstubAllGlobals()
  })

  it('liste les fichiers et les filtre', async () => {
    const w = await mountFiles()
    expect(w.findAll('[data-test="file-item"]')).toHaveLength(2)
    await w.get('[data-test="file-filter"]').setValue('essentials')
    expect(w.findAll('[data-test="file-item"]').map((f) => f.text())).toEqual(['plugins/Essentials/config.yml'])
  })

  it('ouvre, modifie et enregistre un fichier en texte brut', async () => {
    let put: unknown
    const w = await mountFiles({
      'GET /api/servers/survie/files/config/sodium.json': () => [200, '{"a": 1}'],
      'PUT /api/servers/survie/files/config/sodium.json': (body) => ((put = body), [204]),
    })
    await w.findAll('[data-test="file-item"]')[0]!.trigger('click')
    await flushPromises()
    expect(editor.doc).toBe('{"a": 1}')
    editor.onChange('{"a": 2}')
    await flushPromises()
    expect(w.get('[data-test="save-bar"]').text()).toContain('1 changement')
    await w.get('[data-test="save-submit"]').trigger('click')
    await flushPromises()
    expect(put).toBe('{"a": 2}')
    expect(w.find('[data-test="save-bar"]').exists()).toBe(false)
  })

  it('erreur de syntaxe → ligne signalée dans l’éditeur et message', async () => {
    const w = await mountFiles({
      'GET /api/servers/survie/files/config/sodium.json': () => [200, '{"a": 1}'],
      'PUT /api/servers/survie/files/config/sodium.json': () => [422, { error: { code: 'syntax_error', field: 'content', line: 3 } }],
    })
    await w.findAll('[data-test="file-item"]')[0]!.trigger('click')
    await flushPromises()
    editor.onChange('{\n "a": 1,\n oops\n}')
    await flushPromises()
    await w.get('[data-test="save-submit"]').trigger('click')
    await flushPromises()
    expect(editor.errorLine).toBe(3)
    expect(w.get('[data-test="file-error"]').text()).toContain('ligne 3')
  })
})
