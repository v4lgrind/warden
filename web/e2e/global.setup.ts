import { expect, test as setup } from '@playwright/test'
import { ADMIN, AUTH_STATE } from '../playwright.config'

// First launch on a fresh data dir: every route leads to setup; creating the
// admin signs in and lands on the dashboard. The session is saved for the other tests.
setup('premier lancement : création du compte admin', async ({ page }) => {
  await page.goto('/servers/anything')
  await expect(page).toHaveURL(/\/setup$/)
  await page.fill('input[name=username]', ADMIN.username)
  await page.fill('input[name=password]', '123456789')
  await page.click('button[type=submit]')
  await expect(page.getByTestId('error-password')).toBeVisible()
  await page.fill('input[name=password]', ADMIN.password)
  await page.click('button[type=submit]')
  await expect(page).toHaveURL(/\/$/)
  await page.context().storageState({ path: AUTH_STATE })
})
