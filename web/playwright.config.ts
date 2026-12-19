import { mkdtempSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import process from 'node:process'
import { defineConfig, devices } from '@playwright/test'

const PORT = 8099
export const ADMIN = { username: 'admin', password: 'e2e password 123' }
export const AUTH_STATE = 'e2e/.auth/admin.json'
// Warden's data dir, fresh each run. Set once in the runner: its workers inherit
// it, so a test can copy a jar into a server's mods folder, as an admin would.
process.env.E2E_DATA_DIR ??= mkdtempSync(join(tmpdir(), 'warden-e2e-'))
export const DATA_DIR = process.env.E2E_DATA_DIR
/** Warden's output: the setup code is read there, as an admin would. */
export const WARDEN_LOG = join(DATA_DIR, 'warden.log')
/** REAL_APIS=1 (CI on main and at night): the real Modrinth and Mojang. Otherwise fakes, so reruns spend no rate limit. */
export const REAL_APIS = process.env.REAL_APIS === '1'
// shortcut: the default Docker bridge address, which Warden and its server containers both reach; set E2E_BRIDGE_IP when Docker uses another.
const BRIDGE = process.env.E2E_BRIDGE_IP ?? '172.17.0.1'
/** The Modrinth API the journeys use: the fake (internal/fakemodrinth) unless REAL_APIS=1. */
export const MODRINTH_API = REAL_APIS ? 'https://api.modrinth.com' : `http://${BRIDGE}:8097`

// End-to-end tests run against the real Go binary (embedded build, real Docker)
// with a brand-new data directory, so the first test of the run goes through setup.
export default defineConfig({
  testDir: './e2e',
  timeout: 30_000,
  expect: { timeout: 5_000 },
  forbidOnly: !!process.env.CI,
  // No retry: the server left by the first try keeps its name, so a second one cannot pass.
  retries: 0,
  // One Warden, one admin, shared servers: run tests one at a time.
  workers: 1,
  fullyParallel: false,
  reporter: process.env.CI ? [['list'], ['html', { open: 'never' }]] : 'list',
  use: {
    baseURL: `http://127.0.0.1:${PORT}`,
    trace: 'retain-on-failure',
    testIdAttribute: 'data-test',
  },
  projects: [
    { name: 'setup', testMatch: /global\.setup\.ts/ },
    {
      name: 'desktop',
      use: { ...devices['Desktop Chrome'], viewport: { width: 1440, height: 900 }, storageState: AUTH_STATE },
      dependencies: ['setup'],
      testIgnore: /config-phone|exploitation-phone|mods-phone|comfort-phone/,
    },
    {
      name: 'mobile',
      use: { ...devices['Pixel 7'], viewport: { width: 390, height: 844 }, storageState: AUTH_STATE },
      dependencies: ['setup'],
      // Docker journeys run once: the J1 lifecycle, J2 files/players and the J3 crash on desktop;
      // J2 configuration, J3 backups and J4 mods on the phone; the J4 version change on desktop;
      // J5: the SSO + Discord criterion on desktop, players/tasks/alerts on the phone.
      // J6: pinned versions, an update and the compatibility report on desktop.
      testIgnore: /server-lifecycle|config-desktop|exploitation-desktop|version-desktop|comfort-desktop|mods-updates/,
    },
  ],
  webServer: [
    ...(REAL_APIS
      ? []
      : [
          {
            command: `cd .. && go run ./internal/fakemodrinth/serve -addr ${BRIDGE}:8097`,
            url: `${MODRINTH_API}/v2/project/chunky`,
            reuseExistingServer: false,
            timeout: 120_000,
          },
        ]),
    {
      // Fresh data dir each run; Minecraft runs as the current user so it can write it (CI runners are not UID 1000).
      command: [
        'npm run build',
        'cd ..',
        'go build -o bin/warden ./cmd/warden',
        `WARDEN_DATA_DIR=${DATA_DIR} WARDEN_SERVER_LISTEN=127.0.0.1:${PORT} WARDEN_PORTS_MIN=25640 WARDEN_PORTS_MAX=25660 ` +
          `${REAL_APIS ? '' : `WARDEN_MODRINTH_URL=${MODRINTH_API} `}` +
          `WARDEN_DATA_UID=$(id -u) WARDEN_DATA_GID=$(id -g) ./bin/warden 2>&1 | tee ${WARDEN_LOG}`,
      ].join(' && '),
      url: `http://127.0.0.1:${PORT}/api/health`,
      reuseExistingServer: false,
      timeout: 180_000,
    },
  ],
})
