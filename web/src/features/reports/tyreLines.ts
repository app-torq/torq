import type { TFunction } from 'i18next'
import type { Formatter } from '../../lib/format'
import type { DistanceUnit, HistoryTyreSet, HistoryTyreTread, PublicSpareWheel, PublicTyreSet, PublicTyreTread, TyreAxle } from '../../lib/types'

type TyreSetSummary = Pick<
  HistoryTyreSet | PublicTyreSet,
  'name' | 'season' | 'brand' | 'model' | 'size_front' | 'size_rear' | 'dot_front' | 'dot_rear' | 'wheel_details' | 'storage_location' | 'purchase_date' | 'retired' | 'mounted' | 'mounted_axle' | 'distance_km'
>

type TreadSummary = HistoryTyreTread | PublicTyreTread

function pairValue(front: string, rear: string): string | null {
  if (!front && !rear) return null
  if (front && rear && front !== rear) return `${front} / ${rear}`
  return front || rear
}

/** Translation key of the "Mounted" status, naming the axle when the set is on only one. */
export function mountedStatusKey(axle: TyreAxle | null | undefined): string {
  if (axle === 'front') return 'tyres:status.mountedFront'
  if (axle === 'rear') return 'tyres:status.mountedRear'
  return 'tyres:status.mounted'
}

/** Display title for a tyre set in history exports and public share pages. */
export function tyreSetTitle(ts: Pick<TyreSetSummary, 'name' | 'brand' | 'model' | 'season' | 'mounted' | 'mounted_axle' | 'retired'>, t: TFunction): string {
  const statusKey = ts.mounted ? mountedStatusKey(ts.mounted_axle) : ts.retired ? 'tyres:status.retired' : 'tyres:status.stored'
  return [ts.name, [ts.brand, ts.model].filter(Boolean).join(' '), t(`tyres:seasons.${ts.season}`), t(statusKey)].filter(Boolean).join(' · ')
}

/** Single-line summary of size, wheels, DOT, storage, purchase date and distance. */
export function tyreSetDetails(ts: TyreSetSummary, hasOdometer: boolean, odometerUnit: DistanceUnit, fmt: Formatter, t: TFunction): string {
  const size = pairValue(ts.size_front, ts.size_rear)
  const dot = pairValue(ts.dot_front, ts.dot_rear)
  return [
    size ? `${t('tyres:fields.size')}: ${size}` : null,
    ts.wheel_details ? `${t('tyres:fields.wheelDetails')}: ${ts.wheel_details}` : null,
    dot ? `DOT ${dot}` : null,
    // A mounted set is on the vehicle, not in storage.
    !ts.mounted && ts.storage_location ? `${t('tyres:fields.storageLocation')}: ${ts.storage_location}` : null,
    ts.purchase_date ? `${t('tyres:fields.purchaseDate')}: ${fmt.date(ts.purchase_date)}` : null,
    ts.distance_km != null && hasOdometer ? t('tyres:distance', { distance: fmt.distance(ts.distance_km, odometerUnit) }) : null,
  ].filter(Boolean).join(' · ')
}

/** Formatted latest tread measurement line using the reader's tread length unit. */
export function tyreTreadLine(m: TreadSummary | null, fmt: Formatter, t: TFunction): string | null {
  if (!m) return null
  const positions: [string, number | null][] = [
    ['fl', m.front_left_mm],
    ['fr', m.front_right_mm],
    ['rl', m.rear_left_mm],
    ['rr', m.rear_right_mm],
    ['f', m.front_mm],
    ['r', m.rear_mm],
  ]
  const values = positions
    .filter(([, v]) => v !== null)
    .map(([k, v]) => `${t(`tyres:tread.positions.${k}`)} ${fmt.lengthRange(v as number, null, 'tread')}`)
  if (values.length === 0) {
    if (m.min_depth_mm === null) return null
    return `${t('tyres:tread.latest', { date: fmt.date(m.measured_on) })}: ${t('tyres:tread.minDepth', { depth: fmt.lengthRange(m.min_depth_mm, null, 'tread') })}`
  }
  return `${t('tyres:tread.latest', { date: fmt.date(m.measured_on) })}: ${values.join(' · ')}`
}

/** The axle of a swap for display; null for both axles, so such swaps read as before. */
export function tyreSwapAxleLabel(axle: TyreAxle, t: TFunction): string | null {
  return axle === 'all' ? null : t(`tyres:axles.${axle}`)
}

/** Formatted mounted/unmounted set names for a tyre swap entry, with the axle when it is front or rear. */
export function tyreSwapSetsLine(sw: { mounted_set_name: string; unmounted_set_name: string; axle: TyreAxle }, t: TFunction): string {
  const sets = [
    sw.mounted_set_name ? t('tyres:swaps.mountedLabel', { name: sw.mounted_set_name }) : null,
    sw.unmounted_set_name ? t('tyres:swaps.unmountedLabel', { name: sw.unmounted_set_name }) : null,
  ].filter(Boolean)
  if (sets.length === 0) return ''
  return [...sets, tyreSwapAxleLabel(sw.axle, t)].filter(Boolean).join(' · ')
}

/** Title of a spare wheel in history exports and public share pages: its kind, brand and model. */
export function spareWheelTitle(sw: Pick<PublicSpareWheel, 'kind' | 'brand' | 'model'>, t: TFunction): string {
  return [t(`tyres:spare.kinds.${sw.kind}`), [sw.brand, sw.model].filter(Boolean).join(' ')].filter(Boolean).join(' · ')
}

/**
 * Single-line summary of a spare wheel: size, DOT, tread, wheel, location,
 * pressure, speed limit (in the vehicle's odometer unit), purchase and check dates.
 */
export function spareWheelDetails(sw: PublicSpareWheel, odometerUnit: DistanceUnit, fmt: Formatter, t: TFunction): string {
  const wheel = [sw.wheel_type ? t(`tyres:spare.wheelTypes.${sw.wheel_type}`) : null, sw.wheel_size || null].filter(Boolean).join(' ')
  return [
    sw.size ? `${t('tyres:fields.size')}: ${sw.size}` : null,
    sw.dot ? `DOT ${sw.dot}` : null,
    sw.tread_mm !== null ? `${t('tyres:spare.fields.tread')}: ${fmt.lengthRange(sw.tread_mm, null, 'tread')}` : null,
    wheel ? `${t('tyres:spare.fields.wheel')}: ${wheel}` : null,
    sw.location ? `${t('tyres:spare.fields.location')}: ${t(`tyres:spare.locations.${sw.location}`)}` : null,
    sw.pressure_bar !== null ? `${t('tyres:spare.fields.pressure')}: ${fmt.pressure(sw.pressure_bar)}` : null,
    sw.kind === 'space_saver' && sw.max_speed_kmh !== null ? t('tyres:spare.maxSpeedValue', { speed: fmt.speed(sw.max_speed_kmh, odometerUnit) }) : null,
    sw.purchase_date ? `${t('tyres:fields.purchaseDate')}: ${fmt.date(sw.purchase_date)}` : null,
    sw.last_checked_on ? `${t('tyres:spare.fields.lastChecked')}: ${fmt.date(sw.last_checked_on)}` : null,
  ].filter(Boolean).join(' · ')
}
