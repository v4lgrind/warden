import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { i18n } from '@/i18n'
import { mockApi } from '@/test/mockApi'
import ScheduledTasks from './ScheduledTasks.vue'

const nightly = {
  id: 1,
  action: 'restart',
  command: '',
  schedule: '0 4 * * *',
  warnings: [300, 60],
  warningText: 'Redémarrage dans {delay}',
  lang: 'fr',
  enabled: true,
  next: '2026-12-08T04:00:00Z',
}

const mountIt = async () => {
  const w = mount(ScheduledTasks, { props: { serverId: 'survie' }, global: { plugins: [i18n] }, attachTo: document.body })
  await flushPromises()
  return w
}

describe('ScheduledTasks', () => {
  beforeEach(() => {
    i18n.global.locale.value = 'fr'
  })
  afterEach(() => {
    vi.unstubAllGlobals()
    document.body.innerHTML = ''
  })

  it('une ligne par tâche, en mots', async () => {
    mockApi({ 'GET /api/servers/survie/tasks': () => [200, [nightly]] })
    const w = await mountIt()
    const row = w.get('[data-test="task"]').text()
    expect(row).toContain('Redémarrage')
    expect(row).toContain('chaque nuit à 4 h')
    expect(row).toContain('prochaine :')
  })

  it('crée un redémarrage avec les avertissements par défaut', async () => {
    const { calls } = mockApi({
      'GET /api/servers/survie/tasks': () => [200, []],
      'POST /api/servers/survie/tasks': (b) => [201, { ...(b as object), id: 2, next: '2026-12-08T04:00:00Z' }],
    })
    const w = await mountIt()
    await w.get('[data-test="task-add"]').trigger('click')
    expect(w.find('[data-test="task-command"]').exists()).toBe(false)
    await w.get('[data-test="task-form"]').trigger('submit')
    await flushPromises()
    expect(calls.find((c) => c.method === 'POST')?.body).toEqual({
      action: 'restart',
      command: '',
      schedule: '0 4 * * *',
      warnings: [300, 60, 10],
      warningText: 'Redémarrage du serveur dans {delay}',
      lang: 'fr',
      enabled: true,
    })
    expect(w.findAll('[data-test="task"]')).toHaveLength(1)
  })

  it('une commande, un avertissement en moins et un délai ajouté', async () => {
    const { calls } = mockApi({
      'GET /api/servers/survie/tasks': () => [200, []],
      'POST /api/servers/survie/tasks': (b) => [201, { ...(b as object), id: 3, next: null }],
    })
    const w = await mountIt()
    await w.get('[data-test="task-add"]').trigger('click')
    await w.get('[data-test="task-action-command"]').trigger('click')
    await w.get('[data-test="task-command"]').setValue('save-all')
    await w.get('[data-test="warning-10"]').trigger('click')
    await w.get('[data-test="warning-new"]').setValue('30')
    await w.get('[data-test="warning-new-add"]').trigger('click')
    await w.get('[data-test="task-form"]').trigger('submit')
    await flushPromises()
    const body = calls.find((c) => c.method === 'POST')?.body as Record<string, unknown>
    expect(body.action).toBe('command')
    expect(body.command).toBe('save-all')
    expect(body.warnings).toEqual([1800, 300, 60])
  })

  it('erreur de validation traduite', async () => {
    mockApi({
      'GET /api/servers/survie/tasks': () => [200, []],
      'POST /api/servers/survie/tasks': () => [422, { error: { code: 'warnings_invalid', field: 'warnings' } }],
    })
    const w = await mountIt()
    await w.get('[data-test="task-add"]').trigger('click')
    await w.get('[data-test="task-form"]').trigger('submit')
    await flushPromises()
    expect(w.text()).toContain('Avertissements invalides')
  })

  it('désactive, puis supprime après confirmation', async () => {
    const { calls } = mockApi({
      'GET /api/servers/survie/tasks': () => [200, [nightly]],
      'PUT /api/servers/survie/tasks/1': (b) => [200, { ...(b as object), next: null }],
      'DELETE /api/servers/survie/tasks/1': () => [204],
    })
    const w = await mountIt()
    await w.get('[data-test="task-enabled"]').setValue(false)
    await flushPromises()
    expect(calls.find((c) => c.method === 'PUT')?.body).toMatchObject({ enabled: false })
    await w.get('[data-test="task-remove"]').trigger('click')
    expect(calls.some((c) => c.method === 'DELETE')).toBe(false)
    await w.get('[data-test="confirm-ok"]').trigger('click')
    await flushPromises()
    expect(w.findAll('[data-test="task"]')).toHaveLength(0)
  })
})
