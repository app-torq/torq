import { useTranslation } from 'react-i18next'
import { distanceField, hoursToInput, parseHours, readDistance } from '../../lib/format'
import { useFormat } from '../../lib/useFormat'
import type { HourMeter, HourMeterReading, OdometerReading, Vehicle } from '../../lib/types'
import { useSession } from '../../app/session'
import type { HistoryRow, ReadingKind } from './ReadingHistory'
import { distanceSince, hoursSince } from './readings'

/** Readings in the history box of an overview card; the rest is on the page with every reading. */
export const LATEST_READINGS = { limit: 50 }

export function odometerRow(r: OdometerReading): HistoryRow {
  return { ...r, value: r.odometer_km, previous_value: r.previous_odometer_km, original_value: r.original_odometer_km }
}

export function hoursRow(r: HourMeterReading): HistoryRow {
  return { ...r, value: r.hours, previous_value: r.previous_hours, original_value: r.original_hours }
}

/** How a vehicle's odometer readings read and edit, in its odometer unit. */
export function useOdometerKind(v: Vehicle): ReadingKind {
  const { t } = useTranslation('vehicles')
  const { user } = useSession()
  const fmt = useFormat()
  const unit = v.odometer_unit
  const unitLabel = t(`common:units.${unit}`)
  return {
    path: `/vehicles/${v.id}/odometer-readings`,
    field: 'odometer_km',
    codePrefix: 'odometer',
    unitLabel,
    decimal: false,
    format: (km) => fmt.distance(km, unit),
    distance: (km, previous) => {
      const d = distanceSince(km, previous, unit)
      return d === null ? null : `${fmt.number(d)} ${unitLabel}`
    },
    toInput: (km) => distanceField(km, unit, user.number_format).text,
    parse: (text, km) => readDistance(text, distanceField(km, unit, user.number_format), unit, user.number_format),
    current: v.current_odometer_km,
  }
}

/** How an hour meter's readings read and edit. */
export function useHoursKind(meter: HourMeter): ReadingKind {
  const { t } = useTranslation('vehicles')
  const { user } = useSession()
  const fmt = useFormat()
  return {
    path: `/hour-meters/${meter.id}/readings`,
    field: 'hours',
    codePrefix: 'hour_meter',
    unitLabel: t('common:units.h'),
    decimal: true,
    format: (h) => fmt.hours(h),
    distance: (h, previous) => {
      const d = hoursSince(h, previous)
      return d === null ? null : fmt.hours(d)
    },
    toInput: (h) => hoursToInput(h, user.number_format),
    parse: (text, h) => {
      if (text.trim() === hoursToInput(h, user.number_format).trim()) return h
      return parseHours(text, user.number_format) ?? null
    },
    current: meter.current_hours,
  }
}
