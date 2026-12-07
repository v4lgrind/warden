import { beforeEach, describe, expect, it } from 'vitest'
import { mount } from '@vue/test-utils'
import { i18n } from '@/i18n'
import ScheduleEditor from './ScheduleEditor.vue'

function mountEditor(spec: string, keep = 7, nextRuns: string[] = []) {
  return mount(ScheduleEditor, {
    props: { spec, keep, nextRuns, 'onUpdate:spec': () => {}, 'onUpdate:keep': () => {} },
    global: { plugins: [i18n] },
  })
}
const lastSpec = (w: ReturnType<typeof mountEditor>) => w.emitted('update:spec')?.at(-1)?.[0]

describe('ScheduleEditor', () => {
  beforeEach(() => {
    i18n.global.locale.value = 'fr'
  })

  it('reconnaît chaque préréglage depuis la spec', () => {
    const preset = (spec: string) => (mountEditor(spec).get('[data-test="preset"] [aria-checked="true"]').attributes('data-value'))
    expect(preset('')).toBe('off')
    expect(preset('0 */6 * * *')).toBe('every6h')
    expect(preset('0 4 * * *')).toBe('nightly')
    expect(preset('0 3 * * 1')).toBe('weekly')
    const w = mountEditor('0 3 * * 1')
    expect((w.get('[data-test="hour"]').element as HTMLSelectElement).value).toBe('3')
    expect((w.get('[data-test="day"]').element as HTMLSelectElement).value).toBe('1')
  })

  it('écrit la spec du préréglage choisi', async () => {
    const w = mountEditor('0 4 * * *')
    await w.get('[data-value="weekly"]').trigger('click')
    expect(lastSpec(w)).toBe('0 4 * * 0')
    await w.setProps({ spec: '0 4 * * 0' })
    await w.get('[data-test="day"]').setValue('5')
    expect(lastSpec(w)).toBe('0 4 * * 5')
    await w.setProps({ spec: '0 4 * * 5' })
    await w.get('[data-test="hour"]').setValue('22')
    expect(lastSpec(w)).toBe('0 22 * * 5')
    await w.get('[data-value="every6h"]').trigger('click')
    expect(lastSpec(w)).toBe('0 */6 * * *')
    await w.get('[data-value="off"]').trigger('click')
    expect(lastSpec(w)).toBe('')
  })

  it('spec inconnue → Avancé, champ cron rempli', async () => {
    const w = mountEditor('30 2 * * *')
    expect(w.get('[data-test="preset"] [aria-checked="true"]').attributes('data-value')).toBe('advanced')
    expect((w.get('[data-test="cron"]').element as HTMLInputElement).value).toBe('30 2 * * *')
    await w.get('[data-test="cron"]').setValue('15 1 * * *')
    expect(lastSpec(w)).toBe('15 1 * * *')
  })

  it('prochaines exécutions et nombre gardé', async () => {
    const w = mountEditor('0 4 * * *', 7, ['2026-12-04T04:00:00+01:00'])
    expect(w.get('[data-test="next-runs"]').text()).toMatch(/^Prochaines : /)
    await w.get('[data-test="keep"]').setValue('10')
    expect(w.emitted('update:keep')?.at(-1)?.[0]).toBe(10)
  })

  it('sans « Gardées » ni « Désactivé » pour une tâche planifiée', () => {
    const w = mount(ScheduleEditor, {
      props: { spec: '0 4 * * *', presets: ['every6h', 'nightly', 'weekly', 'advanced'], 'onUpdate:spec': () => {} },
      global: { plugins: [i18n] },
    })
    expect(w.find('[data-test="keep"]').exists()).toBe(false)
    expect(w.find('[data-value="off"]').exists()).toBe(false)
    expect(w.find('[data-value="nightly"]').attributes('aria-checked')).toBe('true')
  })
})
