import type { Phrase } from './server'

export type Preset = 'off' | 'every6h' | 'nightly' | 'weekly' | 'advanced'
export const EVERY_6H = '0 */6 * * *'
export const HOURLY = '0 * * * *'

export interface ParsedSchedule {
  preset: Preset
  hour: number
  /** 0 = Sunday, as cron counts. */
  day: number
}

/** Which preset a cron spec is, if any ("" means automatic backups are off). */
export function parseSchedule(spec: string): ParsedSchedule {
  if (spec === '') return { preset: 'off', hour: 4, day: 0 }
  if (spec === EVERY_6H) return { preset: 'every6h', hour: 4, day: 0 }
  let m = /^0 (\d{1,2}) \* \* \*$/.exec(spec)
  if (m && Number(m[1]) < 24) return { preset: 'nightly', hour: Number(m[1]), day: 0 }
  m = /^0 (\d{1,2}) \* \* ([0-6])$/.exec(spec)
  if (m && Number(m[1]) < 24) return { preset: 'weekly', hour: Number(m[1]), day: Number(m[2]) }
  return { preset: 'advanced', hour: 4, day: 0 }
}

/** The schedule in a few words: "every night at 4", "off"… (day: the weekday's name). */
export function describeSchedule(spec: string, dayName: (d: number) => string): Phrase {
  if (spec === HOURLY) return { key: 'schedule.summary.hourly', params: {} }
  const p = parseSchedule(spec)
  switch (p.preset) {
    case 'off':
      return { key: 'schedule.summary.off', params: {} }
    case 'every6h':
      return { key: 'schedule.summary.every6h', params: {} }
    case 'nightly':
      return { key: 'schedule.summary.nightly', params: { h: p.hour } }
    case 'weekly':
      return { key: 'schedule.summary.weekly', params: { h: p.hour, day: dayName(p.day) } }
    default:
      return { key: 'schedule.summary.advanced', params: { spec } }
  }
}

/** The name of a cron weekday (0 = Sunday) in a locale. */
export function weekday(locale: string, d: number): string {
  // 2026-01-04 is a Sunday.
  return new Intl.DateTimeFormat(locale, { weekday: 'long' }).format(new Date(Date.UTC(2026, 0, 4 + d, 12)))
}
