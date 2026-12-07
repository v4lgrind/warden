import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { i18n } from '@/i18n'
import { mockApi } from '@/test/mockApi'
import DestinationForm from './DestinationForm.vue'

const mountForm = (props: Record<string, unknown> = {}) =>
  mount(DestinationForm, { props: { destination: null, secrets: {}, ...props }, global: { plugins: [i18n] }, attachTo: document.body })

describe('DestinationForm', () => {
  beforeEach(() => {
    i18n.global.locale.value = 'fr'
  })
  afterEach(() => {
    vi.unstubAllGlobals()
    document.body.innerHTML = ''
  })

  it('champs propres au type', async () => {
    mockApi({})
    const w = mountForm()
    expect(w.find('[data-test="dest-topic"]').exists()).toBe(false)
    expect(w.find('[data-test="dest-token"]').exists()).toBe(false)
    await w.get('[data-test="dest-type-ntfy"]').trigger('click')
    expect(w.find('[data-test="dest-topic"]').exists()).toBe(true)
    expect(w.find('[data-test="dest-token"]').exists()).toBe(true)
    await w.get('[data-test="dest-type-webhook"]').trigger('click')
    expect(w.find('[data-test="dest-topic"]').exists()).toBe(false)
    expect(w.find('[data-test="dest-secret"]').exists()).toBe(true)
  })

  it('les problèmes sont cochés par défaut à la création', () => {
    mockApi({})
    const w = mountForm()
    const checked = w.findAll('[data-test^="event-"]').filter((c) => (c.element as HTMLInputElement).checked).map((c) => c.attributes('data-test'))
    expect(checked.sort()).toEqual(
      ['event-crash', 'event-gave_up', 'event-image_failed', 'event-backup_failed', 'event-restore_failed', 'event-version_failed', 'event-log_pattern'].sort(),
    )
  })

  it('« Envoyer un test » montre le résultat en clair', async () => {
    const { calls } = mockApi({
      'POST /api/settings/notifications/test': (b) =>
        (b as { destination: { url: string } }).destination.url.includes('bad') ? [200, { ok: false, reason: 'http', status: 404 }] : [200, { ok: true }],
    })
    const w = mountForm()
    await w.get('[data-test="dest-name"]').setValue('Amis')
    await w.get('[data-test="dest-url"]').setValue('https://discord.com/api/webhooks/1/abc')
    await w.get('[data-test="dest-test"]').trigger('click')
    await flushPromises()
    expect(w.get('[data-test="dest-test-result"]').text()).toContain('Message envoyé')
    expect(calls[0]?.body).toMatchObject({ destination: { type: 'discord' } })
    await w.get('[data-test="dest-url"]').setValue('https://discord.com/api/webhooks/1/bad')
    await w.get('[data-test="dest-test"]').trigger('click')
    await flushPromises()
    expect(w.get('[data-test="dest-test-result"]').text()).toContain('404')
  })

  it('un secret enregistré reste vide et n’est envoyé que s’il change', async () => {
    mockApi({})
    const w = mountForm({
      destination: { id: 'amis', name: 'Amis', type: 'discord', url: '', topic: '', token: '', secret: '', events: ['crash'] },
      secrets: { 'notifications.destinations.amis.url': true },
    })
    expect(w.get('[data-test="dest-url"]').attributes('placeholder')).toContain('enregistré')
    await w.get('[data-test="dest-form"]').trigger('submit')
    const saved = w.emitted('save')?.[0]?.[0] as { url: string; events: string[] }
    expect(saved.url).toBe('')
    expect(saved.events).toEqual(['crash'])
  })
})
