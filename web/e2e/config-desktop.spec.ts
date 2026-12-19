import { expect, test } from '@playwright/test'
import { createOnline, offlineUnlessRealApis, stopAndDelete } from './helpers'

test.use({ locale: 'fr-FR' })

test('bureau : liste blanche avec un vrai pseudo, éditeur qui refuse une erreur de syntaxe', async ({ page }) => {
  test.setTimeout(10 * 60_000)
  const [name, slug] = ['E2E Joueurs', 'e2e-joueurs']
  await createOnline(page, name, slug)
  await offlineUnlessRealApis(page, slug)

  await page.goto(`/servers/${slug}/players`)
  await expect(page.getByTestId('lists-effect')).toContainText('immédiatement')
  const whitelist = page.locator('[data-list=whitelist]')
  await whitelist.locator('input[name=name]').fill('Notch')
  await whitelist.getByRole('button', { name: 'Ajouter' }).click()
  await expect(whitelist.getByTestId('remove-Notch')).toBeVisible({ timeout: 15_000 })
  await whitelist.getByTestId('remove-Notch').click()
  await expect(whitelist).toContainText('Personne', { timeout: 15_000 })

  await page.goto(`/servers/${slug}/config`)
  await page.getByTestId('config-tab-files').click()
  await page.getByTestId('file-filter').fill('ops.json')
  await page.getByTestId('file-item').first().click()
  const editor = page.locator('.cm-content')
  await expect(editor).toBeVisible()
  await editor.click()
  await page.keyboard.press('ControlOrMeta+a')
  await page.keyboard.insertText('[\n  {\n  oops\n]')
  await page.getByTestId('save-submit').click()
  await expect(page.getByTestId('file-error')).toContainText('Erreur de syntaxe ligne')
  await expect(page.locator('.cm-error-line')).toHaveCount(1)
  await page.getByTestId('save-cancel').click()
  await expect(page.getByTestId('save-bar')).toBeHidden()

  await stopAndDelete(page, name, slug)
})
