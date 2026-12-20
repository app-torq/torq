import type {
  BatchAccessoryInput,
  BatchFillUpInput,
  BatchImportRequest,
  BatchRepairInput,
  BatchServiceInput,
  ServiceCategory,
} from '../../lib/types'
import { DISTANCE, toMetric } from '../../lib/units'
import {
  classifySkipReason,
  matchCategory,
  parseBool,
  parseCostCents,
  parseDate,
  parseOdometerKm,
  parseVolumeMl,
  volumeToMl,
  type DateFormat,
  type ImportVolumeUnit,
} from './parse'

export type ImportSource =
  | 'lubelogger_service'
  | 'lubelogger_repair'
  | 'lubelogger_upgrade'
  | 'hammond_json'
  | 'hammond_csv'
  | 'generic_csv'

export interface ColumnMapping {
  date: number | null
  odometer: number | null
  description: number | null
  category: number | null
  cost: number | null
  notes: number | null
  recordType: number | null
  brand: number | null
  specification: number | null
  oemPartNumber: number | null
  aftermarketPartNumber: number | null
  /** Fuel CSVs only: the amount column. */
  volume: number | null
  /** Fuel CSVs only: yes means a full tank. */
  fullTank: number | null
  /** Fuel CSVs only: yes means a partial fill (LubeLogger's inverse of fullTank). */
  partialFill: number | null
  /** Fuel CSVs only: yes means the fill-up before this one was not logged. */
  missedPrevious: number | null
}

export type ImportRecordKind = 'service' | 'repair' | 'accessory' | 'fill_up' | 'skip'
export type SkipReason = 'fuel' | 'compliance' | 'user'

export interface ParsedImportRow {
  rowIndex: number
  kind: ImportRecordKind
  skipReason?: SkipReason
  date: string
  odometerKm: number | null
  description: string
  categoryId: number
  costCents: number | null
  notes: string
  brand: string
  specification: string
  oemPartNumber: string
  aftermarketPartNumber: string
  /** Fill-ups: the amount in mL, null when missing or invalid. */
  volumeMl: number | null
  fullTank: boolean
  missedPrevious: boolean
  parseError?: string
}

const NO_FILL_UP = { volumeMl: null, fullTank: false, missedPrevious: false } as const

export interface BuildRowsOptions {
  source: ImportSource
  mapping: ColumnMapping
  distanceUnit: 'km' | 'mi'
  dateFormat: DateFormat
  defaultKind: 'service' | 'repair' | 'accessory'
  defaultCategoryId: number
  categories: ServiceCategory[]
  /** The unit fill-up amounts are in; litres when omitted. */
  volumeUnit?: ImportVolumeUnit
}

export interface BuildRowsResult {
  rows: ParsedImportRow[]
  skippedFuel: number
  skippedCompliance: number
}

// odoReading and totalAmount are left out: Hammond's expense exports use them too.
const FUEL_HEADER_TOKENS = new Set([
  'fuelconsumed',
  'gallons',
  'liters',
  'litres',
  'isfilltofull',
  'partial_fuelup',
  'partialfuelup',
  'missed_fuelup',
  'missedfuelup',
  'fuelup_date',
  'fuelupdate',
  'fuelquantity',
  'fuel_quantity',
  'istankfull',
  'is_tank_full',
  'hasmissedfillup',
  'has_missed_fillup',
  'perunitprice',
  'per_unit_price',
])

/**
 * Returns true if the CSV headers look like a fuel export: LubeLogger's Fuel / Gas
 * CSV or Hammond's fill-ups. Every row of such a file is a fill-up.
 */
export function isFuelCSV(headers: string[]): boolean {
  return headers.some((h) => {
    const trimmed = h.trim().toLowerCase()
    const compact = trimmed.replace(/[\s-]+/g, '')
    return FUEL_HEADER_TOKENS.has(trimmed) || FUEL_HEADER_TOKENS.has(compact)
  })
}

function normalizeHeader(h: string): string {
  return h.trim().toLowerCase().replace(/[\s_-]+/g, '')
}

function findColumn(headers: string[], aliases: readonly string[], used: Set<number>): number | null {
  const normalized = headers.map(normalizeHeader)
  for (const alias of aliases) {
    const idx = normalized.findIndex((h, i) => !used.has(i) && h === alias)
    if (idx !== -1) {
      used.add(idx)
      return idx
    }
  }
  return null
}

/**
 * Guesses the column mapping from CSV headers and source preset (case-insensitive).
 */
export function guessColumnMapping(headers: string[], source: ImportSource): ColumnMapping {
  const used = new Set<number>()

  const dateAliases =
    source.startsWith('lubelogger_')
      ? ['date', 'datepurchased', 'servicedate', 'completedon', 'installedon', 'datum']
      : ['date', 'servicedate', 'completedon', 'installedon', 'performedon', 'datepurchased', 'createdat', 'datum']

  const date = findColumn(headers, dateAliases, used)
  const odometer = findColumn(
    headers,
    ['odometer', 'odometerkm', 'odometermi', 'odoreading', 'mileage', 'km', 'miles', 'distance', 'kilometerstand', 'tachostand'],
    used,
  )
  const description = findColumn(
    headers,
    ['description', 'title', 'name', 'summary', 'work', 'workdone', 'service', 'item', 'beschreibung', 'titel'],
    used,
  )
  const recordType = findColumn(headers, ['recordtype', 'type', 'kind', 'entrytype', 'typ', 'art'], used)
  const category = findColumn(headers, ['category', 'categories', 'servicecategory', 'kategorie'], used)
  const cost = findColumn(
    headers,
    ['cost', 'totalamount', 'amount', 'price', 'total', 'totalcost', 'expense', 'kosten', 'betrag', 'preis'],
    used,
  )
  const notes = findColumn(headers, ['notes', 'note', 'comments', 'comment', 'details', 'memo', 'notizen', 'bemerkung', 'tags'], used)
  const brand = findColumn(headers, ['brand', 'manufacturer', 'make', 'hersteller', 'marke'], used)
  const specification = findColumn(headers, ['specification', 'spec', 'grade', 'viscosity', 'spezifikation'], used)
  const oemPartNumber = findColumn(headers, ['oempartnumber', 'oempart', 'oem', 'teilenummer'], used)
  const aftermarketPartNumber = findColumn(
    headers,
    ['aftermarketpartnumber', 'aftermarketpart', 'partnumber', 'partno', 'sku'],
    used,
  )

  // Fuel columns only for fuel files, so a service CSV's quantity column stays unmapped.
  const fuel = isFuelCSV(headers)
  const volume = fuel
    ? findColumn(headers, ['fuelconsumed', 'fuelquantity', 'gallons', 'liters', 'litres', 'volume', 'quantity', 'menge'], used)
    : null
  const fullTank = fuel ? findColumn(headers, ['isfilltofull', 'istankfull', 'fulltank', 'volltank'], used) : null
  const partialFill = fuel && fullTank === null ? findColumn(headers, ['partialfuelup', 'partialfillup'], used) : null
  const missedPrevious = fuel ? findColumn(headers, ['missedfuelup', 'hasmissedfillup', 'missedfillup'], used) : null

  return {
    date,
    odometer,
    description,
    category,
    cost,
    notes,
    recordType,
    brand,
    specification,
    oemPartNumber,
    aftermarketPartNumber,
    volume,
    fullTank,
    partialFill,
    missedPrevious,
  }
}

function readCell(row: string[], index: number | null): string {
  if (index === null || index < 0 || index >= row.length) return ''
  return (row[index] ?? '').trim()
}

function detectKindFromLabel(raw: string): 'service' | 'repair' | 'accessory' | null {
  const s = raw.trim().toLowerCase()
  if (s === '') return null
  if (/\b(?:repair|repairs|reparatur|reparaturen|fix|breakdown|unscheduled)\b/i.test(s)) {
    return 'repair'
  }
  if (/\b(?:upgrade|upgrades|accessory|accessories|modification|mod|zubehör|umbau)\b/i.test(s)) {
    return 'accessory'
  }
  if (/\b(?:service|services|maintenance|routine|wartung|scheduled)\b/i.test(s)) {
    return 'service'
  }
  return null
}

function resolveCategoryId(
  rawCategory: string,
  rawDescription: string,
  categories: ServiceCategory[],
  fallbackId: number,
): number {
  if (rawCategory !== '') {
    const fromCategory = matchCategory(rawCategory, categories, -1)
    if (fromCategory !== -1) return fromCategory
  }
  if (rawDescription !== '') {
    const fromDesc = matchCategory(rawDescription, categories, -1)
    if (fromDesc !== -1) return fromDesc
  }
  return fallbackId
}

/**
 * Normalizes CSV rows using the chosen column mapping, date format, distance unit,
 * and fuel/compliance skip rules.
 */
export function buildRowsFromCSV(headers: string[], rows: string[][], opts: BuildRowsOptions): BuildRowsResult {
  const fuelCsv = isFuelCSV(headers)
  const resultRows: ParsedImportRow[] = []
  let skippedFuel = 0
  let skippedCompliance = 0

  if (fuelCsv) {
    const tagsIdx = headers.findIndex((h, i) => normalizeHeader(h) === 'tags' && i !== opts.mapping.notes)
    for (let i = 0; i < rows.length; i++) {
      resultRows.push(fillUpRowFromCSV(rows[i] ?? [], i + 1, tagsIdx === -1 ? null : tagsIdx, opts))
    }
    return { rows: resultRows, skippedFuel, skippedCompliance }
  }

  for (let i = 0; i < rows.length; i++) {
    const row = rows[i] ?? []
    const rawDate = readCell(row, opts.mapping.date)
    const rawOdo = readCell(row, opts.mapping.odometer)
    const rawDesc = readCell(row, opts.mapping.description)
    const rawCat = readCell(row, opts.mapping.category)
    const rawCost = readCell(row, opts.mapping.cost)
    const rawNotes = readCell(row, opts.mapping.notes)
    const rawType = readCell(row, opts.mapping.recordType)
    const brand = readCell(row, opts.mapping.brand)
    const specification = readCell(row, opts.mapping.specification)
    const oemPartNumber = readCell(row, opts.mapping.oemPartNumber)
    const aftermarketPartNumber = readCell(row, opts.mapping.aftermarketPartNumber)

    const parsedDate = parseDate(rawDate, opts.dateFormat)
    const parsedOdo = parseOdometerKm(rawOdo, opts.distanceUnit)
    const parsedCost = parseCostCents(rawCost)

    const odometerKm = parsedOdo !== null && Number.isNaN(parsedOdo) ? null : parsedOdo
    const costCents = parsedCost !== null && Number.isNaN(parsedCost) ? null : parsedCost

    const skipReason = classifySkipReason([rawType, rawCat, rawDesc].filter(Boolean).join(' '))

    if (skipReason !== null) {
      if (skipReason === 'fuel') skippedFuel++
      else skippedCompliance++

      resultRows.push({
        rowIndex: i + 1,
        kind: 'skip',
        skipReason,
        date: parsedDate ?? rawDate,
        odometerKm,
        description: rawDesc || rawCat || rawType,
        categoryId: opts.defaultCategoryId,
        costCents,
        notes: rawNotes,
        brand,
        specification,
        oemPartNumber,
        aftermarketPartNumber,
        ...NO_FILL_UP,
      })
      continue
    }

    let kind: 'service' | 'repair' | 'accessory' = detectKindFromLabel(rawType) ?? opts.defaultKind
    if (
      rawType === '' &&
      (opts.source === 'hammond_csv' || opts.source === 'generic_csv')
    ) {
      kind = detectKindFromLabel(rawCat) ?? opts.defaultKind
    }

    let parseError: string | undefined
    if (parsedDate === null) {
      parseError = rawDate === '' ? 'validation.required' : 'validation.date'
    } else if (parsedOdo !== null && Number.isNaN(parsedOdo)) {
      parseError = 'validation.non_negative'
    } else if (parsedCost !== null && Number.isNaN(parsedCost)) {
      parseError = 'validation.non_negative'
    } else if ((kind === 'repair' || kind === 'accessory') && rawDesc === '' && rawNotes === '') {
      parseError = 'validation.required'
    }

    const categoryId = resolveCategoryId(rawCat, rawDesc, opts.categories, opts.defaultCategoryId)

    const parsedRow: ParsedImportRow = {
      rowIndex: i + 1,
      kind,
      date: parsedDate ?? '',
      odometerKm,
      description: rawDesc,
      categoryId,
      costCents,
      notes: rawNotes,
      brand,
      specification,
      oemPartNumber,
      aftermarketPartNumber,
      ...NO_FILL_UP,
    }
    if (parseError !== undefined) {
      parsedRow.parseError = parseError
    }
    resultRows.push(parsedRow)
  }

  return { rows: resultRows, skippedFuel, skippedCompliance }
}

function joinTags(raw: string): string {
  return raw.split(/[\s,;]+/).filter(Boolean).join(', ')
}

/** Notes of a fill-up with the source's tags appended. */
function fillUpNotes(notes: string, tags: string): string {
  const joined = joinTags(tags)
  if (joined === '') return notes
  const line = `Tags: ${joined}`
  return notes === '' ? line : `${notes}\n${line}`
}

/** The first problem of a fill-up row, as an error code for the row. */
function fillUpError(
  rawDate: string,
  parsedDate: string | null,
  volumeMl: number | null,
  odometerKm: number | null,
  costCents: number | null,
): string | undefined {
  if (parsedDate === null) return rawDate === '' ? 'validation.required' : 'validation.date'
  if (volumeMl === null || Number.isNaN(volumeMl)) return 'validation.positive'
  if (odometerKm !== null && Number.isNaN(odometerKm)) return 'validation.non_negative'
  if (costCents !== null && Number.isNaN(costCents)) return 'validation.non_negative'
  return undefined
}

function fillUpRow(
  rowIndex: number,
  rawDate: string,
  parsedDate: string | null,
  odometer: number | null,
  volume: number | null,
  cost: number | null,
  fullTank: boolean,
  missedPrevious: boolean,
  notes: string,
  defaultCategoryId: number,
): ParsedImportRow {
  const row: ParsedImportRow = {
    rowIndex,
    kind: 'fill_up',
    date: parsedDate ?? '',
    odometerKm: odometer !== null && Number.isNaN(odometer) ? null : odometer,
    description: '',
    categoryId: defaultCategoryId,
    costCents: cost !== null && Number.isNaN(cost) ? null : cost,
    notes,
    brand: '',
    specification: '',
    oemPartNumber: '',
    aftermarketPartNumber: '',
    volumeMl: volume !== null && Number.isNaN(volume) ? null : volume,
    fullTank,
    missedPrevious,
  }
  const parseError = fillUpError(rawDate, parsedDate, volume, odometer, cost)
  if (parseError !== undefined) row.parseError = parseError
  return row
}

function fillUpRowFromCSV(row: string[], rowIndex: number, tagsIdx: number | null, opts: BuildRowsOptions): ParsedImportRow {
  const m = opts.mapping
  const rawDate = readCell(row, m.date)
  let fullTank = true
  if (m.fullTank !== null) fullTank = parseBool(readCell(row, m.fullTank), true)
  else if (m.partialFill !== null) fullTank = !parseBool(readCell(row, m.partialFill), false)
  return fillUpRow(
    rowIndex,
    rawDate,
    parseDate(rawDate, opts.dateFormat),
    parseOdometerKm(readCell(row, m.odometer), opts.distanceUnit),
    parseVolumeMl(readCell(row, m.volume), opts.volumeUnit ?? 'l'),
    parseCostCents(readCell(row, m.cost)),
    fullTank,
    parseBool(readCell(row, m.missedPrevious), false),
    fillUpNotes(readCell(row, m.notes), readCell(row, tagsIdx)),
    opts.defaultCategoryId,
  )
}

export interface HammondVehicle {
  id: string
  name: string
}

export interface HammondExtractOptions {
  distanceUnit: 'km' | 'mi'
  defaultCategoryId: number
  categories: ServiceCategory[]
  /** The unit fill-up amounts are in; litres when omitted. */
  volumeUnit?: ImportVolumeUnit
}

export interface HammondParsedFile {
  vehicles: HammondVehicle[]
  extract: (vehicleId: string | null, opts: HammondExtractOptions) => BuildRowsResult
}

interface HammondRawItem {
  vehicleId: string | null
  bucket: 'service' | 'repair' | 'accessory' | 'fuel'
  record: Record<string, unknown>
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value)
}

function asString(value: unknown): string {
  if (typeof value === 'string') return value.trim()
  if (typeof value === 'number' && Number.isFinite(value)) return String(value)
  return ''
}

function asArray(value: unknown): unknown[] {
  return Array.isArray(value) ? value : []
}

function firstValue(obj: Record<string, unknown>, keys: readonly string[]): unknown {
  for (const key of keys) {
    if (key in obj && obj[key] !== undefined && obj[key] !== null) {
      return obj[key]
    }
  }
  return undefined
}

function firstString(obj: Record<string, unknown>, keys: readonly string[]): string {
  for (const key of keys) {
    const s = asString(obj[key])
    if (s !== '') return s
  }
  return ''
}

function extractHammondOdometer(raw: unknown, unit: 'km' | 'mi'): number | null {
  if (raw === undefined || raw === null) return null
  if (typeof raw === 'number') {
    if (!Number.isFinite(raw) || raw < 0) return Number.NaN
    return toMetric(raw, DISTANCE[unit], true)
  }
  if (typeof raw === 'string') {
    return parseOdometerKm(raw, unit)
  }
  return Number.NaN
}

const HAMMOND_COST_KEYS = ['cost', 'amount', 'price', 'total', 'total_cost'] as const
// A fill-up's price is per unit, never its total.
const HAMMOND_FUEL_COST_KEYS = ['totalAmount', 'total_amount', 'total_cost', 'cost', 'amount', 'total'] as const

function extractHammondCostCents(obj: Record<string, unknown>, keys: readonly string[] = HAMMOND_COST_KEYS): number | null {
  const centsVal = obj.cost_cents
  if (typeof centsVal === 'number') {
    if (!Number.isFinite(centsVal) || centsVal < 0) return Number.NaN
    return Math.round(centsVal)
  }
  const raw = firstValue(obj, keys)
  if (raw === undefined || raw === null) return null
  if (typeof raw === 'number') {
    if (!Number.isFinite(raw) || raw < 0) return Number.NaN
    return Math.round(raw * 100)
  }
  if (typeof raw === 'string') {
    return parseCostCents(raw)
  }
  return Number.NaN
}

function extractHammondVolumeMl(raw: unknown, unit: ImportVolumeUnit): number | null {
  if (raw === undefined || raw === null) return null
  if (typeof raw === 'number') return volumeToMl(raw, unit)
  if (typeof raw === 'string') return parseVolumeMl(raw, unit)
  return Number.NaN
}

const HAMMOND_ODOMETER_KEYS = ['odometer', 'odometer_km', 'mileage', 'distance', 'reading', 'odoReading', 'odo_reading'] as const

function fillUpRowFromHammond(rec: Record<string, unknown>, rowIndex: number, opts: HammondExtractOptions): ParsedImportRow {
  const rawDate = firstString(rec, ['date', 'fill_date', 'created_at', 'timestamp'])
  return fillUpRow(
    rowIndex,
    rawDate,
    parseDate(rawDate, 'auto'),
    extractHammondOdometer(firstValue(rec, HAMMOND_ODOMETER_KEYS), opts.distanceUnit),
    extractHammondVolumeMl(
      firstValue(rec, ['fuelQuantity', 'fuel_quantity', 'quantity', 'volume', 'liters', 'litres', 'gallons']),
      opts.volumeUnit ?? 'l',
    ),
    extractHammondCostCents(rec, HAMMOND_FUEL_COST_KEYS),
    parseBool(firstValue(rec, ['isTankFull', 'is_tank_full', 'full_tank']), true),
    parseBool(firstValue(rec, ['hasMissedFillup', 'has_missed_fillup', 'missed']), false),
    firstString(rec, ['comments', 'comment', 'notes', 'note', 'memo']),
    opts.defaultCategoryId,
  )
}

function collectNestedItems(
  container: Record<string, unknown>,
  fallbackVehicleId: string | null,
  out: HammondRawItem[],
): void {
  const buckets: ReadonlyArray<readonly [string[], HammondRawItem['bucket']]> = [
    [['fuel_logs', 'fuelLogs', 'refuels', 'fuels', 'fillups', 'fillUps', 'fill_ups'], 'fuel'],
    [['repairs'], 'repair'],
    [['upgrades', 'accessories'], 'accessory'],
    [['expenses', 'maintenance', 'services', 'service_logs', 'serviceLogs', 'logs'], 'service'],
  ]

  for (const [keys, bucket] of buckets) {
    for (const key of keys) {
      const items = asArray(container[key])
      for (const entry of items) {
        if (!isRecord(entry)) continue
        const entryVehId = firstString(entry, ['vehicle_id', 'vehicleId', 'vehicle'])
        out.push({
          vehicleId: entryVehId || fallbackVehicleId,
          bucket,
          record: entry,
        })
      }
    }
  }
}

function buildVehicleName(v: Record<string, unknown>, id: string): string {
  const name = firstString(v, ['name', 'title', 'nickname'])
  const year = firstString(v, ['year', 'model_year'])
  const make = firstString(v, ['make', 'brand'])
  const model = firstString(v, ['model'])
  const combined = [year, make, model].filter(Boolean).join(' ')
  if (combined !== '' && name !== '' && !combined.toLowerCase().includes(name.toLowerCase())) {
    return `${name} (${combined})`
  }
  return combined || name || `Vehicle ${id}`
}

/**
 * Parses a Hammond / `hammond-modern` JSON export and returns discovered vehicles
 * along with an `extract` helper for converting one or all vehicles' records.
 */
export function parseHammondJSON(text: string): HammondParsedFile {
  const parsed: unknown = JSON.parse(text)
  if (!isRecord(parsed)) {
    throw new Error('Invalid Hammond JSON structure')
  }

  const vehicles: HammondVehicle[] = []
  const seenVehicleIds = new Set<string>()
  const rawItems: HammondRawItem[] = []

  const addVehicle = (v: Record<string, unknown>, fallbackId: string): string => {
    const id = firstString(v, ['id', '_id', 'vehicle_id', 'vehicleId']) || fallbackId
    if (!seenVehicleIds.has(id)) {
      seenVehicleIds.add(id)
      vehicles.push({ id, name: buildVehicleName(v, id) })
    }
    return id
  }

  const vehiclesArr = asArray(parsed.vehicles)
  for (let i = 0; i < vehiclesArr.length; i++) {
    const entry = vehiclesArr[i]
    if (!isRecord(entry)) continue
    const id = addVehicle(entry, String(i + 1))
    collectNestedItems(entry, id, rawItems)
  }

  if (isRecord(parsed.vehicle)) {
    const id = addVehicle(parsed.vehicle, '1')
    collectNestedItems(parsed.vehicle, id, rawItems)
  }

  const topLevelFallbackId = vehicles.length === 1 ? (vehicles[0]?.id ?? null) : null
  collectNestedItems(parsed, topLevelFallbackId, rawItems)

  if (vehicles.length === 0 && (firstString(parsed, ['make', 'model', 'name']) !== '')) {
    addVehicle(parsed, '1')
  }

  // Discover any vehicle IDs referenced solely on records.
  for (const item of rawItems) {
    if (item.vehicleId && !seenVehicleIds.has(item.vehicleId)) {
      seenVehicleIds.add(item.vehicleId)
      vehicles.push({ id: item.vehicleId, name: `Vehicle ${item.vehicleId}` })
    }
  }

  return {
    vehicles,
    extract(vehicleId: string | null, opts: HammondExtractOptions): BuildRowsResult {
      const rows: ParsedImportRow[] = []
      let skippedFuel = 0
      let skippedCompliance = 0
      let rowIndex = 0

      for (const item of rawItems) {
        if (vehicleId !== null && item.vehicleId !== null && item.vehicleId !== vehicleId) {
          continue
        }
        if (vehicleId !== null && item.vehicleId === null && vehicles.length > 1) {
          continue
        }

        rowIndex++
        const rec = item.record
        if (item.bucket === 'fuel') {
          rows.push(fillUpRowFromHammond(rec, rowIndex, opts))
          continue
        }
        const rawDate = firstString(rec, ['date', 'performed_on', 'service_date', 'completed_on', 'installed_on', 'created_at', 'timestamp'])
        const rawOdo = firstValue(rec, HAMMOND_ODOMETER_KEYS)
        const rawType = firstString(rec, ['type', 'expense_type', 'record_type', 'kind'])
        const rawCat = firstString(rec, ['category', 'category_name', 'service_type'])
        const rawDesc = firstString(rec, ['description', 'title', 'name', 'summary', 'work'])
        const rawNotes = firstString(rec, ['notes', 'note', 'comments', 'comment', 'memo'])
        const brand = firstString(rec, ['brand', 'manufacturer'])
        const specification = firstString(rec, ['specification', 'spec'])
        const oemPartNumber = firstString(rec, ['oem_part_number', 'oemPartNumber'])
        const aftermarketPartNumber = firstString(rec, ['aftermarket_part_number', 'aftermarketPartNumber', 'part_number'])

        const parsedDate = parseDate(rawDate, 'auto')
        const parsedOdo = extractHammondOdometer(rawOdo, opts.distanceUnit)
        const parsedCost = extractHammondCostCents(rec)

        const odometerKm = parsedOdo !== null && Number.isNaN(parsedOdo) ? null : parsedOdo
        const costCents = parsedCost !== null && Number.isNaN(parsedCost) ? null : parsedCost

        const skipReason = classifySkipReason([rawType, rawCat, rawDesc].filter(Boolean).join(' '))

        if (skipReason !== null) {
          if (skipReason === 'fuel') skippedFuel++
          else skippedCompliance++

          rows.push({
            rowIndex,
            kind: 'skip',
            skipReason,
            date: parsedDate ?? rawDate,
            odometerKm,
            description: rawDesc || rawCat || rawType,
            categoryId: opts.defaultCategoryId,
            costCents,
            notes: rawNotes,
            brand,
            specification,
            oemPartNumber,
            aftermarketPartNumber,
            ...NO_FILL_UP,
          })
          continue
        }

        let kind: 'service' | 'repair' | 'accessory' = item.bucket
        if (item.bucket === 'service') {
          kind =
            detectKindFromLabel(rawType) ??
            detectKindFromLabel(rawCat) ??
            detectKindFromLabel(rawDesc) ??
            'service'
        }

        let parseError: string | undefined
        if (parsedDate === null) {
          parseError = rawDate === '' ? 'validation.required' : 'validation.date'
        } else if (parsedOdo !== null && Number.isNaN(parsedOdo)) {
          parseError = 'validation.non_negative'
        } else if (parsedCost !== null && Number.isNaN(parsedCost)) {
          parseError = 'validation.non_negative'
        } else if ((kind === 'repair' || kind === 'accessory') && rawDesc === '' && rawNotes === '') {
          parseError = 'validation.required'
        }

        const categoryId = resolveCategoryId(rawCat, rawDesc, opts.categories, opts.defaultCategoryId)

        const parsedRow: ParsedImportRow = {
          rowIndex,
          kind,
          date: parsedDate ?? '',
          odometerKm,
          description: rawDesc || rawCat,
          categoryId,
          costCents,
          notes: rawNotes,
          brand,
          specification,
          oemPartNumber,
          aftermarketPartNumber,
          ...NO_FILL_UP,
        }
        if (parseError !== undefined) {
          parsedRow.parseError = parseError
        }
        rows.push(parsedRow)
      }

      return { rows, skippedFuel, skippedCompliance }
    },
  }
}

/**
 * Converts non-skipped, valid parsed rows into a strictly-metric `BatchImportRequest`;
 * `fill_ups` is set only when there are fill-ups.
 */
export function toBatchImportRequest(rows: ParsedImportRow[]): BatchImportRequest {
  const services: BatchServiceInput[] = []
  const repairs: BatchRepairInput[] = []
  const accessories: BatchAccessoryInput[] = []
  const fillUps: BatchFillUpInput[] = []

  for (const row of rows) {
    if (row.kind === 'skip' || row.parseError || row.date === '') {
      continue
    }

    if (row.kind === 'fill_up') {
      if (row.volumeMl === null) continue
      fillUps.push({
        row_index: row.rowIndex,
        fill_date: row.date,
        odometer_km: row.odometerKm,
        volume_ml: row.volumeMl,
        total_cost_cents: row.costCents,
        full_tank: row.fullTank,
        missed_previous: row.missedPrevious,
        notes: row.notes,
      })
    } else if (row.kind === 'service') {
      const spec = row.specification || (row.description.length <= 120 ? row.description : '')
      let notes = row.notes
      if (row.description && row.description !== spec && !notes.includes(row.description)) {
        notes = notes ? `${row.description}\n${notes}` : row.description
      }
      services.push({
        row_index: row.rowIndex,
        service_date: row.date,
        odometer_km: row.odometerKm,
        category_id: row.categoryId > 0 ? row.categoryId : null,
        category_key: null,
        category_name: null,
        brand: row.brand,
        specification: spec,
        quantity_ml: null,
        oem_part_number: row.oemPartNumber,
        aftermarket_part_number: row.aftermarketPartNumber,
        cost_cents: row.costCents,
        cost_type: '',
        notes,
      })
    } else if (row.kind === 'repair') {
      repairs.push({
        row_index: row.rowIndex,
        title: row.description || row.notes.slice(0, 120),
        completed_on: row.date,
        odometer_km: row.odometerKm,
        symptom: '',
        root_cause: '',
        procedure_notes: row.notes,
        cost_cents: row.costCents,
        cost_type: '',
      })
    } else {
      accessories.push({
        row_index: row.rowIndex,
        name: row.description || row.notes.slice(0, 120),
        manufacturer: row.brand,
        model: row.specification,
        part_number: row.aftermarketPartNumber || row.oemPartNumber,
        installed_on: row.date,
        installed_odometer_km: row.odometerKm,
        part_cost_cents: row.costCents,
        notes: row.notes,
      })
    }
  }

  // Only when there are any: older servers reject unknown fields.
  return fillUps.length > 0 ? { services, repairs, accessories, fill_ups: fillUps } : { services, repairs, accessories }
}
