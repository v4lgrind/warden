import { beforeEach, describe, expect, it } from 'vitest'
import { mount } from '@vue/test-utils'
import { i18n } from '@/i18n'
import { jar } from '@/test/fixtures/mods'
import type { InstalledMod } from '@/api/mods'
import ModRow from './ModRow.vue'

const row = (over: Partial<InstalledMod>) => mount(ModRow, { props: { serverId: 'survie', mod: jar(over) }, global: { plugins: [i18n] } })
const update = { versionId: 'lit-2', label: '0.15.2', date: new Date(Date.now() - 86_400_000).toISOString() }

describe('ModRow', () => {
  beforeEach(() => {
    i18n.global.locale.value = 'fr'
  })

  it('a hand-copied jar Warden does not know: not checkable, can be linked', async () => {
    const w = row({ file: 'mystery-1.2.jar', name: 'Mystery' })
    expect(w.get('[data-test="mod-unchecked"]').text()).toContain('Non vérifiable')
    await w.get('[data-test="mod-link"]').trigger('click')
    expect(w.emitted('link')).toHaveLength(1)
  })

  it('a recognised jar: its project, the update badge, and « Mettre à jour » hands it to Warden', async () => {
    const w = row({ file: 'lithium.jar', project: { source: 'modrinth', projectId: 'gvQq', title: 'Lithium', versionLabel: '0.15.0', linked: false, update } })
    expect(w.get('[data-test="mod-project"]').text()).toBe('Reconnu sur Modrinth')
    expect(w.get('[data-test="mod-update"]').text()).toContain('Mise à jour : 0.15.2')
    expect(w.find('[data-test="mod-link"]').exists()).toBe(false)
    await w.get('[data-test="mod-adopt"]').trigger('click')
    expect(w.emitted('adopt')).toHaveLength(1)
  })

  it('a recognised jar under another name says which project it is', () => {
    const w = row({ file: 'perf.jar', name: 'Perf Pack', project: { source: 'curseforge', projectId: '1', title: 'Lithium', versionLabel: '0.15.0', linked: false, update: null } })
    expect(w.get('[data-test="mod-project"]').text()).toBe('Reconnu sur CurseForge : Lithium')
  })

  it('a linked jar can be unlinked', async () => {
    const w = row({ file: 'mystery.jar', project: { source: 'modrinth', projectId: 'gvQq', title: 'Lithium', versionLabel: '', linked: true, update: null } })
    expect(w.get('[data-test="mod-project"]').text()).toContain('Lié à Lithium')
    await w.get('[data-test="mod-unlink"]').trigger('click')
    expect(w.emitted('unlink')).toHaveLength(1)
  })

  it('an entry jar that is not the pinned version yet says what is installed', () => {
    const w = row({ origin: 'entry', entryId: 1, version: '0.15.0', pinned: '0.15.2', pinDiffers: true })
    expect(w.get('[data-test="mod-installed"]').text()).toBe('installé : 0.15.0')
    expect(row({ origin: 'entry', entryId: 1, version: '0.15.2', pinned: '0.15.2' }).find('[data-test="mod-installed"]').exists()).toBe(false)
  })

  it('pack and dependency jars get none of it', () => {
    for (const origin of ['pack', 'dependency'] as const) {
      const w = row({ origin })
      expect(w.find('[data-test="mod-unchecked"]').exists()).toBe(false)
      expect(w.find('[data-test="mod-link"]').exists()).toBe(false)
    }
  })
})
