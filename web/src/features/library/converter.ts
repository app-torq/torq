import { parseNumber } from '../../lib/format'
import type { NumberFormat, User } from '../../lib/types'
import { DISTANCE, POWER, PRESSURE, QUANTITY, TORQUE, type UnitKey, type UnitSpec } from '../../lib/units'

// The unit converter's arithmetic (#255). Nothing here is stored.

export const conversionTypes = ['torque', 'volume', 'temperature', 'distance', 'pressure', 'power'] as const
export type ConversionType = (typeof conversionTypes)[number]

/** A unit of a conversion type; factor is relative to the type's metric unit. */
export type ConversionUnit = Pick<UnitSpec, 'factor' | 'label'> & {
  /** What the unit reads where the metric unit reads 0 (32 °F at 0 °C). */
  zero?: number
}

export const conversionUnits: Record<ConversionType, readonly ConversionUnit[]> = {
  torque: [TORQUE.nm, TORQUE.lbft, { factor: TORQUE.lbft.factor / 12, label: 'lbin' }, { factor: 0.0980665, label: 'kgfcm' }],
  volume: [QUANTITY.L, QUANTITY.mL, QUANTITY.qt, QUANTITY.fl_oz, QUANTITY.gal],
  temperature: [{ factor: 1, label: 'c' }, { factor: 5 / 9, label: 'f', zero: 32 }],
  distance: [DISTANCE.km, DISTANCE.mi],
  pressure: [PRESSURE.bar, PRESSURE.psi, PRESSURE.kpa],
  power: [POWER.kw, POWER.ps, POWER.hp],
}

/** The type named in the URL, torque when it is missing or unknown. */
export function readType(raw: string | null): ConversionType {
  return conversionTypes.find((type) => type === raw) ?? 'torque'
}

/** The unit of type with that label. */
export function findUnit(type: ConversionType, label: UnitKey): ConversionUnit {
  const unit = conversionUnits[type].find((u) => u.label === label)
  if (!unit) throw new Error(`no ${type} unit ${label}`)
  return unit
}

function toBase(value: number, unit: ConversionUnit): number {
  return (value - (unit.zero ?? 0)) * unit.factor
}

/** Converts value between two units of the same type (unrounded). */
export function convert(value: number, from: ConversionUnit, to: ConversionUnit): number {
  const result = toBase(value, from) / to.factor + (to.zero ?? 0)
  // The offset can leave noise around zero (3e-15 °F) that significant digits alone would show.
  const clean = from.zero === undefined && to.zero === undefined ? result : Math.round(result * 1e9) / 1e9
  return clean + 0 // turns -0 into 0
}

/** The most decimals a result is shown with: five significant digits, and never fewer than all whole digits. */
export function resultDecimals(value: number): number {
  const exponent = Number(value.toExponential(4).split('e')[1])
  return Math.min(20, Math.max(0, 4 - exponent))
}

/** Preferred units, as in the user's preferences. */
export type UnitPrefs = Pick<User, 'torque_unit' | 'volume_unit' | 'distance_unit' | 'pressure_unit' | 'power_unit'>

function preferredUnit(type: ConversionType, prefs: UnitPrefs): UnitKey {
  switch (type) {
    case 'torque': return prefs.torque_unit
    case 'volume': return prefs.volume_unit
    case 'distance': return prefs.distance_unit
    case 'pressure': return prefs.pressure_unit
    case 'power': return prefs.power_unit
    // There is no temperature preference; US quarts tell a US user, as for fuel in gallons.
    case 'temperature': return prefs.volume_unit === 'qt' ? 'f' : 'c'
  }
}

/** Each type's usual metric unit and its counterpart. */
const counterparts: Record<ConversionType, { metric: UnitKey; other: UnitKey }> = {
  torque: { metric: 'nm', other: 'lbft' },
  volume: { metric: 'l', other: 'qt' },
  temperature: { metric: 'c', other: 'f' },
  distance: { metric: 'km', other: 'mi' },
  pressure: { metric: 'bar', other: 'psi' },
  power: { metric: 'kw', other: 'hp' },
}

/** The units a type starts with: into the user's own unit, from the other system's. */
export function defaultUnits(type: ConversionType, prefs: UnitPrefs): { from: UnitKey; to: UnitKey } {
  const to = preferredUnit(type, prefs)
  const { metric, other } = counterparts[type]
  const isMetric = to === metric || to === 'kpa'
  return { from: isMetric ? other : metric, to }
}

const ABSOLUTE_ZERO_C = -273.15

/** What was typed: a value, the reason it can't be converted (a key under references:converter.errors), or null when empty. */
export type TypedValue = { value: number } | { error: 'invalid' | 'negative' | 'absoluteZero' } | null

export function readValue(raw: string, type: ConversionType, from: ConversionUnit, numberFormat: NumberFormat): TypedValue {
  if (raw.trim() === '') return null
  // "2,5" typed in the point format is a decimal comma, not a thousands group: read as 25 it would give a wrong torque.
  const text = numberFormat === 'point' && /^-?\d+,(\d{1,2}|\d{4,})$/.test(raw.trim()) ? raw.replace(',', '.') : raw
  const value = parseNumber(text, numberFormat)
  if (value === null) return { error: 'invalid' }
  if (type === 'temperature') {
    // The tolerance lets -459.67 °F, absolute zero itself, through.
    return toBase(value, from) < ABSOLUTE_ZERO_C - 1e-9 ? { error: 'absoluteZero' } : { value }
  }
  return value < 0 ? { error: 'negative' } : { value }
}
