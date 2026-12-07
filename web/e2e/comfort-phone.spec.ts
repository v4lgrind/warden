import { expect, test } from '@playwright/test'
import { createOnline, stopAndDelete } from './helpers'

test.use({ locale: 'fr-FR' })

// J5 on the phone: who is online, a scheduled restart, a log alert.
test('joueurs en ligne, tâche planifiée et alerte de logs', async ({ page }) => {
  test.setTimeout(10 * 60_000)
  const [name, slug] = ['E2E Tel', 'e2e-tel']
  await createOnline(page, name, slug)

  await page.goto(`/servers/${slug}/players`)
  await expect(page.getByTestId('online-empty')).toHaveText('Personne n’est connecté pour l’instant.')

  await page.goto(`/servers/${slug}/config`)
  await page.getByTestId('config-tab-warden').click()
  await page.getByTestId('task-add').click()
  await page.getByTestId('task-form').getByRole('button', { name: 'Enregistrer' }).click()
  await expect(page.getByTestId('task')).toContainText('Redémarrage')
  await expect(page.getByTestId('task')).toContainText('chaque nuit à 4 h')

  await page.goto(`/servers/${slug}/logs`)
  await page.getByTestId('alert-add').click()
  await page.getByTestId('alert-name').fill('Arrivée')
  await page.getByTestId('alert-pattern').fill('joined the game')
  await page.getByTestId('alert-form').getByRole('button', { name: 'Enregistrer' }).click()
  await expect(page.getByTestId('log-alert')).toContainText('Arrivée')

  await stopAndDelete(page, name, slug)
})
