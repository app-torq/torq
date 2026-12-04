// Pure rules of the service plan page (#28): the editable rows, comparing
// a plan item with the vehicle's reminder, and applying the plan to it.
import { distanceField, parseNumber, readDistance, type MetricField } from '../../lib/format'
import type { DistanceUnit, NumberFormat, PlanReminder, Reminder, ServicePlanItem, ServicePlanItemInput } from '../../lib/types'

/** An editable plan row; distance in the vehicle's unit. */
export interface PlanRow {
  /** Stable React key. */
  key: string
  categoryId: string
  km: string
  /** The km the distance text stands for, so an untouched value is saved unchanged. */
  kmBase: MetricField
  months: string
  hours: string
  note: string
}

let nextKey = 0
const newKey = () => `row-${String(++nextKey)}`
const str = (n: number | null) => (n === null ? '' : String(n))

export function rowOf(item: Pick<ServicePlanItem, 'service_category_id' | 'interval_km' | 'interval_months' | 'interval_hours' | 'note'>, unit: DistanceUnit, nf: NumberFormat): PlanRow {
  const kmBase = distanceField(item.interval_km, unit, nf)
  return {
    key: newKey(), categoryId: String(item.service_category_id), km: kmBase.text, kmBase,
    months: str(item.interval_months), hours: str(item.interval_hours), note: item.note,
  }
}

export function emptyRow(categoryId: string): PlanRow {
  return { key: newKey(), categoryId, km: '', kmBase: { text: '', value: null }, months: '', hours: '', note: '' }
}

/** The PUT body, or field errors keyed like the server's (items.N.field). */
export function planBody(rows: PlanRow[], unit: DistanceUnit, nf: NumberFormat): { items: ServicePlanItemInput[]; errors: Record<string, string> } {
  const errors: Record<string, string> = {}
  const items = rows.map((r, i) => {
    const whole = (field: string, raw: string): number | null => {
      if (raw.trim() === '') return null
      const n = parseNumber(raw, nf)
      if (n === null || !Number.isInteger(n) || n <= 0) {
        errors[`items.${String(i)}.${field}`] = 'validation.number'
        return null
      }
      return n
    }
    let km: number | null = null
    if (r.km.trim() !== '') {
      km = readDistance(r.km, r.kmBase, unit, nf)
      if (km === null || km <= 0) errors[`items.${String(i)}.interval_km`] = 'validation.number'
    }
    return {
      service_category_id: Number(r.categoryId),
      interval_km: km,
      interval_months: whole('interval_months', r.months),
      interval_hours: whole('interval_hours', r.hours),
      note: r.note.trim(),
    }
  })
  return { items, errors }
}

/**
 * Whether the reminder's intervals differ from the plan item's. A reminder
 * counted in days never matches a plan in months.
 */
export function planDiffers(item: Pick<ServicePlanItem, 'interval_km' | 'interval_months' | 'interval_hours'>, r: PlanReminder): boolean {
  return item.interval_km !== r.interval_km || item.interval_months !== r.interval_months || r.interval_days !== null ||
    item.interval_hours !== r.interval_hours
}

const below = (lead: number | null, interval: number | null, fallback: (n: number) => number): number | null => {
  if (interval === null) return null
  if (lead === null) return fallback(interval)
  return Math.min(lead, interval - 1)
}

/**
 * The PATCH body that gives r the plan's intervals and keeps everything else:
 * months replace days, and leads shrink to stay below the new intervals.
 * meterId is the vehicle's hour meter for an hours interval.
 */
export function applyPlanBody(r: Reminder, item: Pick<ServicePlanItem, 'interval_km' | 'interval_months' | 'interval_hours'>, meterId: number | null): Record<string, unknown> {
  const hours = meterId !== null ? item.interval_hours : null
  // Days a month has at least, as the server checks time leads.
  const minDays = item.interval_months === null ? null : item.interval_months * 28
  return {
    vehicle_id: r.vehicle_id,
    service_category_id: r.service_category_id,
    title: r.title,
    interval_km: item.interval_km,
    interval_months: item.interval_months,
    interval_days: null,
    lead_km: below(r.lead_km, item.interval_km, (n) => Math.min(1000, n - 1)),
    lead_days: below(r.lead_days, minDays, (n) => Math.min(30, n - 1)),
    start_date: r.start_date,
    start_odometer_km: r.start_odometer_km,
    last_done_unknown: r.last_done_unknown,
    hour_meter_id: hours !== null ? (r.hour_meter_id ?? meterId) : null,
    interval_hours: hours,
    lead_hours: below(r.lead_hours, hours, (n) => Math.floor(n / 10)),
    ...(hours !== null && r.hour_meter_id !== null && r.start_hours !== null ? { start_hours: r.start_hours } : {}),
  }
}

/** A ticked auto-fill suggestion, metric. */
export interface PlanSuggestion {
  categoryId: number
  km: number | null
  months: number | null
  hours: number | null
}

/**
 * Merges ticked suggestions into the rows: a category in the plan takes the
 * suggested intervals (the ones the source gives), a new one is appended.
 * Intervals the vehicle can't track are dropped.
 */
export function mergeSuggestions(
  rows: PlanRow[], picks: PlanSuggestion[], opts: { unit: DistanceUnit; nf: NumberFormat; hasOdometer: boolean; hasMeter: boolean },
): PlanRow[] {
  const out = [...rows]
  for (const p of picks) {
    const km = opts.hasOdometer ? p.km : null
    const hours = opts.hasMeter ? p.hours : null
    if (km === null && p.months === null && hours === null) continue
    const i = out.findIndex((r) => r.categoryId === String(p.categoryId))
    const base = i >= 0 ? out[i] : undefined
    const next = rowOf({
      service_category_id: p.categoryId, note: base?.note ?? '',
      interval_km: km, interval_months: p.months, interval_hours: hours,
    }, opts.unit, opts.nf)
    if (base) {
      out[i] = {
        ...base,
        ...(km !== null ? { km: next.km, kmBase: next.kmBase } : {}),
        ...(p.months !== null ? { months: next.months } : {}),
        ...(hours !== null ? { hours: next.hours } : {}),
      }
    } else {
      out.push(next)
    }
  }
  return out
}
