import { expect, test } from '@playwright/test'
import { createTyped, stopAndDelete } from './helpers'

test.use({ locale: 'fr-FR' })

// The J4 "done" criterion, phone half: find a mod on Modrinth, add it, restart,
// and see it running with the dependency the image fetched.
test('téléphone : chercher et ajouter un mod, redémarrer, le voir tourner', async ({ page }) => {
  test.setTimeout(20 * 60_000)
  const [name, slug] = ['E2E Mods', 'e2e-mods']
  // A pinned version: a brand-new Minecraft release has no Chunky build for weeks.
  await createTyped(page, { name, slug, type: 'fabric', version: '26.3', memoryGb: '2' })
  await expect(page.getByTestId('server-sub')).toContainText('aucun mod')
  await page.getByTestId('add-mods').click()
  await expect(page).toHaveURL(new RegExp(`/servers/${slug}/mods$`))

  await page.locator('#mod-search').fill('chunky')
  await page.locator('#mod-search').press('Enter')
  const hit = page.getByTestId('search-hit').filter({ hasText: 'Chunky' }).first()
  await expect(hit).toBeVisible({ timeout: 30_000 })
  await hit.getByTestId('add-hit').click()
  await expect(hit).toContainText('Ajouté')

  const entry = page.getByTestId('entry').filter({ hasText: 'Chunky' })
  await expect(entry).toContainText('au prochain démarrage')
  const banner = page.getByTestId('restart-banner')
  await expect(banner).toContainText('Chunky')
  await banner.getByRole('button').click()

  // The restart takes the server out of "online" first; the tab updates by itself once it is back.
  const online = page.getByTestId('server-header').locator('.pill-online')
  await expect(online).toBeHidden({ timeout: 60_000 })
  await expect(online).toBeVisible({ timeout: 8 * 60_000 })
  const running = page.getByRole('region', { name: 'Ce qui tourne' })
  await expect(running.locator('[data-group=entry] [data-test=mod-row]')).toContainText('Chunky')
  await expect(running.locator('[data-group=dependency] [data-test=mod-row]')).toContainText('Dépendance de Chunky')
  await expect(entry).not.toContainText('au prochain démarrage')
  await expect(page.getByTestId('server-sub')).toContainText('2 mods')

  await stopAndDelete(page, name, slug)
})
