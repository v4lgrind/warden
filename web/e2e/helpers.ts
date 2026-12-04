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

// createTyped creates a server of a given type (and version) and waits until it is online.
export async function createTyped(page: Page, o: { name: string; slug: string; type: string; version?: string; memoryGb: string }) {
  await page.goto('/servers/new')
  await page.locator(`input[name=type][value=${o.type}]`).check({ force: true })
  if (o.version) {
    await expect(page.locator(`select[name=version] option[value="${o.version}"]`)).toBeAttached()
    await page.locator('select[name=version]').selectOption(o.version)
  }
  await page.locator('input[name=name]').fill(o.name)
  await page.locator('input[name=memory]').fill(o.memoryGb)
  await page.locator('input[name=eula]').check()
  await page.getByTestId('create-submit').click()
  await expect(page).toHaveURL(new RegExp(`/servers/${o.slug}$`))
  await expect(page.getByTestId('server-header').locator('.pill-online')).toBeVisible({ timeout: 8 * 60_000 })
}
