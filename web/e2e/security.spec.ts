import { expect, test } from '@playwright/test'
import { ADMIN } from '../playwright.config'

test.use({ locale: 'fr-FR' })

test('aucune page ne heurte la politique de sécurité (CSP)', async ({ page }) => {
  const refused: string[] = []
  page.on('console', (m) => {
    if (/content security policy/i.test(m.text())) refused.push(m.text())
  })
  const res = await page.goto('/')
  expect(res?.headers()['content-security-policy']).toContain("script-src 'self'")
  for (const path of ['/servers/new', '/backups', '/journal', '/settings']) {
    await page.goto(path)
    await expect(page.locator('h1')).toBeVisible()
  }
  expect(refused).toEqual([])
  // The listener does see refusals: an inline script must be blocked and reported.
  const ran = await page.evaluate(() => {
    const s = document.createElement('script')
    s.textContent = 'window.inlineRan = true'
    document.head.append(s)
    return 'inlineRan' in window
  })
  expect(ran).toBe(false)
  await expect.poll(() => refused.length).toBeGreaterThan(0)
})

// Its own session: the shared one must survive for the other tests.
test('changer le mot de passe déconnecte les autres appareils', async ({ browser, page: shared }) => {
  const NEW = 'un autre mot de passe'
  const signIn = async (password: string) => {
    const context = await browser.newContext({ locale: 'fr-FR', storageState: { cookies: [], origins: [] } })
    const page = await context.newPage()
    await page.goto('/login')
    await page.locator('input[name=username]').fill(ADMIN.username)
    await page.locator('input[name=password]').fill(password)
    await page.locator('button[type=submit]').click()
    await expect(page).toHaveURL(/\/$/)
    return page
  }
  const change = async (page: typeof shared, current: string, password: string) => {
    await page.goto('/settings')
    await page.locator('input[name=current]').fill(current)
    await page.locator('input[name=password]').fill(password)
    await page.getByTestId('account-save').click()
    await expect(page.getByTestId('account-message')).toContainText('Mot de passe changé')
  }
  const phone = await signIn(ADMIN.password)
  await shared.goto('/settings')
  await shared.context().request.get('/api/auth/me').then((r) => expect(r.status()).toBe(200))

  // From the shared session, so that it is the one kept.
  await change(shared, ADMIN.password, NEW)
  await phone.goto('/')
  await expect(phone).toHaveURL(/\/login$/)
  await signIn(NEW)
  await change(shared, NEW, ADMIN.password)
  await shared.goto('/')
  await expect(shared.getByTestId('user-menu')).toBeVisible()
})
