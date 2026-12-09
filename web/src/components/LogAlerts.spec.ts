import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { i18n } from '@/i18n'
import { mockApi } from '@/test/mockApi'
import LogAlerts from './LogAlerts.vue'

const patterns = [{ id: 1, name: 'Grief', pattern: '(?i)grief' }]

function setup(extra = {}) {
  return mockApi({
    'GET /api/servers/survie/log-patterns': () => [200, patterns],
    'POST /api/servers/survie/log-patterns': (b) => [201, { id: 2, ...(b as object) }],
    'DELETE /api/servers/survie/log-patterns/1': () => [204],
    ...extra,
  })
}

const mountIt = async (lines: string[] = []) => {
  const w = mount(LogAlerts, { props: { serverId: 'survie', lines }, global: { plugins: [i18n] }, attachTo: document.body })
  await flushPromises()
  return w
}

describe('LogAlerts', () => {
  beforeEach(() => {
    i18n.global.locale.value = 'fr'
  })
  afterEach(() => {
    vi.unstubAllGlobals()
    document.body.innerHTML = ''
  })

  it('liste les alertes', async () => {
    setup()
    const w = await mountIt()
    const rows = w.findAll('[data-test="log-alert"]')
    expect(rows).toHaveLength(1)
    expect(rows[0]!.text()).toContain('Grief')
    expect(rows[0]!.text()).toContain('(?i)grief')
  })

  it('ajoute une alerte', async () => {
    const { calls } = setup()
    const w = await mountIt()
    await w.get('[data-test="alert-add"]').trigger('click')
    await w.get('[data-test="alert-name"]').setValue('Arrivée')
    await w.get('[data-test="alert-pattern"]').setValue('joined the game')
    await w.get('[data-test="alert-form"]').trigger('submit')
    await flushPromises()
    expect(calls.find((c) => c.method === 'POST')?.body).toEqual({ name: 'Arrivée', pattern: 'joined the game' })
    expect(w.findAll('[data-test="log-alert"]')).toHaveLength(2)
  })

  it('erreur traduite', async () => {
    setup({ 'POST /api/servers/survie/log-patterns': () => [422, { error: { code: 'pattern_invalid', field: 'pattern' } }] })
    const w = await mountIt()
    await w.get('[data-test="alert-add"]').trigger('click')
    await w.get('[data-test="alert-pattern"]').setValue('a(b')
    await w.get('[data-test="alert-form"]').trigger('submit')
    await flushPromises()
    expect(w.text()).toContain('Motif invalide')
  })

  it('suppression confirmée dans la ligne', async () => {
    const { calls } = setup()
    const w = await mountIt()
    await w.get('[data-test="alert-remove"]').trigger('click')
    expect(calls.some((c) => c.method === 'DELETE')).toBe(false)
    await w.get('[data-test="confirm-ok"]').trigger('click')
    await flushPromises()
    expect(calls.some((c) => c.method === 'DELETE')).toBe(true)
    expect(w.findAll('[data-test="log-alert"]')).toHaveLength(0)
  })

  it('compte les lignes affichées qui correspondent', async () => {
    setup()
    const w = await mountIt(['[10:00] Alex joined the game', '[10:01] Bob joined the game', '[10:02] Bob left'])
    await w.get('[data-test="alert-add"]').trigger('click')
    await w.get('[data-test="alert-pattern"]').setValue('joined')
    expect(w.get('[data-test="alert-try"]').text()).toContain('2 lignes')
    await w.get('[data-test="alert-pattern"]').setValue('(?<x')
    expect(w.get('[data-test="alert-try"]').text()).toContain('vérifié à l’enregistrement')
  })
})
