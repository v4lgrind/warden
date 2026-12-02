import { expect, test } from '@playwright/test'
import { ADMIN } from '../playwright.config'

test.use({ locale: 'fr-FR', storageState: { cookies: [], origins: [] } })

test('connexion : mauvais mot de passe, puis bon, puis déconnexion', async ({ page }) => {
  await page.goto('/')
  await expect(page).toHaveURL(/\/login$/)
  await page.locator('input[name=username]').fill(ADMIN.username)
  await page.locator('input[name=password]').fill('pas le bon mot de passe')
  await page.locator('button[type=submit]').click()
  await expect(page.getByTestId('form-error')).toHaveText('Identifiant ou mot de passe incorrect.')
  await page.locator('input[name=password]').fill(ADMIN.password)
  await page.locator('button[type=submit]').click()
  await expect(page).toHaveURL(/\/$/)
  await page.getByTestId('user-menu').click()
  await page.getByTestId('logout').click()
  await expect(page).toHaveURL(/\/login$/)
  await page.goto('/')
  await expect(page).toHaveURL(/\/login$/)
})

test('route profonde sans session → connexion puis retour à la route', async ({ page }) => {
  await page.goto('/servers/new')
  await expect(page).toHaveURL(/\/login\?next=\/servers\/new$/)
  await page.locator('input[name=username]').fill(ADMIN.username)
  await page.locator('input[name=password]').fill(ADMIN.password)
  await page.locator('button[type=submit]').click()
  await expect(page).toHaveURL(/:\d+\/servers\/new$/)
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('Créer un serveur')
})
