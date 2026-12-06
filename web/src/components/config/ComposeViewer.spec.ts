import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { i18n } from '@/i18n'
import { mockApi } from '@/test/mockApi'
import ComposeViewer from './ComposeViewer.vue'

// CodeMirror does not run in jsdom: a fake editor stands in for it.
const editor = vi.hoisted(() => ({ doc: '', options: {} as Record<string, unknown> }))
vi.mock('@/components/config/codeEditor', () => ({
  createEditor: (_el: HTMLElement, doc: string, _lang: string, _onChange: unknown, options: Record<string, unknown> = {}) => {
    editor.doc = doc
    editor.options = options
    return { setDoc: (d: string) => (editor.doc = d), markError: () => {}, destroy: () => {} }
  },
}))

const content = 'services:\n  survie:\n    environment:\n      RCON_PASSWORD: "••••••••"\n'

describe('ComposeViewer', () => {
  beforeEach(() => (i18n.global.locale.value = 'fr'))
  afterEach(() => vi.unstubAllGlobals())

  it('montre le compose masqué en lecture seule, le copie, et donne le lien de téléchargement', async () => {
    mockApi({ 'GET /api/servers/survie/compose': () => [200, { content }] })
    const writeText = vi.fn<(text: string) => Promise<void>>(async () => {})
    vi.stubGlobal('navigator', { ...navigator, clipboard: { writeText } })
    const w = mount(ComposeViewer, { props: { serverId: 'survie' }, global: { plugins: [i18n] } })
    expect(w.find('[data-test="compose-copy"]').exists()).toBe(false)
    await w.get('[data-test="compose-show"]').trigger('click')
    await flushPromises()
    expect(editor.doc).toBe(content)
    expect(editor.options).toEqual({ readOnly: true })
    expect(w.text()).toContain('masqués')
    await w.get('[data-test="compose-copy"]').trigger('click')
    await flushPromises()
    expect(writeText).toHaveBeenCalledWith(content)
    expect(w.get('[data-test="compose-copied"]').text()).toBe('Copié')
    expect(w.get('[data-test="compose-download"]').attributes('href')).toBe('/api/servers/survie/compose?download=1')
  })
})
