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

  const relative = (iso: string, now = Date.now()) => {
    const seconds = Math.round((new Date(iso).getTime() - now) / 1000)
    const rtf = new Intl.RelativeTimeFormat(locale.value, { numeric: 'auto' })
    for (const [unit, size] of UNITS) {
      if (Math.abs(seconds) >= size) return rtf.format(Math.round(seconds / size), unit)
    }
    return rtf.format(0, 'minute')
  }

  return { number, gigabytes, relative }
}
