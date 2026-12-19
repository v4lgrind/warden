import { REAL_APIS } from '../playwright.config'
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

// offlineUnlessRealApis restarts an online server in offline mode (online-mode=false), unless REAL_APIS=1:
// player names then resolve without Mojang's profile API, which rate-limits CI runners.
export async function offlineUnlessRealApis(page: Page, slug: string) {
  if (REAL_APIS) return
  const headers = { 'X-Warden': '1', Origin: new URL(page.url()).origin }
  const patch = await page.request.patch(`/api/servers/${slug}/config`, { headers, data: { changes: { 'online-mode': 'false' } } })
  expect(patch.ok(), await patch.text()).toBe(true)
  expect((await page.request.post(`/api/servers/${slug}/restart`, { headers })).ok()).toBe(true)
  await page.goto(`/servers/${slug}`)
  const online = page.getByTestId('server-header').locator('.pill-online')
  await expect(online).toBeHidden({ timeout: 60_000 })
  await expect(online).toBeVisible({ timeout: 6 * 60_000 })
}
