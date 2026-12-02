import { expect, test, type Page } from '@playwright/test'

test.use({ locale: 'fr-FR' })

async function expectNoHorizontalOverflow(page: Page) {
  const overflow = await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth)
  expect(overflow).toBeLessThanOrEqual(0)
}

test('le tableau de bord se charge en français quand le navigateur est en fr-FR', async ({ page }) => {
  await page.goto('/')
  await expect(page.getByTestId('fleet-summary')).toContainText('9 joueurs connectés.')
  await expect(page.locator('html')).toHaveAttribute('lang', 'fr')
})

test('bascule en anglais puis conserve le choix après rechargement', async ({ page }) => {
  await page.goto('/')
  await page.getByTestId('locale-en').click()
  await expect(page.getByTestId('fleet-summary')).toContainText('9 players online.')
  await page.reload()
  await expect(page.getByTestId('fleet-summary')).toContainText('9 players online.')
})

test('ouvre la page serveur depuis une carte, puis rafraîchit la route profonde', async ({ page }) => {
  await page.goto('/')
  await page.getByRole('link', { name: 'Survie' }).click()
  await expect(page).toHaveURL(/\/servers\/survie$/)
  await expect(page.getByRole('heading', { level: 1, name: 'Survie' })).toBeVisible()
  await page.reload()
  await expect(page.getByRole('heading', { level: 1, name: 'Survie' })).toBeVisible()
})

test('pas de défilement horizontal, en FR et en EN', async ({ page }) => {
  for (const path of ['/', '/servers/dimanche', '/servers/modded-create']) {
    for (const lang of ['fr', 'en']) {
      await page.goto(path)
      await page.getByTestId(`locale-${lang}`).click()
      await expectNoHorizontalOverflow(page)
    }
  }
})

test('route inconnue → page introuvable', async ({ page }) => {
  await page.goto('/nimporte/quoi')
  await expect(page.getByTestId('not-found')).toBeVisible()
  await page.goto('/servers/nope')
  await expect(page.getByTestId('not-found')).toBeVisible()
})
