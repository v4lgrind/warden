import { expect, test } from '@playwright/test'
import { createTyped, stopAndDelete } from './helpers'

test.use({ locale: 'fr-FR' })

// Two stable versions the catalog offers when this test was written.
const [FROM, TO] = ['26.2', '26.3']

// The J4 "done" criterion, desktop half: change version with a backup taken
// first, see that backup, then go back.
test('bureau : changer de version, voir la sauvegarde, revenir en arrière', async ({ page }) => {
  test.setTimeout(20 * 60_000)
  const [name, slug] = ['E2E Version', 'e2e-version']
  await createTyped(page, { name, slug, type: 'vanilla', version: FROM, memoryGb: '1' })

  await page.goto(`/servers/${slug}/config?tab=warden`)
  const panel = page.getByTestId('version-panel')
  await expect(panel.getByTestId('version-line')).toHaveText(`Version : ${FROM}`)
  await panel.getByTestId('version-change').click()
  await panel.locator('select[name=target-version]').selectOption(TO)
  await panel.getByTestId('version-preview').click()
  await expect(panel.getByTestId('version-summary')).toContainText(`De ${FROM} à ${TO}.`)
  await panel.getByTestId('version-confirm').click()

  await expect(panel.getByTestId('version-line')).toHaveText(`Version : ${TO}`, { timeout: 8 * 60_000 })
  await expect(page.getByTestId('server-header').locator('.pill-online')).toBeVisible({ timeout: 8 * 60_000 })

  await page.goto(`/servers/${slug}/backups`)
  await expect(page.getByTestId('backup-row').filter({ hasText: 'Avant version' })).toHaveCount(1)

  await page.goto(`/servers/${slug}/config?tab=warden`)
  await panel.getByTestId('version-rollback').click()
  await expect(panel.getByTestId('version-rollback-confirm')).toContainText('sera perdu')
  await panel.getByTestId('confirm-ok').click()
  await expect(panel.getByTestId('version-line')).toHaveText(`Version : ${FROM}`, { timeout: 8 * 60_000 })
  await expect(page.getByTestId('server-header').locator('.pill-online')).toBeVisible({ timeout: 8 * 60_000 })

  await page.goto('/journal')
  await expect(page.getByTestId('journal-row').filter({ hasText: name }).first()).toBeVisible()

  await stopAndDelete(page, name, slug)
})
