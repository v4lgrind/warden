import { useI18n } from 'vue-i18n'

const UNITS: [Intl.RelativeTimeFormatUnit, number][] = [
  ['year', 365 * 24 * 3600],
  ['month', 30 * 24 * 3600],
  ['week', 7 * 24 * 3600],
  ['day', 24 * 3600],
  ['hour', 3600],
  ['minute', 60],
]

/** Locale-aware number, memory and relative-time formatting. */
export function useFormat() {
  const { locale } = useI18n()

  const number = (value: number, maxDigits = 1) =>
    new Intl.NumberFormat(locale.value, { maximumFractionDigits: maxDigits }).format(value)

  const gigabytes = (mb: number) => number(mb / 1024, 1)

  /** "A, B et C" */
  const list = (names: string[]) => new Intl.ListFormat(locale.value, { type: 'conjunction' }).format(names)

  const relative = (iso: string, now = Date.now()) => {
    const seconds = Math.round((new Date(iso).getTime() - now) / 1000)
    const rtf = new Intl.RelativeTimeFormat(locale.value, { numeric: 'auto' })
    for (const [unit, size] of UNITS) {
      if (Math.abs(seconds) >= size) return rtf.format(Math.round(seconds / size), unit)
    }
    return rtf.format(0, 'minute')
  }

  // Disk sizes in decimal units, like file managers: 52 428 800 → "52,4 Mo".
  const bytes = (n: number) => {
    const units = ['byte', 'kilobyte', 'megabyte', 'gigabyte', 'terabyte'] as const
    let i = 0
    while (n >= 1000 && i < units.length - 1) {
      n /= 1000
      i++
    }
    return new Intl.NumberFormat(locale.value, {
      style: 'unit',
      unit: units[i],
      unitDisplay: 'short',
      maximumFractionDigits: n < 10 && i > 0 ? 1 : n < 100 && i > 0 ? 1 : 0,
    }).format(n)
  }

  const dateTime = (iso: string) =>
    new Intl.DateTimeFormat(locale.value, { dateStyle: 'medium', timeStyle: 'short' }).format(new Date(iso))

  return { number, gigabytes, relative, bytes, dateTime, list }
}
