// @vitest-environment node
import { describe, expect, it } from 'vitest'
import { readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'

const css = readFileSync(fileURLToPath(new URL('./tokens.css', import.meta.url)), 'utf8')

const darkStart = css.indexOf(":root[data-theme='dark']")
const lightCss = darkStart === -1 ? css : css.slice(0, darkStart)
const darkCss = darkStart === -1 ? '' : css.slice(darkStart)

function token(name: string, block = lightCss): string {
  const m = block.match(new RegExp(`--${name}:\\s*(#[0-9a-fA-F]{6})`))
  if (!m?.[1]) throw new Error(`token --${name} not found`)
  return m[1]
}

// Dark tokens override light ones; anything not overridden is inherited.
function darkToken(name: string): string {
  try {
    return token(name, darkCss)
  } catch {
    return token(name)
  }
}

function luminance(hex: string): number {
  const [r, g, b] = [1, 3, 5].map((i) => {
    const c = parseInt(hex.slice(i, i + 2), 16) / 255
    return c <= 0.03928 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4
  }) as [number, number, number]
  return 0.2126 * r + 0.7152 * g + 0.0722 * b
}

function contrast(a: string, b: string): number {
  const [hi, lo] = [luminance(a), luminance(b)].sort((x, y) => y - x) as [number, number]
  return (hi + 0.05) / (lo + 0.05)
}

// Every text/background pair the UI uses for small text must reach WCAG AA (4.5:1).
describe('design tokens contrast', () => {
  it.each([
    ['ok', 'ok-tint'],
    ['warn', 'warn-tint'],
    ['bad', 'bad-tint'],
    ['idle', 'idle-tint'],
    ['ink-2', 'surface'],
    ['ink-2', 'ground'],
    ['ink-2', 'surface-sunk'],
    ['placeholder', 'surface'],
  ])('--%s on --%s ≥ 4.5:1', (fg, bg) => {
    expect(contrast(token(fg), token(bg))).toBeGreaterThanOrEqual(4.5)
  })

  it('--on-bad on --bad ≥ 4.5:1', () => {
    expect(contrast(token('on-bad'), token('bad'))).toBeGreaterThanOrEqual(4.5)
  })

  it('white text on --action ≥ 4.5:1', () => {
    expect(contrast('#ffffff', token('action'))).toBeGreaterThanOrEqual(4.5)
  })
})

describe('dark theme tokens contrast', () => {
  it('a dark block exists', () => {
    expect(darkStart).toBeGreaterThan(-1)
  })

  it.each([
    ['ink', 'ground'],
    ['ink', 'surface'],
    ['ok', 'ok-tint'],
    ['warn', 'warn-tint'],
    ['bad', 'bad-tint'],
    ['idle', 'idle-tint'],
    ['ink-2', 'surface'],
    ['ink-2', 'ground'],
    ['ink-2', 'surface-sunk'],
    ['placeholder', 'surface'],
    ['on-ink', 'ink'],
    ['on-action', 'action'],
    ['on-bad', 'bad'],
  ])('--%s on --%s ≥ 4.5:1', (fg, bg) => {
    expect(contrast(darkToken(fg), darkToken(bg))).toBeGreaterThanOrEqual(4.5)
  })
})
