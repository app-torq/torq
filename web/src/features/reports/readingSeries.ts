// Series maths for the distance and operating-hours charts on the Reports
// page (#167). Values stay in their stored unit (km or hours); conversion to
// the reader's unit happens in the chart. Dates are `YYYY-MM-DD` and handled
// as UTC day numbers, so the local time zone never shifts a reading.

/** Bucket size of the per-period bars and the axis ticks. */
export type Granularity = 'day' | 'week' | 'month' | 'year'

/** Maximum number of readings a reading list endpoint returns (newest first). */
export const READING_LIMIT = 500

/** Average days per granularity, used to express a trend rate. */
const DAYS_PER: Record<Granularity, number> = { day: 1, week: 7, month: 365.25 / 12, year: 365.25 }

/** A reading as the series needs it: an odometer (km) or hour meter (h) value. */
export interface ReadingInput {
  id?: number
  reading_date: string
  value: number
  deleted_at?: string
}

/** One reading of a series, ascending by date. */
export interface SeriesPoint {
  date: string
  /** UTC days since 1970-01-01, for the x scale. */
  dayNumber: number
  value: number
  /** Value minus the value of the series' first reading. */
  sinceStart: number
}

/** A calendar-aligned bucket; `start` and `end` are inclusive dates. */
export interface Bucket {
  key: string
  start: string
  end: string
  startDay: number
  /** First day after the bucket. */
  endDay: number
}

/** UTC day number of a `YYYY-MM-DD` date. */
export function dayNumber(date: string): number {
  const [y = 1970, m = 1, d = 1] = date.split('-').map(Number)
  return Date.UTC(y, m - 1, d) / 86_400_000
}

/** `YYYY-MM-DD` date of a UTC day number. */
export function dayDate(day: number): string {
  return new Date(day * 86_400_000).toISOString().slice(0, 10)
}

/**
 * Current readings within the period (empty bounds are open), ascending by
 * date, then value, then id. Deleted readings are left out.
 */
export function toSeriesPoints(readings: ReadingInput[], from = '', to = ''): SeriesPoint[] {
  const current = readings
    .filter((r) => !r.deleted_at && (!from || r.reading_date >= from) && (!to || r.reading_date <= to))
    .sort((a, b) => a.reading_date.localeCompare(b.reading_date) || a.value - b.value || (a.id ?? 0) - (b.id ?? 0))
  const first = current[0]?.value ?? 0
  return current.map((r) => ({ date: r.reading_date, dayNumber: dayNumber(r.reading_date), value: r.value, sinceStart: r.value - first }))
}

/** Whether a reading list response hit the limit, so older readings are missing. */
export function isTruncated(rawCount: number): boolean {
  return rawCount >= READING_LIMIT
}

/**
 * The period to chart. Empty bounds (the "all time" preset or an open custom
 * range) take the earliest or latest reading of any series. Null without data.
 */
export function periodSpan(from: string, to: string, seriesList: SeriesPoint[][]): { from: string; to: string } | null {
  const dates = seriesList.flatMap((s) => s.map((p) => p.date)).sort()
  const start = from || dates[0]
  const end = to || dates[dates.length - 1]
  if (!start || !end || start > end) return null
  return { from: start, to: end }
}

/** Day buckets up to a month, week buckets up to half a year, month buckets up to about three years, year buckets beyond. */
export function autoGranularity(from: string, to: string): Granularity {
  const days = dayNumber(to) - dayNumber(from)
  if (days <= 31) return 'day'
  if (days <= 183) return 'week'
  if (days <= 3 * 366) return 'month'
  return 'year'
}

/** Day number of the Monday of the ISO week containing the day (1970-01-01 was a Thursday). */
export function weekStart(day: number): number {
  return day - ((day + 3) % 7 + 7) % 7
}

/** Calendar-aligned buckets covering the period (weeks start on Monday); the first and last are clipped to it. */
export function buckets(from: string, to: string, granularity: Granularity): Bucket[] {
  const startDay = dayNumber(from)
  const endDay = dayNumber(to) + 1
  const out: Bucket[] = []
  let day = startDay
  while (day < endDay) {
    const d = new Date(day * 86_400_000)
    const y = d.getUTCFullYear()
    const m = d.getUTCMonth()
    let next: number
    let key: string
    if (granularity === 'day') {
      next = day + 1
      key = dayDate(day)
    } else if (granularity === 'week') {
      const monday = weekStart(day)
      next = monday + 7
      key = dayDate(monday)
    } else if (granularity === 'month') {
      next = Date.UTC(y, m + 1, 1) / 86_400_000
      key = dayDate(day).slice(0, 7)
    } else {
      next = Date.UTC(y + 1, 0, 1) / 86_400_000
      key = String(y)
    }
    const bucketEnd = Math.min(next, endDay)
    out.push({ key, start: dayDate(day), end: dayDate(bucketEnd - 1), startDay: day, endDay: bucketEnd })
    day = bucketEnd
  }
  return out
}

// Readings are placed at midday of their date, so a bucket boundary (start of
// a day) never coincides with a reading: a reading always belongs to the
// bucket containing its date.
function valueAt(points: SeriesPoint[], first: SeriesPoint, day: number): number {
  let a = first
  let b: SeriesPoint | undefined
  for (const p of points) {
    if (p.dayNumber + 0.5 <= day) a = p
    else {
      b = p
      break
    }
  }
  const ta = a.dayNumber + 0.5
  if (!b || day <= ta) return a.value
  const tb = b.dayNumber + 0.5
  return a.value + ((b.value - a.value) * (day - ta)) / (tb - ta)
}

/**
 * Amount per bucket (distance or hours), with the value at each bucket
 * boundary interpolated between the neighbouring readings. The first and
 * last bucket with data count from the first and to the last reading;
 * buckets before the first or after the last reading are null.
 */
export function bucketValues(points: SeriesPoint[], bucketList: Bucket[]): (number | null)[] {
  const first = points[0]
  const last = points[points.length - 1]
  if (!first || !last) return bucketList.map(() => null)
  return bucketList.map((b) => {
    if (b.endDay <= first.dayNumber || b.startDay > last.dayNumber) return null
    const lower = b.startDay <= first.dayNumber ? first.value : valueAt(points, first, b.startDay)
    const upper = b.endDay > last.dayNumber ? last.value : valueAt(points, first, b.endDay)
    return upper - lower
  })
}

/**
 * Average rate from the first to the last reading, per day. Null with fewer
 * than two readings on different dates.
 */
export function trend(points: SeriesPoint[]): { perDay: number } | null {
  const first = points[0]
  const last = points[points.length - 1]
  if (!first || !last) return null
  const days = last.dayNumber - first.dayNumber
  if (days <= 0) return null
  return { perDay: (last.value - first.value) / days }
}

/** A per-day rate expressed per day, week, average month or average year. */
export function ratePer(perDay: number, granularity: Granularity): number {
  return perDay * DAYS_PER[granularity]
}
