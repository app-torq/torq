import type { Formatter } from '../../lib/format'
import type { Accessory, Vehicle } from '../../lib/types'

/** The reading at installation: odometer and/or hours, "" without one. */
export function accessoryReading(fmt: Formatter, vehicle: Pick<Vehicle, 'odometer_unit'>, a: Pick<Accessory, 'installed_odometer_km' | 'installed_hours'>): string {
  const parts: string[] = []
  if (a.installed_odometer_km !== null) parts.push(fmt.distance(a.installed_odometer_km, vehicle.odometer_unit))
  if (a.installed_hours) parts.push(fmt.hours(a.installed_hours.hours))
  return parts.join(' · ')
}
