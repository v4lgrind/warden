import { expect, test } from '@playwright/test'

test.describe('système en sombre', () => {
  test.use({ colorScheme: 'dark' })

  test('le thème suit le système, sans flash clair au chargement', async ({ page }) => {
    await page.goto('/')
    await expect(page.locator('html')).toHaveAttribute('data-theme', 'dark')
    const bg = await page.evaluate(() => getComputedStyle(document.body).backgroundColor)
    expect(bg).toBe('rgb(26, 24, 22)')
  })

  test('forcer le thème clair est mémorisé après rechargement', async ({ page }) => {
    await page.goto('/')
    await page.getByTestId('theme-light').click()
    await expect(page.locator('html')).toHaveAttribute('data-theme', 'light')
    await page.reload()
    await expect(page.locator('html')).toHaveAttribute('data-theme', 'light')
    await expect(page.getByTestId('theme-light')).toHaveAttribute('aria-pressed', 'true')
  })
})
