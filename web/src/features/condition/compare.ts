// Comparing two condition reports (#186), computed in the browser from both
// report details (no compare endpoint).

import type { ConditionArea, ConditionAreaCode, ConditionRating, ConditionReport } from '../../lib/types'
import { byDateAsc, measurementDefs, type MeasurementDef } from './measurements'

/** How an area changed from the older to the newer report. */
export type RatingTrend = 'better' | 'worse' | 'unchanged' | 'not_comparable'

const rank: Record<ConditionRating, number> = { good: 3, fair: 2, poor: 1, not_checked: 0 }

/** The change of a rating; "not checked" on either side can't be compared. */
export function ratingTrend(older: ConditionRating, newer: ConditionRating): RatingTrend {
  if (older === 'not_checked' || newer === 'not_checked') return 'not_comparable'
  if (rank[newer] > rank[older]) return 'better'
  if (rank[newer] < rank[older]) return 'worse'
  return 'unchanged'
}

/** The two reports, older first, whatever order they were picked in. */
export function orderPair<T extends { report_date: string; id: number }>(a: T, b: T): [T, T] {
  return byDateAsc(a, b) <= 0 ? [a, b] : [b, a]
}

const normalize = (s: string) => s.trim().toLowerCase()

/**
 * Findings of the newer report that are new in it: those whose description
 * matches no finding of the older report (trimmed, case-insensitive).
 * Findings belong to one report each, so a recurring finding is matched by its text.
 */
export function newFindingIds(older: ConditionReport, newer: ConditionReport): Set<number> {
  const known = new Set(older.areas.flatMap((a) => a.findings.map((f) => normalize(f.description))))
  return new Set(newer.areas.flatMap((a) => a.findings.filter((f) => !known.has(normalize(f.description))).map((f) => f.id)))
}

export interface AreaComparison {
  area: ConditionAreaCode
  older: ConditionArea | undefined
  newer: ConditionArea | undefined
  trend: RatingTrend
}

export interface MeasurementComparison extends MeasurementDef {
  /** mm, null when not measured. */
  older: number | null
  newer: number | null
  /** newer − older in mm; null unless both were measured. */
  diff: number | null
}

export interface ReportComparison {
  older: ConditionReport
  newer: ConditionReport
  areas: AreaComparison[]
  newFindings: Set<number>
  /** Measurements measured in either report, in display order. */
  measurements: MeasurementComparison[]
  /** Distance driven between the two in km; null unless both have an odometer. */
  distanceKm: number | null
}

/** Everything the compare page shows for two reports, older first. */
export function compareReports(a: ConditionReport, b: ConditionReport): ReportComparison {
  const [older, newer] = orderPair(a, b)
  const codes: ConditionAreaCode[] = []
  for (const x of [...older.areas, ...newer.areas]) if (!codes.includes(x.area)) codes.push(x.area)
  const areas = codes.map((code) => {
    const o = older.areas.find((x) => x.area === code)
    const n = newer.areas.find((x) => x.area === code)
    return { area: code, older: o, newer: n, trend: ratingTrend(o?.rating ?? 'not_checked', n?.rating ?? 'not_checked') }
  })
  const measurements = measurementDefs.flatMap((d) => {
    const o = older.measurements[d.key]
    const n = newer.measurements[d.key]
    if (o === null && n === null) return []
    // Rounded to stored precision so 6.5 − 6.4 isn't 0.09999….
    const diff = o !== null && n !== null ? Math.round((n - o) * 10_000) / 10_000 : null
    return [{ ...d, older: o, newer: n, diff }]
  })
  const distanceKm = older.odometer_km !== null && newer.odometer_km !== null ? newer.odometer_km - older.odometer_km : null
  return { older, newer, areas, newFindings: newFindingIds(older, newer), measurements, distanceKm }
}
