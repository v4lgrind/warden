import { expect, test } from '@playwright/test'
import { createOnline, stopAndDelete } from './helpers'

test.use({ locale: 'fr-FR' })

// The J2 "done" criterion: configure a real server from a phone, restart it, and see the values in game.
test('téléphone : difficulté et joueurs max changés, redémarrage, valeurs effectives', async ({ page }) => {
  test.setTimeout(12 * 60_000)
  const [name, slug] = ['E2E Config', 'e2e-config']
  await createOnline(page, name, slug)

  await page.goto(`/servers/${slug}/config`)
  await page.locator('[data-field=difficulty] select').selectOption('hard')
  await page.locator('[data-field=max-players] input').fill('7')
  await expect(page.getByTestId('save-bar')).toContainText('2 changements')
  await expect(page.getByTestId('server-actions')).toBeHidden() // the save bar takes the thumb rail
  await page.getByTestId('save-submit').click()
  await expect(page.getByTestId('save-bar')).toBeHidden()

  const banner = page.getByTestId('restart-banner')
  await expect(banner).toContainText('prochain démarrage')
  await banner.getByRole('button', { name: 'Redémarrer maintenant' }).click()
  await expect(banner).toBeHidden({ timeout: 6 * 60_000 })
  await expect(page.getByTestId('server-header').locator('.pill-online')).toBeVisible({ timeout: 6 * 60_000 })

  await page.reload()
  await expect(page.locator('[data-field=difficulty] select')).toHaveValue('hard')
  await expect(page.locator('[data-field=max-players] input')).toHaveValue('7')

  // In game: the running server reports the new limit.
  await page.goto(`/servers/${slug}`)
  await page.getByTestId('console-input').fill('list')
  await page.getByTestId('console-input').press('Enter')
  await expect(page.getByTestId('console')).toContainText('max of 7 players', { timeout: 15_000 })

  await stopAndDelete(page, name, slug)
})
