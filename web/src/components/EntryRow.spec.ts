import { beforeEach, describe, expect, it } from 'vitest'
import { mount } from '@vue/test-utils'
import { i18n } from '@/i18n'
import { entry } from '@/test/fixtures/mods'
import type { ModEntry } from '@/api/mods'
import EntryRow from './EntryRow.vue'

const threeDaysAgo = new Date(Date.now() - 3 * 86_400_000).toISOString()
const row = (over: Partial<ModEntry>) => mount(EntryRow, { props: { entry: entry(over), soon: false }, global: { plugins: [i18n] } })

describe('EntryRow', () => {
  beforeEach(() => {
    i18n.global.locale.value = 'fr'
  })

  it('shows the pinned version, and « bêta » for a beta', () => {
    expect(row({}).get('[data-test="entry-version"]').text()).toBe('0.9.1')
    expect(row({ versionType: 'beta' }).get('[data-test="entry-version"]').text()).toBe('0.9.1 bêta')
  })

  it('badges an update with its age and offers to install it', async () => {
    const w = row({ update: { versionId: 'sod-2', label: '0.9.4', date: threeDaysAgo } })
    expect(w.get('[data-test="entry-update"]').text()).toBe('Mise à jour : 0.9.4 (il y a 3 jours)')
    await w.get('[data-test="entry-update-btn"]').trigger('click')
    expect(w.emitted('update')).toHaveLength(1)
  })

  it('keeps the update quiet for a locked mod', () => {
    const w = row({ fixed: true, update: { versionId: 'sod-2', label: '0.9.4', date: threeDaysAgo } })
    expect(w.find('[data-test="entry-update"]').exists()).toBe(false)
    expect(w.find('[data-test="entry-update-btn"]').exists()).toBe(false)
    expect(w.get('[data-test="entry-update-quiet"]').text()).toBe('Version plus récente : 0.9.4')
    expect(w.text()).toContain('Verrouillé')
  })

  it('says why an incompatible mod is off, and offers to bring it back once a version exists', async () => {
    const off = row({ enabled: false, incompatibleFor: '26.3' })
    expect(off.get('[data-test="entry-incompatible"]').text()).toBe('Désactivé : pas de version pour Minecraft 26.3')
    expect(off.find('[data-test="entry-reenable"]').exists()).toBe(false)
    const back = row({ enabled: false, incompatibleFor: '26.3', update: { versionId: 'sod-2', label: '0.9.4', date: threeDaysAgo } })
    expect(back.text()).toContain('Une version compatible existe')
    expect(back.find('[data-test="entry-update-btn"]').exists()).toBe(false)
    await back.get('[data-test="entry-reenable"]').trigger('click')
    expect(back.emitted('reenable')).toHaveLength(1)
  })
})
