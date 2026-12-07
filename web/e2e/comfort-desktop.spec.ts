import { execFileSync } from 'node:child_process'
import { createServer, type Server } from 'node:http'
import type { AddressInfo } from 'node:net'
import { expect, test } from '@playwright/test'
import { ADMIN } from '../playwright.config'
import { createOnline, stopAndDelete } from './helpers'
import { startPocketID, type PocketID } from './pocketid'

// Its own session: this journey signs out, the other tests keep theirs.
test.use({ locale: 'fr-FR', storageState: { cookies: [], origins: [] } })

interface DiscordMessage {
  content?: string
  embeds?: { title?: string; description?: string }[]
  allowed_mentions?: { parse?: string[] }
}

// A local stand-in for Discord: it keeps the webhook bodies it receives.
function fakeDiscord(): Promise<{ server: Server; url: string; got: DiscordMessage[] }> {
  const got: DiscordMessage[] = []
  const server = createServer((req, res) => {
    let body = ''
    req.on('data', (c) => (body += c))
    req.on('end', () => {
      try {
        got.push(JSON.parse(body) as DiscordMessage)
      } catch {
        /* not JSON: ignored */
      }
      res.writeHead(204).end()
    })
  })
  return new Promise((resolve) =>
    server.listen(0, '127.0.0.1', () => {
      const port = (server.address() as AddressInfo).port
      resolve({ server, url: `http://127.0.0.1:${port}/api/webhooks/1/e2e-token`, got })
    }),
  )
}

// The J5 "done" criterion: I sign in through Pocket ID and Discord tells me
// when the server crashes.
test('Pocket ID + Discord : connexion SSO, puis notification du crash', async ({ page, context, baseURL }) => {
  test.setTimeout(12 * 60_000)
  const discord = await fakeDiscord()
  let pid: PocketID | undefined
  try {
    pid = await startPocketID([`${baseURL}/api/auth/oidc/callback`])
    const alex = await pid.newUser('alex')

    // Signed in with the password first.
    await page.goto('/login')
    await page.locator('input[name=username]').fill(ADMIN.username)
    await page.locator('input[name=password]').fill(ADMIN.password)
    await page.locator('button[type=submit]').click()
    await expect(page).toHaveURL(/\/$/)

    // Settings: public address, then the provider.
    await page.goto('/settings')
    await page.getByTestId('setting-server.public_url').locator('input').fill(baseURL!)
    await page.getByTestId('general-save').click()
    await expect(page.getByTestId('sso-redirect')).toContainText(`${baseURL}/api/auth/oidc/callback`)
    await page.getByTestId('setting-oidc.enabled').locator('input').check()
    await page.getByTestId('setting-oidc.issuer').locator('input').fill(pid.issuer)
    await page.getByTestId('setting-oidc.client_id').locator('input').fill(pid.clientId)
    await page.getByTestId('setting-oidc.client_secret').locator('input').fill(pid.secret)
    await page.getByTestId('sso-save').click()
    await expect(page.getByTestId('setting-oidc.client_secret')).toContainText('Secret enregistré')

    // Link: Alex is signed in at Pocket ID (one-time access token, no passkey).
    await context.addCookies([await pid.sessionCookie(alex)])
    await page.getByTestId('sso-link').click()
    await expect(page).toHaveURL(/\/settings\?sso=linked$/)
    await expect(page.getByTestId('sso-message')).toContainText('Ton compte est lié')

    // A Discord destination, tested.
    await page.getByTestId('dest-add').click()
    await page.getByTestId('dest-name').fill('Discord e2e')
    await page.getByTestId('dest-url').fill(discord.url)
    await page.getByTestId('dest-test').click()
    await expect(page.getByTestId('dest-test-result')).toContainText('Message envoyé')
    expect(discord.got.at(-1)?.embeds?.[0]?.title).toBe('Test de Warden')
    await page.getByTestId('dest-form').getByRole('button', { name: 'Enregistrer' }).click()
    await expect(page.getByTestId('destination')).toContainText('Discord e2e')

    // Sign out, then back in with Pocket ID.
    await page.getByTestId('user-menu').click()
    await page.getByTestId('logout').click()
    await expect(page).toHaveURL(/\/login$/)
    await page.getByTestId('sso-login').click()
    await expect(page).toHaveURL(new RegExp(`^${baseURL}/$`))

    // A real crash reaches Discord, with the server's name and no mention.
    const [name, slug] = ['E2E Confort', 'e2e-confort']
    await createOnline(page, name, slug)
    const before = discord.got.length
    execFileSync('docker', ['kill', '-s', 'KILL', `warden-${slug}`])
    await expect.poll(() => discord.got.slice(before).find((m) => m.embeds?.[0]?.title?.includes(name)), { timeout: 2 * 60_000 }).toBeTruthy()
    const crash = discord.got.slice(before).find((m) => m.embeds?.[0]?.title?.includes(name))!
    expect(crash.embeds?.[0]?.title).toContain('planté')
    expect(crash.allowed_mentions?.parse).toEqual([])
    expect(JSON.stringify(crash)).not.toContain('@everyone')

    await expect(page.getByTestId('server-header').locator('.pill-online')).toBeVisible({ timeout: 6 * 60_000 })
    await stopAndDelete(page, name, slug)
  } finally {
    pid?.stop()
    discord.server.close()
  }
})
