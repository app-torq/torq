import type { Formatter } from '../../lib/format'
import type { TyreSeason, Vehicle } from '../../lib/types'

export type DotAgeStatus = 'ok' | 'caution' | 'old'

export interface DotAge {
  week: number
  year: number
  ageYears: number
  status: DotAgeStatus
}

export type TreadStatus = 'critical' | 'low' | 'ok'

/**
 * Parses a 4-digit WWYY DOT sidewall code and computes its age relative to now.
 * Returns null for empty or invalid codes.
 */
export function parseDotAge(dot: string, now = new Date()): DotAge | null {
  const s = dot.trim()
  if (!/^\d{4}$/.test(s)) return null
  const week = Number(s.slice(0, 2))
  if (week < 1 || week > 53) return null
  const year = 2000 + Number(s.slice(2, 4))

  const nowYear = now.getUTCFullYear()
  const dayOfYear = Math.floor((Date.UTC(nowYear, now.getUTCMonth(), now.getUTCDate()) - Date.UTC(nowYear, 0, 1)) / 86_400_000) + 1
  const nowWeek = Math.floor((dayOfYear - 1) / 7) + 1

  let ageYears = nowYear - year
  if (nowWeek < week) ageYears -= 1
  if (ageYears < 0) ageYears = 0

  const status: DotAgeStatus = ageYears >= 10 ? 'old' : ageYears >= 6 ? 'caution' : 'ok'
  return { week, year, ageYears, status }
}

/**
 * Evaluates a minimum tread depth in mm against safety thresholds:
 * < 1.6 mm is critical; < 4.0 mm (winter) or < 3.0 mm (other seasons) is low.
 */
export function treadStatus(minDepthMM: number | null, season: TyreSeason): TreadStatus | null {
  if (minDepthMM === null) return null
  if (minDepthMM < 1.6) return 'critical'
  const lowThreshold = season === 'winter' ? 4.0 : 3.0
  if (minDepthMM < lowThreshold) return 'low'
  return 'ok'
}

/** Formats the odometer and/or hour meter reading for a swap or tread measurement. */
export function tyreReading(
  fmt: Formatter,
  vehicle: Pick<Vehicle, 'has_odometer' | 'odometer_unit'>,
  r: { odometer_km: number | null; hours: number | null },
): string {
  const parts: string[] = []
  if (vehicle.has_odometer && r.odometer_km !== null) parts.push(fmt.distance(r.odometer_km, vehicle.odometer_unit))
  if (r.hours !== null) parts.push(fmt.hours(r.hours))
  return parts.join(' · ')
}

/** Formats a front/rear pair as one value when equal or single, or "front / rear" when staggered. */
export function formatPair(front: string, rear: string): string {
  if (front && rear && front !== rear) return `${front} / ${rear}`
  return front || rear
}
