import { describe, expect, it } from 'vitest'
import fr from './locales/fr.json'
import en from './locales/en.json'
import { detectLocale } from './index'

function flatten(obj: Record<string, unknown>, prefix = ''): Record<string, unknown> {
  return Object.entries(obj).reduce<Record<string, unknown>>((acc, [k, v]) => {
    const key = prefix ? `${prefix}.${k}` : k
    if (v && typeof v === 'object') Object.assign(acc, flatten(v as Record<string, unknown>, key))
    else acc[key] = v
    return acc
  }, {})
}

describe('locales', () => {
  it('fr et en ont exactement les mêmes clés', () => {
    expect(Object.keys(flatten(fr)).sort()).toEqual(Object.keys(flatten(en)).sort())
  })

  it('aucune valeur vide', () => {
    for (const [lang, messages] of [['fr', fr], ['en', en]] as const) {
      for (const [key, value] of Object.entries(flatten(messages))) {
        expect(typeof value === 'string' && value.trim().length > 0, `${lang}:${key}`).toBe(true)
      }
    }
  })
})

// Every error code the Go server sends has a sentence (otherwise: "internal error").
describe('codes d’erreur du serveur', () => {
  it('chaque code a sa phrase en fr et en en', async () => {
    const { readFileSync, readdirSync } = await import('node:fs')
    const { join } = await import('node:path')
    const root = join(process.cwd(), '..', 'internal')
    const codes = new Set<string>()
    for (const file of readdirSync(root, { recursive: true }) as string[]) {
      if (!file.endsWith('.go') || file.endsWith('_test.go')) continue
      const src = readFileSync(join(root, file), 'utf8')
      for (const m of src.matchAll(/writeError\(w, http\.\w+, "([a-z_]+)"\)|FieldError\{"[^"]*", "([a-z_]+)"\}/g)) codes.add((m[1] ?? m[2])!)
    }
    expect(codes.size).toBeGreaterThan(40)
    for (const [lang, messages] of [['fr', fr], ['en', en]] as const) {
      const errors: Record<string, unknown> = messages.errors
      expect([...codes].filter((c) => !(c in errors)).map((c) => `${lang}:${c}`)).toEqual([])
    }
  })
})

describe('detectLocale', () => {
  it.each([
    [null, ['fr-CA'], 'fr'],
    [null, ['de-DE', 'fr'], 'fr'],
    [null, ['de'], 'en'],
    ['en', ['fr'], 'en'],
    ['xx', ['fr-FR'], 'fr'],
  ] as const)('stored=%s navigator=%j → %s', (stored, langs, expected) => {
    expect(detectLocale(stored, langs)).toBe(expected)
  })
})

describe('stockage bloqué', () => {
  it("l'application démarre et change de langue même si localStorage lève une exception", async () => {
    const { vi } = await import('vitest')
    const blocked = () => {
      throw new DOMException('blocked', 'SecurityError')
    }
    vi.spyOn(Storage.prototype, 'getItem').mockImplementation(blocked)
    vi.spyOn(Storage.prototype, 'setItem').mockImplementation(blocked)
    vi.resetModules()
    const mod = await import('./index')
    expect(['fr', 'en']).toContain(mod.i18n.global.locale.value)
    expect(() => mod.setLocale('fr')).not.toThrow()
    expect(mod.i18n.global.locale.value).toBe('fr')
    vi.restoreAllMocks()
  })
})

describe('titre du document', () => {
  it('index.html porte le nom du produit', async () => {
    const { readFileSync } = await import('node:fs')
    const html = readFileSync(`${process.cwd()}/index.html`, 'utf8')
    expect(html).toContain('<title>Warden</title>')
    expect(html).not.toContain('favicon.ico')
  })
})

describe('setLocale', () => {
  it('enregistre le choix dans localStorage et met à jour <html lang>', async () => {
    const { vi } = await import('vitest')
    vi.resetModules()
    const mod = await import('./index')
    mod.setLocale('fr')
    expect(window.localStorage.getItem('warden.locale')).toBe('fr')
    expect(document.documentElement.lang).toBe('fr')
  })
})

describe('libellés de configuration', () => {
  it('fr et en couvrent les mêmes clés, sans valeur vide', async () => {
    const fr = (await import('./config/fr.json')).default as Record<string, Record<string, unknown>>
    const en = (await import('./config/en.json')).default as Record<string, Record<string, unknown>>
    for (const group of ['props', 'paper', 'categories']) {
      expect(Object.keys(fr[group]!).sort()).toEqual(Object.keys(en[group]!).sort())
    }
    expect(Object.keys(fr.props!)).toHaveLength(73)
    expect(JSON.stringify(fr)).not.toContain('""')
    expect(JSON.stringify(en)).not.toContain('""')
  })
})
