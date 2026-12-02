import { expect, test } from '@playwright/test'
import { ADMIN } from '../playwright.config'

test.use({ locale: 'fr-FR', storageState: { cookies: [], origins: [] } })

test('connexion : mauvais mot de passe, puis bon, puis déconnexion', async ({ page }) => {
  await page.goto('/')
  await expect(page).toHaveURL(/\/login$/)
  await page.fill('input[name=username]', ADMIN.username)
  await page.fill('input[name=password]', 'pas le bon mot de passe')
  await page.click('button[type=submit]')
  await expect(page.getByTestId('form-error')).toHaveText('Identifiant ou mot de passe incorrect.')
  await page.fill('input[name=password]', ADMIN.password)
  await page.click('button[type=submit]')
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
  await page.fill('input[name=username]', ADMIN.username)
  await page.fill('input[name=password]', ADMIN.password)
  await page.click('button[type=submit]')
  await expect(page).toHaveURL(/\/servers\/new$/)
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('Créer un serveur')
})
