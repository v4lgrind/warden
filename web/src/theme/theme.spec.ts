import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

function mockSystemDark(initial: boolean) {
  const listeners: ((e: { matches: boolean }) => void)[] = []
  const mql = {
    matches: initial,
    addEventListener: (_: string, cb: (e: { matches: boolean }) => void) => listeners.push(cb),
    removeEventListener: () => {},
  }
  vi.stubGlobal('matchMedia', () => mql)
  return (dark: boolean) => {
    mql.matches = dark
    listeners.forEach((cb) => cb({ matches: dark }))
  }
}

async function load() {
  vi.resetModules()
  return import('./index')
}

describe('theme', () => {
  beforeEach(() => {
    window.localStorage.clear()
    delete document.documentElement.dataset.theme
  })
  afterEach(() => {
    vi.unstubAllGlobals()
    vi.restoreAllMocks()
  })

  it.each([
    ['auto', false, 'light'],
    ['auto', true, 'dark'],
    ['light', true, 'light'],
    ['dark', false, 'dark'],
  ] as const)('resolveTheme(%s, système sombre=%s) → %s', async (pref, systemDark, expected) => {
    const { resolveTheme } = await load()
    expect(resolveTheme(pref, systemDark)).toBe(expected)
  })

  it('par défaut, suit le système', async () => {
    mockSystemDark(true)
    const { initTheme, themePref } = await load()
    initTheme()
    expect(themePref.value).toBe('auto')
    expect(document.documentElement.dataset.theme).toBe('dark')
  })

  it('en auto, suit un changement du système en direct', async () => {
    const setSystem = mockSystemDark(false)
    const { initTheme } = await load()
    initTheme()
    expect(document.documentElement.dataset.theme).toBe('light')
    setSystem(true)
    expect(document.documentElement.dataset.theme).toBe('dark')
  })

  it('un choix explicite est appliqué, mémorisé et ignore le système', async () => {
    const setSystem = mockSystemDark(false)
    const { initTheme, setTheme } = await load()
    initTheme()
    setTheme('dark')
    expect(document.documentElement.dataset.theme).toBe('dark')
    expect(window.localStorage.getItem('warden.theme')).toBe('dark')
    setSystem(false)
    expect(document.documentElement.dataset.theme).toBe('dark')
  })

  it('relit le choix mémorisé au démarrage', async () => {
    mockSystemDark(true)
    window.localStorage.setItem('warden.theme', 'light')
    const { initTheme, themePref } = await load()
    initTheme()
    expect(themePref.value).toBe('light')
    expect(document.documentElement.dataset.theme).toBe('light')
  })

  it('fonctionne sans matchMedia ni stockage', async () => {
    vi.stubGlobal('matchMedia', undefined)
    vi.spyOn(Storage.prototype, 'getItem').mockImplementation(() => {
      throw new DOMException('blocked', 'SecurityError')
    })
    vi.spyOn(Storage.prototype, 'setItem').mockImplementation(() => {
      throw new DOMException('blocked', 'SecurityError')
    })
    const { initTheme, setTheme } = await load()
    expect(() => initTheme()).not.toThrow()
    expect(document.documentElement.dataset.theme).toBe('light')
    expect(() => setTheme('dark')).not.toThrow()
    expect(document.documentElement.dataset.theme).toBe('dark')
  })
})
