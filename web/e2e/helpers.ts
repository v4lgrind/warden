import { expect, type Page } from '@playwright/test'

export async function createOnline(page: Page, name: string, slug: string) {
  await page.goto('/servers/new')
  await page.locator('input[name=name]').fill(name)
  await page.locator('input[name=memory]').fill('1')
  await page.locator('input[name=eula]').check()
  await page.getByTestId('create-submit').click()
  await expect(page).toHaveURL(new RegExp(`/servers/${slug}$`))
  await expect(page.getByTestId('server-header').locator('.pill-online')).toBeVisible({ timeout: 6 * 60_000 })
}

export async function stopAndDelete(page: Page, name: string, slug: string) {
  await page.goto(`/servers/${slug}`)
  const header = page.getByTestId('server-header')
  await page.getByTestId('server-actions').getByRole('button', { name: 'Arrêter' }).click()
  await expect(header.locator('.pill-stopped')).toBeVisible({ timeout: 2 * 60_000 })
  await page.getByTestId('danger-open').click()
  await page.getByTestId('danger-name').fill(name)
  await page.getByTestId('danger-confirm').click()
  await expect(page).toHaveURL(/\/$/)
}
