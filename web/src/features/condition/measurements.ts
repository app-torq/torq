// Wear measurements of a condition report (#186): which fields exist, how they
// are grouped and shown, and the wear series for the charts. Values are mm.

import type { ConditionMeasurements, ConditionReportSummary, VehicleType } from '../../lib/types'
import type { LengthKind } from '../../lib/units'

export type MeasurementKey = keyof ConditionMeasurements

/** Measurement groups: tread depth (tyres area), pad and disc thickness (brakes area). */
export type MeasurementGroup = 'tread' | 'pad' | 'disc'

/** Position labels under condition:measurements.positions. */
export type MeasurementPosition = 'frontLeft' | 'frontRight' | 'rearLeft' | 'rearRight' | 'front' | 'rear'

export interface MeasurementDef {
  key: MeasurementKey
  group: MeasurementGroup
  position: MeasurementPosition
}

/** Every measurement in display order. */
export const measurementDefs: MeasurementDef[] = [
  { key: 'tread_front_left_mm', group: 'tread', position: 'frontLeft' },
  { key: 'tread_front_right_mm', group: 'tread', position: 'frontRight' },
  { key: 'tread_rear_left_mm', group: 'tread', position: 'rearLeft' },
  { key: 'tread_rear_right_mm', group: 'tread', position: 'rearRight' },
  { key: 'tread_front_mm', group: 'tread', position: 'front' },
  { key: 'tread_rear_mm', group: 'tread', position: 'rear' },
  { key: 'pad_front_mm', group: 'pad', position: 'front' },
  { key: 'pad_rear_mm', group: 'pad', position: 'rear' },
  { key: 'disc_front_mm', group: 'disc', position: 'front' },
  { key: 'disc_rear_mm', group: 'disc', position: 'rear' },
]

export const measurementGroups: MeasurementGroup[] = ['tread', 'pad', 'disc']

/** The display kind: tread depth like tyre tread, pads and discs as "wear". */
export const groupKind: Record<MeasurementGroup, LengthKind> = { tread: 'tread', pad: 'wear', disc: 'wear' }

/** Upper limits the server accepts, in mm (lower limit 0). */
export const groupMaxMm: Record<MeasurementGroup, number> = { tread: 50, pad: 50, disc: 100 }

export function defOf(key: MeasurementKey): MeasurementDef {
  const d = measurementDefs.find((m) => m.key === key)
  if (!d) throw new Error(`unknown measurement ${key}`)
  return d
}

/** The tread fields the form offers: front and rear for motorcycles, four wheels otherwise (like tyre tread). */
export function treadKeysFor(vehicleType: VehicleType): MeasurementKey[] {
  return vehicleType === 'motorcycle'
    ? ['tread_front_mm', 'tread_rear_mm']
    : ['tread_front_left_mm', 'tread_front_right_mm', 'tread_rear_left_mm', 'tread_rear_right_mm']
}

/** The fields the form offers for a vehicle, in display order. */
export function formKeysFor(vehicleType: VehicleType): MeasurementKey[] {
  return [...treadKeysFor(vehicleType), 'pad_front_mm', 'pad_rear_mm', 'disc_front_mm', 'disc_rear_mm']
}

/** Measurements of a group that have a value. */
export function presentIn(m: ConditionMeasurements, group: MeasurementGroup): MeasurementDef[] {
  return measurementDefs.filter((d) => d.group === group && m[d.key] !== null)
}

/** Orders reports oldest first: by report date, then id. */
export function byDateAsc<T extends { report_date: string; id: number }>(a: T, b: T): number {
  if (a.report_date !== b.report_date) return a.report_date < b.report_date ? -1 : 1
  return a.id - b.id
}

export interface WearPoint {
  reportId: number
  date: string
  /** mm. */
  value: number
}

export interface WearSeries {
  key: MeasurementKey
  position: MeasurementPosition
  /** Oldest first. */
  points: WearPoint[]
}

/** Series of a group with at least two measured reports, oldest point first. */
export function wearSeries(reports: Pick<ConditionReportSummary, 'id' | 'report_date' | 'measurements'>[], group: MeasurementGroup): WearSeries[] {
  const sorted = [...reports].sort(byDateAsc)
  return measurementDefs
    .filter((d) => d.group === group)
    .map((d) => ({
      key: d.key,
      position: d.position,
      points: sorted.flatMap((r) => {
        const v = r.measurements[d.key]
        return v === null ? [] : [{ reportId: r.id, date: r.report_date, value: v }]
      }),
    }))
    .filter((s) => s.points.length >= 2)
}
