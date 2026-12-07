import { execFileSync } from 'node:child_process'
import { randomBytes } from 'node:crypto'
import { createServer } from 'node:net'

// Pocket ID in Docker for the SSO tests, driven without a browser or a
// passkey (facts: internal/auth/testdata/POCKETID.md).
export const POCKET_ID_IMAGE = 'ghcr.io/pocket-id/pocket-id:v2.19.3'

export interface PocketID {
  issuer: string
  clientId: string
  secret: string
  /** Creates an account; returns its id (the id_token's sub). */
  newUser(username: string): Promise<string>
  /** A signed-in session cookie for the browser (one-time access token). */
  sessionCookie(userId: string): Promise<{ name: string; value: string; url: string }>
  stop(): void
}

const random = (n: number) => randomBytes(n).toString('hex')

function freePort(): Promise<number> {
  return new Promise((resolve, reject) => {
    const srv = createServer()
    srv.listen(0, '127.0.0.1', () => {
      const addr = srv.address()
      srv.close(() => (addr && typeof addr === 'object' ? resolve(addr.port) : reject(new Error('no port'))))
    })
  })
}

export async function startPocketID(callbackURLs: string[]): Promise<PocketID> {
  const port = await freePort()
  const name = `warden-e2e-pocketid-${random(4)}`
  const issuer = `http://localhost:${port}`
  const apiKey = random(16)
  execFileSync('docker', [
    'run', '-d', '--name', name, '-p', `127.0.0.1:${port}:1411`,
    '-e', `APP_URL=${issuer}`, '-e', `ENCRYPTION_KEY=${random(16)}`, '-e', `STATIC_API_KEY=${apiKey}`,
    '-e', 'ANALYTICS_DISABLED=true', '-e', 'VERSION_CHECK_DISABLED=true', '--label', 'warden.test=true',
    POCKET_ID_IMAGE,
  ])
  const stop = () => {
    try {
      execFileSync('docker', ['rm', '-f', name], { stdio: 'ignore' })
    } catch {
      /* already gone */
    }
  }
  const deadline = Date.now() + 60_000
  for (;;) {
    const ok = await fetch(`${issuer}/.well-known/openid-configuration`).then((r) => r.ok, () => false)
    if (ok) break
    if (Date.now() > deadline) {
      stop()
      throw new Error('Pocket ID did not start')
    }
    await new Promise((r) => setTimeout(r, 300))
  }
  const api = async <T>(path: string, body: unknown): Promise<T> => {
    const r = await fetch(issuer + path, {
      method: 'POST',
      headers: { 'X-API-KEY': apiKey, 'Content-Type': 'application/json' },
      body: JSON.stringify(body),
    })
    if (!r.ok) throw new Error(`POST ${path}: ${r.status}`)
    return (await r.json()) as T
  }
  // skipConsent: the browser lands back on Warden without Pocket ID's consent screen.
  const client = await api<{ id: string; createdSecret: { secret: string } }>('/api/oidc/clients', {
    name: 'Warden', callbackURLs, isPublic: false, skipConsent: true,
  })
  return {
    issuer,
    clientId: client.id,
    secret: client.createdSecret.secret,
    async newUser(username) {
      const u = await api<{ id: string }>('/api/users', {
        username, email: `${username}@example.org`, firstName: username, lastName: 'Test',
      })
      return u.id
    },
    async sessionCookie(userId) {
      const { token } = await api<{ token: string }>(`/api/users/${userId}/one-time-access-token`, {})
      const r = await fetch(`${issuer}/api/one-time-access-token/${token}`, { method: 'POST' })
      const set = r.headers.getSetCookie().find((c) => c.startsWith('access_token='))
      if (!set) throw new Error(`no session cookie (${r.status})`)
      return { name: 'access_token', value: set.slice('access_token='.length).split(';')[0]!, url: issuer }
    },
    stop,
  }
}
