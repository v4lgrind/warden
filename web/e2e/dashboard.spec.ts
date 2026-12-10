import { expect, test } from '@playwright/test'

test.use({ locale: 'fr-FR' })

test('le tableau de bord se charge en français quand le navigateur est en fr-FR', async ({ page }) => {
  await page.goto('/')
  await expect(page.locator('html')).toHaveAttribute('lang', 'fr')
  await expect(page.getByTestId('empty-state')).toContainText("Aucun serveur pour l'instant.")
})

test('bascule en anglais puis conserve le choix après rechargement', async ({ page }) => {
  await page.goto('/')
  await page.getByTestId('locale-en').click()
  await expect(page.getByTestId('empty-state')).toContainText('No servers yet.')
  await page.reload()
  await expect(page.getByTestId('empty-state')).toContainText('No servers yet.')
})

test('rafraîchir une route profonde garde la page (repli SPA)', async ({ page }) => {
  await page.goto('/servers/new')
  await page.reload()
  await expect(page.locator('select[name=version]')).toBeVisible()
})

test('pas de défilement horizontal, en FR et en EN', async ({ page }) => {
  // The project's own width, then the smallest common phone (360 px) on the mobile project.
  const sizes = [page.viewportSize()!]
  if (sizes[0].width < 720) sizes.push({ width: 360, height: sizes[0].height })
  for (const size of sizes) {
    await page.setViewportSize(size)
    for (const path of ['/', '/servers/new', '/backups']) {
      for (const lang of ['fr', 'en']) {
        await page.goto(path)
        await page.getByTestId(`locale-${lang}`).click()
        // A phone widens its layout to fit wide content (innerWidth grows with it): compare to the screen.
        const width = await page.evaluate(() => document.documentElement.scrollWidth)
        expect(width, `${path} (${lang}) at ${size.width} px`).toBeLessThanOrEqual(size.width)
      }
    }
  }
})

test('route inconnue → page introuvable', async ({ page }) => {
  await page.goto('/nimporte/quoi')
  await expect(page.getByTestId('not-found')).toBeVisible()
  await page.goto('/servers/nope')
  await expect(page.getByTestId('not-found')).toBeVisible()
})
