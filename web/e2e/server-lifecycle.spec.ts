import { expect, test } from '@playwright/test'

test.use({ locale: 'fr-FR' })

// Real Docker and a real Minecraft server: the J1 "done" criterion.
test('créer un serveur Vanilla, attendre « En ligne », taper list, l’arrêter, le supprimer', async ({ page }) => {
  test.setTimeout(8 * 60_000)
  const name = 'E2E Vanilla'
  await page.goto('/servers/new')
  await page.locator('input[name=name]').fill(name)
  await page.locator('input[name=memory]').fill('1')
  await page.locator('input[name=eula]').check()
  await page.getByTestId('create-submit').click()
  await expect(page).toHaveURL(/\/servers\/e2e-vanilla$/)

  const header = page.getByTestId('server-header')
  await expect(header.locator('.pill-online')).toBeVisible({ timeout: 6 * 60_000 })

  await page.getByTestId('console-input').fill('list')
  await page.getByTestId('console-input').press('Enter')
  await expect(page.getByTestId('console')).toContainText('players online', { timeout: 15_000 })

  await page.getByTestId('server-actions').getByRole('button', { name: 'Arrêter' }).click()
  await expect(header.locator('.pill-stopped')).toBeVisible({ timeout: 2 * 60_000 })

  await page.getByTestId('danger-open').click()
  await page.getByTestId('danger-name').fill(name)
  await page.getByTestId('danger-confirm').click()
  await expect(page).toHaveURL(/\/$/)
  await expect(page.getByTestId('empty-state')).toBeVisible()
})
