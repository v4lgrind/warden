import { ref } from 'vue'

export type ThemePref = 'auto' | 'light' | 'dark'
export type Theme = 'light' | 'dark'
export const THEME_PREFS: ThemePref[] = ['auto', 'light', 'dark']

const STORAGE_KEY = 'warden.theme'
// Must match --ground in tokens.css; colours the mobile browser chrome.
const CHROME: Record<Theme, string> = { light: '#f1eee9', dark: '#1a1816' }

export const themePref = ref<ThemePref>('auto')

export function resolveTheme(pref: ThemePref, systemDark: boolean): Theme {
  return pref === 'auto' ? (systemDark ? 'dark' : 'light') : pref
}

function systemQuery(): MediaQueryList | undefined {
  return typeof window.matchMedia === 'function' ? window.matchMedia('(prefers-color-scheme: dark)') : undefined
}

function apply(): void {
  const theme = resolveTheme(themePref.value, systemQuery()?.matches ?? false)
  document.documentElement.dataset.theme = theme
  document.querySelector('meta[name="theme-color"]')?.setAttribute('content', CHROME[theme])
}

function readStored(): ThemePref {
  try {
    const v = window.localStorage.getItem(STORAGE_KEY)
    return v === 'light' || v === 'dark' ? v : 'auto'
  } catch {
    return 'auto'
  }
}

/** Reads the saved choice, applies it, and follows the system while on "auto". */
export function initTheme(): void {
  themePref.value = readStored()
  apply()
  systemQuery()?.addEventListener('change', () => {
    if (themePref.value === 'auto') apply()
  })
}

export function setTheme(pref: ThemePref): void {
  themePref.value = pref
  try {
    window.localStorage.setItem(STORAGE_KEY, pref)
  } catch {
    /* not persisted: storage blocked */
  }
  apply()
}
