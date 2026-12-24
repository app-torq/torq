import type { ServiceCategory } from '../../lib/types'
import { DISTANCE, fuelVolumeUnit, toMetric, type UnitSpec, type VolumeUnit } from '../../lib/units'

export type DateFormat = 'auto' | 'ymd' | 'dmy' | 'mdy'

function daysInMonth(year: number, month: number): number {
  switch (month) {
    case 2:
      return year % 4 === 0 && (year % 100 !== 0 || year % 400 === 0) ? 29 : 28
    case 4:
    case 6:
    case 9:
    case 11:
      return 30
    default:
      return 31
  }
}

function formatYmd(year: number, month: number, day: number): string | null {
  if (year < 1900 || year > 2100 || month < 1 || month > 12 || day < 1) {
    return null
  }
  if (day > daysInMonth(year, month)) {
    return null
  }
  return `${String(year).padStart(4, '0')}-${String(month).padStart(2, '0')}-${String(day).padStart(2, '0')}`
}

/**
 * Parses a date string into `YYYY-MM-DD`, validating calendar dates.
 * Supports ISO (`YYYY-MM-DD` and ISO timestamps), `DD.MM.YYYY`, `DD/MM/YYYY`, and `MM/DD/YYYY`.
 */
export function parseDate(raw: string, format: DateFormat = 'auto'): string | null {
  const s = raw.trim()
  if (s === '') return null

  const ymdMatch = /^(\d{4})[-/](\d{1,2})[-/](\d{1,2})(?:[T\s].*)?$/.exec(s)
  if (ymdMatch) {
    if (format === 'auto' || format === 'ymd') {
      return formatYmd(Number(ymdMatch[1]), Number(ymdMatch[2]), Number(ymdMatch[3]))
    }
    return null
  }

  const dotMatch = /^(\d{1,2})\.(\d{1,2})\.(\d{4})(?:\s.*)?$/.exec(s)
  if (dotMatch) {
    if (format === 'auto' || format === 'dmy') {
      return formatYmd(Number(dotMatch[3]), Number(dotMatch[2]), Number(dotMatch[1]))
    }
    return null
  }

  const sepMatch = /^(\d{1,2})([/-])(\d{1,2})\2(\d{4})(?:\s.*)?$/.exec(s)
  if (sepMatch) {
    if (format === 'ymd') return null
    const a = Number(sepMatch[1])
    const b = Number(sepMatch[3])
    const year = Number(sepMatch[4])

    if (format === 'dmy') {
      return formatYmd(year, b, a)
    }
    if (format === 'mdy') {
      return formatYmd(year, a, b)
    }
    // Auto mode on slash/dash DD/MM/YYYY vs MM/DD/YYYY: infer from > 12, else default to MDY.
    if (a > 12 && b <= 12) {
      return formatYmd(year, b, a)
    }
    if (b > 12 && a <= 12) {
      return formatYmd(year, a, b)
    }
    return formatYmd(year, a, b)
  }

  return null
}

/**
 * Parses a currency/cost string into non-negative integer cents.
 * Returns `null` for empty input and `NaN` for invalid or negative input.
 */
export function parseCostCents(raw: string): number | null {
  const trimmed = raw.trim()
  if (trimmed === '') return null

  if (trimmed.includes('-') || /^\(.*\)$/.test(trimmed)) {
    return Number.NaN
  }

  // Strip common currency symbols, ISO codes, spaces, and Swiss thousands apostrophes.
  const s = trimmed
    .replace(/[$€£¥₹]/g, '')
    .replace(/\b(?:CHF|USD|EUR|GBP|CAD|AUD|SEK|NOK|DKK|PLN|CZK|HUF|JPY|KR)\b/gi, '')
    .replace(/[\s'\u00A0\u202F]/g, '')

  const value = parseLocaleDecimal(s)
  if (Number.isNaN(value)) {
    return Number.NaN
  }
  return Math.round(value * 100)
}

/**
 * Parses a non-negative decimal written with either decimal separator
 * (`1.234,56`, `1,234.56`, `45,50`). Returns `NaN` for anything else.
 */
function parseLocaleDecimal(input: string): number {
  let s = input
  if (s === '' || /[^0-9.,]/.test(s)) {
    return Number.NaN
  }

  const lastComma = s.lastIndexOf(',')
  const lastDot = s.lastIndexOf('.')

  if (lastComma !== -1 && lastDot !== -1) {
    if (lastComma > lastDot) {
      // EU: 1.234,56
      s = s.replace(/\./g, '').replace(',', '.')
    } else {
      // US: 1,234.56
      s = s.replace(/,/g, '')
    }
  } else if (lastComma !== -1) {
    const commaCount = (s.match(/,/g) ?? []).length
    if (commaCount > 1) {
      if (!/^\d{1,3}(,\d{3})+$/.test(s)) return Number.NaN
      s = s.replace(/,/g, '')
    } else {
      const after = s.slice(lastComma + 1)
      if (after.length === 3 && /^[1-9]\d{0,2},\d{3}$/.test(s)) {
        s = s.replace(',', '')
      } else {
        s = s.replace(',', '.')
      }
    }
  } else if (lastDot !== -1) {
    const dotCount = (s.match(/\./g) ?? []).length
    if (dotCount > 1) {
      if (!/^\d{1,3}(\.\d{3})+$/.test(s)) return Number.NaN
      s = s.replace(/\./g, '')
    }
  }

  if (!/^\d+(?:\.\d+)?$/.test(s)) {
    return Number.NaN
  }

  const value = Number(s)
  if (!Number.isFinite(value) || value < 0) {
    return Number.NaN
  }
  return value
}

/** The unit fuel amounts in an imported file are in. */
export type ImportVolumeUnit = 'l' | 'gal_us' | 'gal_uk'

/** mL per import volume unit; UK gallons exist only here, nobody is shown them. */
export const IMPORT_VOLUME: Record<ImportVolumeUnit, UnitSpec> = {
  l: { factor: 1000, decimals: 3, label: 'l' },
  gal_us: { factor: 3785.411784, decimals: 3, label: 'gal' },
  gal_uk: { factor: 4546.09, decimals: 3, label: 'gal' },
}

/** The amount unit to assume for a user's volume preference. */
export function defaultImportVolumeUnit(volume: VolumeUnit | undefined): ImportVolumeUnit {
  return fuelVolumeUnit(volume) === 'gal' ? 'gal_us' : 'l'
}

/**
 * Parses a fuel amount in `unit` into integer mL at the UI edge.
 * Returns `null` for empty input and `NaN` for invalid, zero or negative input.
 */
export function parseVolumeMl(raw: string, unit: ImportVolumeUnit): number | null {
  const trimmed = raw.trim()
  if (trimmed === '') return null
  if (trimmed.includes('-')) return Number.NaN

  const s = trimmed
    .replace(/\s*(?:litres?|liters?|l|gallons?|gal)\s*$/i, '')
    .replace(/[\s'\u00A0\u202F]/g, '')
  const value = parseLocaleDecimal(s)
  return volumeToMl(value, unit)
}

/** Converts an amount in `unit` to integer mL; `NaN` unless it comes out positive. */
export function volumeToMl(value: number, unit: ImportVolumeUnit): number {
  if (!Number.isFinite(value) || value <= 0) return Number.NaN
  const ml = toMetric(value, IMPORT_VOLUME[unit], true)
  return ml > 0 ? ml : Number.NaN
}

const TRUE_WORDS = new Set(['true', '1', 'yes', 'y', 'ja', 'j'])
const FALSE_WORDS = new Set(['false', '0', 'no', 'n', 'nein'])

/** Reads a yes/no cell (True/False, 1/0, yes/no, ja/nein); anything else gives `fallback`. */
export function parseBool(raw: unknown, fallback: boolean): boolean {
  if (typeof raw === 'boolean') return raw
  if (typeof raw === 'number') return raw !== 0
  if (typeof raw !== 'string') return fallback
  const s = raw.trim().toLowerCase()
  if (TRUE_WORDS.has(s)) return true
  if (FALSE_WORDS.has(s)) return false
  return fallback
}

/**
 * Parses an odometer value in `unit` (`km` or `mi`) and converts miles to km at the UI edge.
 * Returns `null` for empty input and `NaN` for invalid or negative input.
 */
export function parseOdometerKm(raw: string, unit: 'km' | 'mi'): number | null {
  const trimmed = raw.trim()
  if (trimmed === '') return null

  if (trimmed.includes('-')) {
    return Number.NaN
  }

  let s = trimmed
    .replace(/\s*(?:kilometers?|kilometres?|km|miles?|mi)\s*$/i, '')
    .replace(/[\s'\u00A0\u202F]/g, '')

  if (s === '' || /[^0-9.,]/.test(s)) {
    return Number.NaN
  }

  const lastComma = s.lastIndexOf(',')
  const lastDot = s.lastIndexOf('.')

  if (lastComma !== -1 && lastDot !== -1) {
    if (lastComma > lastDot) {
      s = s.replace(/\./g, '').replace(',', '.')
    } else {
      s = s.replace(/,/g, '')
    }
  } else if (lastComma !== -1) {
    if (/^[1-9]\d{0,2}(,\d{3})+$/.test(s)) {
      s = s.replace(/,/g, '')
    } else if ((s.match(/,/g) ?? []).length === 1) {
      s = s.replace(',', '.')
    } else {
      return Number.NaN
    }
  } else if (lastDot !== -1) {
    if (/^[1-9]\d{0,2}(\.\d{3})+$/.test(s)) {
      s = s.replace(/\./g, '')
    } else if ((s.match(/\./g) ?? []).length > 1) {
      return Number.NaN
    }
  }

  if (!/^\d+(?:\.\d+)?$/.test(s)) {
    return Number.NaN
  }

  const value = Number(s)
  if (!Number.isFinite(value) || value < 0) {
    return Number.NaN
  }
  return toMetric(value, DISTANCE[unit], true)
}

const FUEL_PART_PHRASES_RE =
  /(?:^|[^\p{L}\p{N}])(?:fuel|gas|gasoline|petrol|diesel|kraftstoff|benzin)[\s-]*(?:filters?|pumps?|pumpe|injectors?|lines?|hoses?|rails?|caps?|senders?|sending\s+units?|gauges?|pressures?|sensors?|regulators?|valves?|struts?|springs?|shocks?|additives?|cleaners?|stabilizers?|treatments?)(?=$|[^\p{L}\p{N}])/giu

const FUEL_TERMS_RE =
  /(?:^|[^\p{L}\p{N}])(?:fuel|gas|gasoline|petrol|diesel|refuel(?:ing|ed)?|fill[\s-]?up|tanken|kraftstoff|benzin)(?=$|[^\p{L}\p{N}])/iu

const COMPLIANCE_TERMS_RE =
  /(?:^|[^\p{L}\p{N}])(?:tax|taxes|insurance|registration|inspection|tüv|tuv|mot|hu\/au|hu|au|toll|tolls|steuer|kfz-steuer|versicherung|zulassung|maut|vignette)(?=$|[^\p{L}\p{N}])/iu

/**
 * Classifies whether a record should be skipped due to Constitution Hard Non-Goals
 * (`fuel` or `compliance`). Component replacements like "Fuel filter" or "Fuel pump"
 * are NOT treated as fuel fill-ups.
 */
export function classifySkipReason(text: string): 'fuel' | 'compliance' | null {
  const s = text.trim()
  if (s === '') return null

  const withoutFuelParts = s.replace(FUEL_PART_PHRASES_RE, ' ')
  if (FUEL_TERMS_RE.test(withoutFuelParts)) {
    return 'fuel'
  }
  if (COMPLIANCE_TERMS_RE.test(s)) {
    return 'compliance'
  }
  return null
}

const BUILTIN_LABELS: Record<string, readonly string[]> = {
  engine_oil: ['engine oil & filter', 'motoröl & filter'],
  transmission_fluid: ['transmission fluid', 'getriebeöl'],
  brake_fluid: ['brake fluid', 'bremsflüssigkeit'],
  coolant: ['coolant', 'kühlmittel'],
  differential_fluid: ['differential fluid', 'differenzialöl'],
  air_filter: ['air filter', 'luftfilter'],
  cabin_filter: ['cabin filter', 'innenraumfilter'],
  fuel_filter: ['fuel filter', 'kraftstofffilter'],
  spark_glow_plugs: ['spark/glow plugs', 'zünd-/glühkerzen'],
  // The archived "Brake Pads/Rotors" (issue #211) can't take new entries; its labels map to pads.
  brake_pads: ['brake pads', 'bremsbeläge', 'brake pads/rotors', 'bremsbeläge/-scheiben', 'brake_pads_rotors'],
  brake_rotors: ['brake rotors', 'brake discs', 'bremsscheiben'],
  timing_belt_chain: ['timing belt/chain', 'zahnriemen/steuerkette'],
  // No bare "v-belt"/"keilriemen": an exact label wins over a custom category of that name,
  // which some users created before this one was built in. KEYWORD_RULES catches them.
  v_belt: ['v-belt/serpentine belt', 'keilriemen/keilrippenriemen'],
  chain_maintenance: ['chain: clean, lube, adjust', 'kette: reinigen, schmieren, spannen'],
  chain_sprockets: ['chain and sprockets', 'kettensatz'],
  valve_clearance: ['valve clearance check', 'ventilspiel prüfen'],
  fork_oil: ['fork oil', 'gabelöl'],
  final_drive_oil: ['final drive oil', 'kardanöl'],
  drive_belt: ['drive belt', 'zahnriemen (antrieb)'],
  fork_service: ['fork service', 'gabelservice'],
  rear_shock_service: ['rear shock service', 'federbeinservice'],
  tyres: ['tires', 'tyres', 'reifen'],
  other: ['other', 'sonstiges'],
}

interface KeywordRule {
  builtinKey: string
  tokens?: readonly string[]
  stems?: readonly string[]
}

// Ordered from most specific to most general so e.g. "brake fluid" matches before "brake".
const KEYWORD_RULES: readonly KeywordRule[] = [
  { builtinKey: 'fuel_filter', tokens: ['fuel filter', 'fuel filters'], stems: ['kraftstofffilter', 'benzinfilter', 'dieselfilter'] },
  { builtinKey: 'air_filter', tokens: ['air filter', 'air filters'], stems: ['luftfilter'] },
  { builtinKey: 'cabin_filter', tokens: ['cabin filter', 'cabin filters', 'cabin air', 'pollen filter'], stems: ['innenraumfilter', 'pollenfilter'] },
  { builtinKey: 'brake_fluid', tokens: ['brake fluid'], stems: ['bremsflüssigkeit', 'bremsfluessigkeit'] },
  { builtinKey: 'transmission_fluid', tokens: ['transmission', 'gearbox', 'atf'], stems: ['getriebeöl', 'getriebe'] },
  { builtinKey: 'differential_fluid', tokens: ['differential', 'diff oil', 'diff fluid'], stems: ['differenzial'] },
  { builtinKey: 'final_drive_oil', tokens: ['final drive'], stems: ['kardanöl', 'kardan'] },
  { builtinKey: 'fork_oil', tokens: ['fork oil'], stems: ['gabelöl'] },
  { builtinKey: 'fork_service', tokens: ['fork service', 'fork'], stems: ['gabelservice', 'gabel'] },
  { builtinKey: 'rear_shock_service', tokens: ['rear shock', 'shock service'], stems: ['federbeinservice', 'federbein'] },
  {
    builtinKey: 'engine_oil',
    tokens: ['oil filter', 'oil filters', 'engine oil', 'motor oil', 'oil change', 'oil', 'öl'],
    stems: ['motoröl', 'ölwechsel', 'ölfilter'],
  },
  { builtinKey: 'coolant', tokens: ['coolant', 'antifreeze'], stems: ['kühlmittel', 'kühlflüssigkeit'] },
  { builtinKey: 'spark_glow_plugs', tokens: ['spark plug', 'spark plugs', 'glow plug', 'glow plugs', 'spark'], stems: ['zündkerz', 'glühkerz'] },
  { builtinKey: 'timing_belt_chain', tokens: ['timing belt', 'timing chain', 'cam belt', 'timing'], stems: ['zahnriemen', 'steuerkette'] },
  {
    builtinKey: 'v_belt',
    tokens: [
      'v-belt', 'v-belts', 'v belt', 'v belts', 'vee belt', 'serpentine belt', 'ribbed belt', 'poly v belt', 'poly-v belt',
      'auxiliary belt', 'accessory belt', 'alternator belt', 'fan belt',
    ],
    stems: ['keilriemen', 'rippenriemen'],
  },
  // The toothed final-drive belt of motorcycles, not the V-belt.
  { builtinKey: 'drive_belt', tokens: ['drive belt'] },
  { builtinKey: 'brake_rotors', tokens: ['brake rotor', 'brake rotors', 'brake disc', 'brake discs', 'rotor', 'rotors'], stems: ['bremsscheibe'] },
  // Generic "brakes"/"Bremse" means pads, the part changed most often.
  { builtinKey: 'brake_pads', tokens: ['brake pad', 'brake pads', 'brakes', 'brake'], stems: ['bremsbelag', 'bremsbeläge', 'bremsklotz', 'bremsklötz', 'bremse'] },
  { builtinKey: 'chain_sprockets', tokens: ['chain and sprocket', 'chain and sprockets', 'sprocket', 'sprockets'], stems: ['kettensatz'] },
  { builtinKey: 'chain_maintenance', tokens: ['chain'], stems: ['kette'] },
  { builtinKey: 'valve_clearance', tokens: ['valve clearance', 'valve', 'valves'], stems: ['ventilspiel', 'ventil'] },
  { builtinKey: 'tyres', tokens: ['tire', 'tyre', 'tires', 'tyres'], stems: ['reifen'] },
]

function containsKeyword(haystackLower: string, keyword: string): boolean {
  const escaped = keyword.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')
  const re = new RegExp(`(?:^|[^\\p{L}\\p{N}])${escaped}(?=$|[^\\p{L}\\p{N}])`, 'iu')
  return re.test(haystackLower)
}

/**
 * Matches free-text category or description strings against torq's built-in
 * and custom service categories (English and German), falling back to `fallbackId`.
 */
export function matchCategory(text: string, categories: ServiceCategory[], fallbackId: number): number {
  const q = text.trim().toLowerCase()
  if (q === '') return fallbackId

  // Archived categories take no new entries.
  const active = categories.filter((c) => !c.archived)
  const byBuiltinKey = new Map<string, ServiceCategory>()
  for (const cat of active) {
    if (cat.builtin_key) {
      const key = cat.builtin_key.toLowerCase()
      byBuiltinKey.set(key, cat)
      if (q === key) return cat.id
      const labels = BUILTIN_LABELS[key]
      if (labels?.includes(q)) return cat.id
    }
    if (cat.custom_name && cat.custom_name.trim().toLowerCase() === q) {
      return cat.id
    }
  }

  for (const rule of KEYWORD_RULES) {
    const cat = byBuiltinKey.get(rule.builtinKey)
    if (!cat) continue
    if (rule.tokens?.some((kw) => containsKeyword(q, kw)) || rule.stems?.some((stem) => q.includes(stem))) {
      return cat.id
    }
  }

  for (const cat of active) {
    if (cat.custom_name) {
      const name = cat.custom_name.trim().toLowerCase()
      if (name !== '' && containsKeyword(q, name)) {
        return cat.id
      }
    }
  }

  return fallbackId
}
