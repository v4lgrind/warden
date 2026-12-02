import { createI18n } from 'vue-i18n'
import fr from './locales/fr.json'
import en from './locales/en.json'

export type Locale = 'fr' | 'en'
export const LOCALES: Locale[] = ['fr', 'en']
const STORAGE_KEY = 'warden.locale'

function isLocale(v: string | null): v is Locale {
  return v === 'fr' || v === 'en'
}

/** A stored choice wins; otherwise the first browser language we support; otherwise English. */
export function detectLocale(stored: string | null, navigatorLangs: readonly string[]): Locale {
  if (isLocale(stored)) return stored
  for (const lang of navigatorLangs) {
    const base = lang.toLowerCase().split('-')[0] ?? ''
    if (isLocale(base)) return base
  }
  return 'en'
}

const initial =
  typeof window === 'undefined'
    ? 'en'
    : detectLocale(window.localStorage.getItem(STORAGE_KEY), window.navigator.languages ?? [])

export const i18n = createI18n({
  legacy: false,
  locale: initial,
  fallbackLocale: 'en',
  messages: { fr, en },
})

export function setLocale(l: Locale): void {
  i18n.global.locale.value = l
  window.localStorage.setItem(STORAGE_KEY, l)
  document.documentElement.lang = l
}
