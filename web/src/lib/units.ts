// Display units (Constitution 3.0.0, "Metric storage"). Values are stored and
// sent in metric units: km, mL, Nm, bar, cm³ and W. These helpers convert
// only where a value is shown or typed.

export type DistanceUnit = 'km' | 'mi'
/** Capacities: litres or US quarts. */
export type VolumeUnit = 'l' | 'qt'
export type TorqueUnit = 'nm' | 'lbft'
export type PressureUnit = 'bar' | 'psi' | 'kpa'
export type DisplacementUnit = 'cc' | 'l' | 'ci'
export type PowerUnit = 'kw' | 'ps' | 'hp'
/** Small lengths: valve clearance, spark plug gap, sag. */
export type LengthUnit = 'mm' | 'in'
/** The unit a service item's quantity was entered in. */
export type QuantityUnit = 'L' | 'mL' | 'qt' | 'gal' | 'fl_oz'

/** How fuel economy is shown (API level 35, #184). */
export type FuelEconomyUnit = 'l_per_100km' | 'km_per_l' | 'mpg_us' | 'mpg_uk'
export const FUEL_ECONOMY_UNITS: readonly FuelEconomyUnit[] = ['l_per_100km', 'km_per_l', 'mpg_us', 'mpg_uk']
/** Fuel amounts: litres, or US gallons for users who see capacities in quarts. */
export type FuelVolumeUnit = 'l' | 'gal'

/** Keys under common:units. */
export type UnitKey = 'km' | 'mi' | 'l' | 'ml' | 'qt' | 'gal' | 'fl_oz' | 'nm' | 'lbft' | 'lbin' | 'kgfcm' | 'c' | 'f' | 'bar' | 'psi' | 'kpa' | 'cc' | 'ci' | 'kw' | 'ps' | 'hp' | 'h' | 'min' | 'mm' | 'cm' | 'm' | 'in' | 'ft' | 'l_per_100km' | 'km_per_l' | 'mpg' | 'kmh' | 'mph' | 'kg' | 'lb'

/** A display unit: how many stored metric units one of it is, and its decimals. */
export interface UnitSpec {
  /** Stored metric units per display unit, e.g. 1.609344 km per mile. */
  factor: number
  /** Decimals shown and accepted. */
  decimals: number
  label: UnitKey
}

export const DISTANCE: Record<DistanceUnit, UnitSpec> = {
  km: { factor: 1, decimals: 0, label: 'km' },
  mi: { factor: 1.609344, decimals: 0, label: 'mi' },
}

/** Speeds, stored in km/h and shown in a vehicle's odometer unit (km/h or mph). */
export const SPEED: Record<DistanceUnit, UnitSpec> = {
  km: { factor: 1, decimals: 0, label: 'kmh' },
  mi: { factor: 1.609344, decimals: 0, label: 'mph' },
}

/** Capacities, stored in mL. */
export const VOLUME: Record<VolumeUnit, UnitSpec> = {
  l: { factor: 1000, decimals: 3, label: 'l' },
  qt: { factor: 946.352946, decimals: 2, label: 'qt' },
}

/** Service item quantities, stored in mL. */
export const QUANTITY: Record<QuantityUnit, UnitSpec> = {
  L: { factor: 1000, decimals: 3, label: 'l' },
  mL: { factor: 1, decimals: 0, label: 'ml' },
  qt: { factor: 946.352946, decimals: 2, label: 'qt' },
  gal: { factor: 3785.411784, decimals: 2, label: 'gal' },
  fl_oz: { factor: 29.5735295625, decimals: 1, label: 'fl_oz' },
}

export const TORQUE: Record<TorqueUnit, UnitSpec> = {
  nm: { factor: 1, decimals: 1, label: 'nm' },
  lbft: { factor: 1.3558179483, decimals: 1, label: 'lbft' },
}

export const PRESSURE: Record<PressureUnit, UnitSpec> = {
  bar: { factor: 1, decimals: 2, label: 'bar' },
  psi: { factor: 0.0689475729, decimals: 1, label: 'psi' },
  kpa: { factor: 0.01, decimals: 0, label: 'kpa' },
}

export const DISPLACEMENT: Record<DisplacementUnit, UnitSpec> = {
  cc: { factor: 1, decimals: 0, label: 'cc' },
  l: { factor: 1000, decimals: 1, label: 'l' },
  ci: { factor: 16.387064, decimals: 0, label: 'ci' },
}

/** Power, stored in W. */
export const POWER: Record<PowerUnit, UnitSpec> = {
  kw: { factor: 1000, decimals: 0, label: 'kw' },
  ps: { factor: 735.49875, decimals: 0, label: 'ps' },
  hp: { factor: 745.69987158, decimals: 0, label: 'hp' },
}

/**
 * Small lengths, stored in mm, per kind: "fine" for valve clearance and spark
 * plug gap (shown with all decimals), "sag" for suspension sag, "tread" for
 * tyre tread depth, "wear" for brake pad and disc thickness. Mirrors
 * lengthUnits in internal/i18n/units.go, except "wear", which the server
 * never formats.
 */
export type LengthKind = 'fine' | 'sag' | 'tread' | 'wear'
export const LENGTH: Record<LengthKind, Record<LengthUnit, UnitSpec>> = {
  fine: { mm: { factor: 1, decimals: 2, label: 'mm' }, in: { factor: 25.4, decimals: 3, label: 'in' } },
  sag: { mm: { factor: 1, decimals: 1, label: 'mm' }, in: { factor: 25.4, decimals: 2, label: 'in' } },
  tread: { mm: { factor: 1, decimals: 1, label: 'mm' }, in: { factor: 25.4, decimals: 2, label: 'in' } },
  wear: { mm: { factor: 1, decimals: 1, label: 'mm' }, in: { factor: 25.4, decimals: 3, label: 'in' } },
}

/** Fuel amounts, stored in mL; pump displays show two (litres) or three (gallons) decimals. */
export const FUEL_VOLUME: Record<FuelVolumeUnit, UnitSpec> = {
  l: { factor: 1000, decimals: 2, label: 'l' },
  gal: { factor: 3785.411784, decimals: 3, label: 'gal' },
}

/** The fuel unit for a volume preference: nobody buys fuel by the quart. */
export function fuelVolumeUnit(volume: VolumeUnit | undefined): FuelVolumeUnit {
  return volume === 'qt' ? 'gal' : 'l'
}

/**
 * The price of fuel per unit, typed and shown in currency units (1.799 per
 * litre) and stored in cents per litre (179.9), with sub-cent precision.
 */
export function fuelPriceSpec(unit: FuelVolumeUnit): UnitSpec {
  return { factor: 100_000 / FUEL_VOLUME[unit].factor, decimals: 3, label: FUEL_VOLUME[unit].label }
}

const KM_PER_MILE = 1.609344
const ML_PER_US_GALLON = 3785.411784
const ML_PER_UK_GALLON = 4546.09

/** Economy units with their label under common:units and the decimals shown. */
export const ECONOMY: Record<FuelEconomyUnit, { label: UnitKey; decimals: number }> = {
  l_per_100km: { label: 'l_per_100km', decimals: 1 },
  km_per_l: { label: 'km_per_l', decimals: 1 },
  mpg_us: { label: 'mpg', decimals: 1 },
  mpg_uk: { label: 'mpg', decimals: 1 },
}

/**
 * Fuel economy of volumeMl burnt over distanceKm in unit; null when either is
 * not positive.
 */
export function economyIn(distanceKm: number, volumeMl: number, unit: FuelEconomyUnit): number | null {
  if (!(distanceKm > 0) || !(volumeMl > 0)) return null
  switch (unit) {
    case 'km_per_l':
      return distanceKm / (volumeMl / 1000)
    case 'mpg_us':
      return distanceKm / KM_PER_MILE / (volumeMl / ML_PER_US_GALLON)
    case 'mpg_uk':
      return distanceKm / KM_PER_MILE / (volumeMl / ML_PER_UK_GALLON)
    default:
      return volumeMl / 1000 / distanceKm * 100
  }
}

/** Quantity units offered per volume preference, large unit first. */
export const QUANTITY_UNITS: Record<VolumeUnit, QuantityUnit[]> = {
  l: ['L', 'mL'],
  qt: ['qt', 'gal', 'fl_oz'],
}

/** A distance in km as a whole number in unit, e.g. for placeholders. */
export function kmIn(km: number, unit: DistanceUnit): number {
  return Math.round(km / DISTANCE[unit].factor)
}

/** Converts a stored metric value to the display unit (unrounded). */
export function fromMetric(value: number, spec: UnitSpec): number {
  return value / spec.factor
}

/**
 * Converts a value in the display unit to the stored metric value: whole
 * numbers for integer columns (km, mL, cm³, W), otherwise four decimals,
 * which keeps a value typed in psi or lb-ft stable when it is read back.
 */
export function toMetric(value: number, spec: UnitSpec, integer: boolean): number {
  const v = value * spec.factor
  return integer ? Math.round(v) : Math.round(v * 10_000) / 10_000
}

// --- Tool sizes (#185) ---

/**
 * Units a tool size is typed in. Sizes are stored in mm and shown in the
 * tool's own standard: an SAE socket is a 3/8″ socket whatever the user's
 * preferences say.
 */
export type ToolSizeUnit = 'mm' | 'cm' | 'm' | 'in' | 'ft'

/** mm per unit. */
export const TOOL_SIZE_FACTOR: Record<ToolSizeUnit, number> = { mm: 1, cm: 10, m: 1000, in: 25.4, ft: 304.8 }

/** The units offered for a standard: inch and feet for SAE, metric otherwise. */
export function toolSizeUnits(standard: string): ToolSizeUnit[] {
  return standard === 'sae' ? ['in', 'ft'] : ['mm', 'cm', 'm']
}

/** How close a size must be to a 1/64″ step (or whole feet) to show as one, in mm. */
const FRACTION_TOLERANCE_MM = 0.01

function gcd(a: number, b: number): number {
  return b === 0 ? a : gcd(b, a % b)
}

/** A size in mm as whole feet, or null when it isn't a whole number of feet. */
function wholeFeet(sizeMm: number): number | null {
  const ft = Math.round(sizeMm / TOOL_SIZE_FACTOR.ft)
  return ft >= 1 && Math.abs(ft * TOOL_SIZE_FACTOR.ft - sizeMm) <= FRACTION_TOLERANCE_MM ? ft : null
}

/** A size in mm as reduced inch fraction parts, or null when it isn't near a 1/64″ step. */
function inchFraction(sizeMm: number): { whole: number; num: number; den: number } | null {
  const n64 = Math.round((sizeMm / TOOL_SIZE_FACTOR.in) * 64)
  if (n64 <= 0 || Math.abs((n64 / 64) * TOOL_SIZE_FACTOR.in - sizeMm) > FRACTION_TOLERANCE_MM) return null
  const whole = Math.floor(n64 / 64)
  const rem = n64 % 64
  if (rem === 0) return { whole, num: 0, den: 1 }
  const g = gcd(rem, 64)
  return { whole, num: rem / g, den: 64 / g }
}

function fractionText(f: { whole: number; num: number; den: number }, whole: (n: number) => string): string {
  if (f.num === 0) return whole(f.whole)
  const frac = `${String(f.num)}/${String(f.den)}`
  return f.whole === 0 ? frac : `${whole(f.whole)} ${frac}`
}

/** What formatToolSize needs from a Formatter, plus the unit labels (common:units). */
export interface ToolSizeFormat {
  number: (n: number, opts?: { decimals?: number; maxDecimals?: number }) => string
  unit: (u: UnitKey) => string
}

/**
 * A tool size in mm as shown in its standard: SAE as the nearest 1/64″
 * fraction ("3/8″", "1 1/4″") when within 0.01 mm, otherwise decimal inches,
 * and whole feet from 1 ft ("2 ft"); metric or no standard in mm below
 * 1000 mm ("10 mm", "12.5 mm") and m from there.
 */
export function formatToolSize(sizeMm: number, standard: string, fmt: ToolSizeFormat): string {
  if (standard === 'sae') {
    const ft = wholeFeet(sizeMm)
    if (ft !== null) return `${fmt.number(ft)} ${fmt.unit('ft')}`
    const f = inchFraction(sizeMm)
    if (f !== null) return `${fractionText(f, (n) => fmt.number(n))}″`
    return `${fmt.number(sizeMm / TOOL_SIZE_FACTOR.in, { decimals: 2 })}″`
  }
  if (sizeMm >= 1000) return `${fmt.number(sizeMm / 1000, { maxDecimals: 3 })} ${fmt.unit('m')}`
  return `${fmt.number(sizeMm, { maxDecimals: 2 })} ${fmt.unit('mm')}`
}

/** The unit a stored size is edited in: the one formatToolSize shows it in. */
export function toolSizeUnitFor(sizeMm: number | null, standard: string): ToolSizeUnit {
  if (standard === 'sae') return sizeMm !== null && wholeFeet(sizeMm) !== null ? 'ft' : 'in'
  return sizeMm !== null && sizeMm >= 1000 ? 'm' : 'mm'
}

/** Input text for a size in mm in unit: inches as a fraction when the size is one ("3/8", "1 1/4"). */
export function toolSizeInput(sizeMm: number | null, unit: ToolSizeUnit, decimalSeparator: '.' | ',' = '.'): string {
  if (sizeMm === null) return ''
  if (unit === 'in') {
    const f = inchFraction(sizeMm)
    if (f !== null) return fractionText(f, String)
  }
  const s = String(Number((sizeMm / TOOL_SIZE_FACTOR[unit]).toFixed(4)))
  return decimalSeparator === ',' ? s.replace('.', ',') : s
}

/**
 * Parses a typed size in unit into mm (four decimals): null for empty text,
 * undefined when it doesn't parse or isn't positive. Accepts "." or "," as
 * the decimal separator (sizes need no grouping), and for inches fractions
 * like "3/8", "1 1/4" or "1-1/4" and a trailing ″ or ".
 */
export function parseToolSize(text: string, unit: ToolSizeUnit): number | null | undefined {
  let s = text.trim()
  if (s === '') return null
  if (unit === 'in') s = s.replace(/\s*(″|"|in)$/i, '')
  let value: number | undefined
  const fraction = unit === 'in' ? /^(?:(\d+)(?:\s+|-))?(\d+)\/(\d+)$/.exec(s) : null
  if (fraction) {
    const den = Number(fraction[3])
    if (den === 0) return undefined
    value = Number(fraction[1] ?? 0) + Number(fraction[2]) / den
  } else {
    const normalized = s.replace(',', '.')
    if (!/^\d+(\.\d+)?$|^\.\d+$/.test(normalized)) return undefined
    value = Number(normalized)
  }
  if (!(value > 0) || !Number.isFinite(value)) return undefined
  return Math.round(value * TOOL_SIZE_FACTOR[unit] * 10_000) / 10_000
}

/** Unit choices of the presets offered in the preferences and at setup. */
export interface UnitChoices {
  distance_unit: DistanceUnit
  volume_unit: VolumeUnit
  torque_unit: TorqueUnit
  pressure_unit: PressureUnit
  displacement_unit: DisplacementUnit
  power_unit: PowerUnit
  length_unit: LengthUnit
}

export type UnitPreset = 'metric' | 'us' | 'uk'

export const UNIT_PRESETS: Record<UnitPreset, UnitChoices> = {
  metric: { distance_unit: 'km', volume_unit: 'l', torque_unit: 'nm', pressure_unit: 'bar', displacement_unit: 'cc', power_unit: 'kw', length_unit: 'mm' },
  us: { distance_unit: 'mi', volume_unit: 'qt', torque_unit: 'lbft', pressure_unit: 'psi', displacement_unit: 'l', power_unit: 'hp', length_unit: 'in' },
  uk: { distance_unit: 'mi', volume_unit: 'l', torque_unit: 'nm', pressure_unit: 'psi', displacement_unit: 'cc', power_unit: 'hp', length_unit: 'mm' },
}

/** The preset whose choices equal c, if any. */
export function presetOf(c: UnitChoices): UnitPreset | null {
  for (const [name, p] of Object.entries(UNIT_PRESETS) as [UnitPreset, UnitChoices][]) {
    if ((Object.keys(p) as (keyof UnitChoices)[]).every((k) => p[k] === c[k])) return name
  }
  return null
}
