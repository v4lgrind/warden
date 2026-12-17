import { readFileSync } from 'node:fs'
import { expect, test as setup } from '@playwright/test'
import { ADMIN, AUTH_STATE, WARDEN_LOG } from '../playwright.config'

// First launch on a fresh data dir: every route leads to setup; creating the
// admin signs in and lands on the dashboard. The session is saved for the other tests.
setup('premier lancement : création du compte admin', async ({ page }) => {
  await page.goto('/servers/anything')
  await expect(page).toHaveURL(/\/setup$/)
  await page.locator('input[name=code]').fill('AAAA-AAAA-AAAA')
  await page.locator('input[name=username]').fill(ADMIN.username)
  await page.locator('input[name=password]').fill('123456789')
  await page.locator('button[type=submit]').click()
  await expect(page.getByTestId('error-password')).toBeVisible()
  await page.locator('input[name=password]').fill(ADMIN.password)
  await page.locator('button[type=submit]').click()
  await expect(page.getByTestId('error-code')).toBeVisible()
  const code = /setup code: (\S+)/.exec(readFileSync(WARDEN_LOG, 'utf8'))?.[1] ?? ''
  await page.locator('input[name=code]').fill(code)
  await page.locator('button[type=submit]').click()
  await expect(page).toHaveURL(/\/$/)
  await page.context().storageState({ path: AUTH_STATE })
})
