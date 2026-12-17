import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { createMemoryHistory, createRouter } from 'vue-router'
import { i18n } from '@/i18n'
import { installGuards, routes } from '@/router'
import { mockApi, type Handler } from '@/test/mockApi'
import App from '@/App.vue'

const serversApi: Record<string, Handler> = {
  'GET /api/servers': () => [200, []],
  'GET /api/servers/defaults': () => [200, { memoryMb: { vanilla: 2048 }, port: 25565 }],
}

async function mountAt(path: string, api: Record<string, Handler>) {
  const mock = mockApi({ ...serversApi, ...api })
  const router = createRouter({ history: createMemoryHistory(), routes })
  installGuards(router)
  await router.push(path).catch(() => {})
  await router.isReady()
  const wrapper = mount(App, { global: { plugins: [i18n, router] }, attachTo: document.body })
  await flushPromises()
  return { wrapper, router, ...mock }
}

const anonymous = {
  'GET /api/setup': (): [number, unknown] => [200, { needsSetup: false }],
  'GET /api/auth/me': (): [number, unknown] => [401, { error: { code: 'unauthenticated' } }],
}

describe('authentification', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    i18n.global.locale.value = 'fr'
  })
  afterEach(() => {
    vi.unstubAllGlobals()
    document.body.innerHTML = ''
  })

  it("garde : needsSetup → toute route mène à /setup", async () => {
    const { router } = await mountAt('/servers/survie', { 'GET /api/setup': () => [200, { needsSetup: true }] })
    expect(router.currentRoute.value.path).toBe('/setup')
  })

  it('garde : sans session → /login?next=…, puis retour après connexion', async () => {
    const { router, wrapper } = await mountAt('/servers/survie', {
      ...anonymous,
      'POST /api/auth/login': () => [200, { username: 'salim' }],
      'GET /api/servers/survie': () => [404, { error: { code: 'not_found' } }],
    })
    expect(router.currentRoute.value.fullPath).toBe('/login?next=/servers/survie')
    await wrapper.get('input[name="username"]').setValue('salim')
    await wrapper.get('input[name="password"]').setValue('long enough pw')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(router.currentRoute.value.path).toBe('/servers/survie')
  })

  it('setup : mot de passe de 9 caractères → message sous le champ, rien envoyé', async () => {
    const { wrapper, calls } = await mountAt('/setup', { 'GET /api/setup': () => [200, { needsSetup: true }] })
    await wrapper.get('input[name="code"]').setValue('ABCD-EFGH-JKLM')
    await wrapper.get('input[name="username"]').setValue('salim')
    await wrapper.get('input[name="password"]').setValue('123456789')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(wrapper.get('[data-test="error-password"]').text()).toContain('10 caractères')
    expect(calls.some((c) => c.method === 'POST')).toBe(false)
  })

  it('setup : réussite → tableau de bord', async () => {
    const { wrapper, router, calls } = await mountAt('/setup', {
      'GET /api/setup': () => [200, { needsSetup: true }],
      'POST /api/setup': () => [201, { username: 'salim' }],
    })
    await wrapper.get('input[name="code"]').setValue(' ABCD-EFGH-JKLM ')
    await wrapper.get('input[name="username"]').setValue('salim')
    await wrapper.get('input[name="password"]').setValue('long enough pw')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(calls.find((c) => c.method === 'POST')?.body).toEqual({ code: 'ABCD-EFGH-JKLM', username: 'salim', password: 'long enough pw' })
    expect(router.currentRoute.value.path).toBe('/')
  })

  it('setup : mauvais code d’installation → message sous le champ', async () => {
    const { wrapper, router } = await mountAt('/setup', {
      'GET /api/setup': () => [200, { needsSetup: true }],
      'POST /api/setup': () => [422, { error: { code: 'setup_code_invalid', field: 'code' } }],
    })
    expect(wrapper.text()).toContain('docker compose logs warden')
    await wrapper.get('input[name="code"]').setValue('AAAA')
    await wrapper.get('input[name="username"]').setValue('salim')
    await wrapper.get('input[name="password"]').setValue('long enough pw')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(wrapper.get('[data-test="error-code"]').text()).toContain('Code d’installation incorrect')
    expect(router.currentRoute.value.path).toBe('/setup')
  })

  it('login : invalid_credentials puis rate_limited → messages clairs', async () => {
    let n = 0
    const { wrapper } = await mountAt('/login', {
      ...anonymous,
      'POST /api/auth/login': () =>
        ++n === 1 ? [401, { error: { code: 'invalid_credentials' } }] : [429, { error: { code: 'rate_limited' } }],
    })
    await wrapper.get('input[name="username"]').setValue('salim')
    await wrapper.get('input[name="password"]').setValue('wrong wrong')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(wrapper.get('[data-test="form-error"]').text()).toBe('Identifiant ou mot de passe incorrect.')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(wrapper.get('[data-test="form-error"]').text()).toBe('Trop d’essais. Réessaie dans une minute.')
  })

  it('login : bouton SSO seulement quand il est activé', async () => {
    const off = await mountAt('/login', { ...anonymous, 'GET /api/auth/methods': () => [200, { sso: { enabled: false, name: 'Pocket ID' } }] })
    expect(off.wrapper.find('[data-test="sso-login"]').exists()).toBe(false)
    expect(off.wrapper.get('button[type="submit"]').classes()).toContain('btn-primary')
    off.wrapper.unmount()
    document.body.innerHTML = ''
    const on = await mountAt('/login', { ...anonymous, 'GET /api/auth/methods': () => [200, { sso: { enabled: true, name: 'Pocket ID' } }] })
    const link = on.wrapper.get('[data-test="sso-login"]')
    expect(link.text()).toBe('Se connecter avec Pocket ID')
    expect(link.attributes('href')).toBe('/api/auth/oidc/start')
    expect(on.wrapper.find('input[name="password"]').exists()).toBe(true)
    // One primary action: Pocket ID keeps the orange, the password button turns neutral.
    expect(on.wrapper.get('button[type="submit"]').classes()).toContain('btn-secondary')
  })

  it('login : erreur SSO traduite depuis l’adresse', async () => {
    const { wrapper } = await mountAt('/login?sso_error=sso_refused', {
      ...anonymous,
      'GET /api/auth/methods': () => [200, { sso: { enabled: true, name: 'Pocket ID' } }],
    })
    expect(wrapper.get('[data-test="form-error"]').text()).toContain('pas celui lié à Warden')
  })

  it('déconnexion : appelle /api/auth/logout puis /login', async () => {
    const { wrapper, router, calls } = await mountAt('/', {
      'GET /api/setup': () => [200, { needsSetup: false }],
      'GET /api/auth/me': () => [200, { username: 'salim' }],
      'POST /api/auth/logout': () => [204],
    })
    await wrapper.get('[data-test="user-menu"]').trigger('click')
    await wrapper.get('[data-test="logout"]').trigger('click')
    await flushPromises()
    expect(calls.some((c) => c.method === 'POST' && c.path === '/api/auth/logout')).toBe(true)
    expect(router.currentRoute.value.path).toBe('/login')
  })

  it('les écrans d’accès n’affichent ni la barre du haut ni la navigation', async () => {
    const { wrapper } = await mountAt('/login', anonymous)
    expect(wrapper.find('header.topbar').exists()).toBe(false)
    expect(wrapper.find('nav.bottombar').exists()).toBe(false)
  })
})
