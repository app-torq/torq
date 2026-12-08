import type { TFunction } from 'i18next'
import type { Formatter } from '../../lib/format'
import type { DistanceUnit, Reminder, ServicePlanLastDone } from '../../lib/types'

/** "every 10,000 km or 12 months, whichever comes first" */
export function intervalText(
  r: Pick<Reminder, 'interval_km' | 'interval_hours' | 'interval_months' | 'interval_days'>,
  t: TFunction, fmt: Formatter, unit: DistanceUnit,
): string {
  const parts: string[] = []
  if (r.interval_km !== null) parts.push(fmt.distance(r.interval_km, unit))
  if (r.interval_hours !== null) parts.push(fmt.hours(r.interval_hours))
  if (r.interval_months !== null) parts.push(t('reminders:due.intervalMonths', { count: r.interval_months }))
  if (r.interval_days !== null) parts.push(t('reminders:due.intervalDays', { count: r.interval_days }))
  const joined = parts.join(` ${t('reminders:due.or')} `)
  const text = t('reminders:due.interval', { value: joined })
  return parts.length > 1 ? `${text}, ${t('reminders:due.whicheverFirst')}` : text
}

/** Remaining or exceeded distance/hours/time, e.g. "900 km left · 350 days left". */
export function remainingText(
  r: Pick<Reminder, 'remaining_km' | 'remaining_hours' | 'remaining_days'> & { baseline?: Pick<Reminder['baseline'], 'source'> },
  t: TFunction, fmt: Formatter, unit: DistanceUnit,
): string {
  const parts: string[] = []
  if (r.baseline?.source === 'unknown') {
    // Due since the start point: say why instead of "0 km left · due today".
    parts.push(t('reminders:due.neverDone'))
    if (r.remaining_km !== null && r.remaining_km < 0) parts.push(t('reminders:due.overKm', { value: fmt.distance(-r.remaining_km, unit) }))
    if (r.remaining_hours !== null && r.remaining_hours < 0) parts.push(t('reminders:due.overHours', { value: fmt.hours(-r.remaining_hours) }))
    if (r.remaining_days !== null && r.remaining_days < 0) parts.push(t('reminders:due.overDays', { count: -r.remaining_days }))
    return parts.join(' · ')
  }
  if (r.remaining_km !== null) {
    parts.push(r.remaining_km >= 0 ? t('reminders:due.remainingKm', { value: fmt.distance(r.remaining_km, unit) }) : t('reminders:due.overKm', { value: fmt.distance(-r.remaining_km, unit) }))
  }
  if (r.remaining_hours !== null) {
    parts.push(r.remaining_hours >= 0 ? t('reminders:due.remainingHours', { value: fmt.hours(r.remaining_hours) }) : t('reminders:due.overHours', { value: fmt.hours(-r.remaining_hours) }))
  }
  if (r.remaining_days !== null) {
    if (r.remaining_days === 0) parts.push(t('reminders:due.dueToday'))
    else parts.push(r.remaining_days > 0 ? t('reminders:due.remainingDays', { count: r.remaining_days }) : t('reminders:due.overDays', { count: -r.remaining_days }))
  }
  return parts.join(' · ')
}

/** Next due point, e.g. "at 225,000 km · on 2027-10-15" or "at 1,512 h". */
export function dueText(r: Pick<Reminder, 'next_due_km' | 'next_due_hours' | 'next_due_date'>, t: TFunction, fmt: Formatter, unit: DistanceUnit): string {
  const parts: string[] = []
  if (r.next_due_km !== null) parts.push(t('reminders:due.km', { km: fmt.distance(r.next_due_km, unit) }))
  if (r.next_due_hours !== null) parts.push(t('reminders:due.hours', { hours: fmt.hours(r.next_due_hours) }))
  if (r.next_due_date !== null) parts.push(t('reminders:due.date', { date: fmt.date(r.next_due_date) }))
  return parts.join(' · ')
}

export const stateTone = { upcoming: 'zinc', due_soon: 'amber', overdue: 'red' } as const

/** When a plan item was last done, e.g. "Last done 2025-03-12 at 48,200 km · 1,234 h" or "Never done". */
export function lastDoneText(last: Pick<ServicePlanLastDone, 'date' | 'odometer_km' | 'hours'> | null, t: TFunction, fmt: Formatter, unit: DistanceUnit): string {
  if (last === null) return t('reminders:plan.overview.neverDone')
  const readings: string[] = []
  if (last.odometer_km !== null) readings.push(fmt.distance(last.odometer_km, unit))
  if (last.hours !== null) readings.push(fmt.hours(last.hours))
  const date = fmt.date(last.date)
  return readings.length === 0
    ? t('reminders:plan.overview.lastDone', { date })
    : t('reminders:plan.overview.lastDoneAt', { date, reading: readings.join(' · ') })
}
