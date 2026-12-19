import { writeFileSync } from 'node:fs'
import { join } from 'node:path'
import process from 'node:process'
import { expect, test } from '@playwright/test'
import { MODRINTH_API } from '../playwright.config'
import { createTyped, stopAndDelete } from './helpers'

test.use({ locale: 'fr-FR' })

// An older Chunky release for Minecraft 26.3, straight from Modrinth (or its fake).
async function olderChunky(): Promise<{ file: string; bytes: Buffer }> {
  const q = new URLSearchParams({ loaders: '["fabric"]', game_versions: '["26.3"]' })
  const res = await fetch(`${MODRINTH_API}/v2/project/chunky/version?${q}`, { headers: { 'User-Agent': 'warden-e2e' } })
  const versions = ((await res.json()) as { version_type: string; files: { url: string; filename: string; primary: boolean }[] }[]).filter(
    (v) => v.version_type === 'release',
  )
  expect(versions.length, 'Chunky needs two releases for 26.3').toBeGreaterThan(1)
  const f = versions[1]!.files.find((x) => x.primary) ?? versions[1]!.files[0]!
  return { file: f.filename, bytes: Buffer.from(await (await fetch(f.url)).arrayBuffer()) }
}

// The J6 criterion, Modrinth half: the version Warden pins is shown, a jar
// copied by hand is recognised with its update and handed over to Warden in
// one click, and a version change says what happens to each mod.
test('bureau : version figée, jar reconnu mis à jour en un clic, rapport de compatibilité', async ({ page }) => {
  test.setTimeout(20 * 60_000)
  const [name, slug] = ['E2E MAJ', 'e2e-maj']
  await createTyped(page, { name, slug, type: 'fabric', version: '26.3', memoryGb: '2' })
  await page.goto(`/servers/${slug}/mods`)

  await page.locator('#mod-search').fill('lithium')
  await page.locator('#mod-search').press('Enter')
  const hit = page.getByTestId('search-hit').filter({ hasText: 'Lithium' }).first()
  await expect(hit).toBeVisible({ timeout: 30_000 })
  await hit.getByTestId('add-hit').click()
  await expect(hit).toContainText('Ajouté')
  const lithium = page.getByTestId('entry').filter({ hasText: 'Lithium' })
  await expect(lithium.getByTestId('entry-version')).toContainText('26.3')

  // Copied by hand, as an admin would over SFTP.
  const chunky = await olderChunky()
  // The runner sets E2E_DATA_DIR (playwright.config.ts) and starts Warden on it.
  writeFileSync(join(process.env.E2E_DATA_DIR!, 'servers', slug, 'data', 'mods', chunky.file), chunky.bytes)
  await page.reload()
  await page.getByTestId('check-now').click()
  const row = page.locator(`[data-file="${chunky.file}"]`)
  await expect(row.getByTestId('mod-project')).toHaveText('Reconnu sur Modrinth', { timeout: 60_000 })
  await expect(row.getByTestId('mod-update')).toContainText('Mise à jour')
  await row.getByTestId('mod-adopt').click()
  await page.getByRole('group').getByTestId('confirm-ok').click()
  await expect(page.getByTestId('entry').filter({ hasText: 'Chunky' })).toContainText('au prochain démarrage')
  await expect(page.locator(`[data-file="${chunky.file}.disabled"]`)).toBeVisible()

  await page.goto(`/servers/${slug}/config?tab=warden`)
  await page.getByTestId('version-change').click()
  await page.locator('select[name=target-version]').selectOption('26.4')
  await page.getByTestId('version-preview').click()
  const report = page.getByTestId('version-mods')
  await expect(report).toBeVisible({ timeout: 60_000 })
  await expect(report.getByTestId('compat-line').filter({ hasText: 'Lithium' })).toContainText(/passera en|pas de version compatible/)
  await expect(report.getByTestId('compat-line').filter({ hasText: 'Chunky' })).toContainText(/passera en|pas de version compatible/)

  await stopAndDelete(page, name, slug)
})
