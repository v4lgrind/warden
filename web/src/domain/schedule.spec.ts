import { describe, expect, it } from 'vitest'
import { describeSchedule } from './schedule'

const day = (d: number) => `jour ${d}`

describe('describeSchedule', () => {
  it('reconnaît « toutes les heures »', () => {
    expect(describeSchedule('0 * * * *', day)).toEqual({ key: 'schedule.summary.hourly', params: {} })
  })

  it('un cron inconnu reste personnalisé', () => {
    expect(describeSchedule('15 * * * *', day)).toEqual({ key: 'schedule.summary.advanced', params: { spec: '15 * * * *' } })
  })
})
