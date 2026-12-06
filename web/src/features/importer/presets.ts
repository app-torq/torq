import type {
  BatchAccessoryInput,
  BatchImportRequest,
  BatchRepairInput,
  BatchServiceInput,
  ServiceCategory,
} from '../../lib/types'
import { DISTANCE, toMetric } from '../../lib/units'
import {
  classifySkipReason,
  matchCategory,
  parseCostCents,
  parseDate,
  parseOdometerKm,
  type DateFormat,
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
}

export type ImportRecordKind = 'service' | 'repair' | 'accessory' | 'skip'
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
  parseError?: string
}

export interface BuildRowsOptions {
  source: ImportSource
  mapping: ColumnMapping
  distanceUnit: 'km' | 'mi'
  dateFormat: DateFormat
  defaultKind: 'service' | 'repair' | 'accessory'
  defaultCategoryId: number
  categories: ServiceCategory[]
}

export interface BuildRowsResult {
  rows: ParsedImportRow[]
  skippedFuel: number
  skippedCompliance: number
}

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
])

/**
 * Returns true if the CSV headers look like a LubeLogger Fuel / Gas CSV export.
 */
export function isLubeLoggerFuelCSV(headers: string[]): boolean {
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
    ['odometer', 'odometerkm', 'odometermi', 'mileage', 'km', 'miles', 'distance', 'kilometerstand', 'tachostand'],
    used,
  )
  const description = findColumn(
    headers,
    ['description', 'title', 'name', 'summary', 'work', 'workdone', 'service', 'item', 'beschreibung', 'titel'],
    used,
  )
  const recordType = findColumn(headers, ['recordtype', 'type', 'kind', 'entrytype', 'typ', 'art'], used)
  const category = findColumn(headers, ['category', 'categories', 'servicecategory', 'kategorie'], used)
  const cost = findColumn(headers, ['cost', 'amount', 'price', 'total', 'totalcost', 'expense', 'kosten', 'betrag', 'preis'], used)
  const notes = findColumn(headers, ['notes', 'note', 'comments', 'comment', 'details', 'memo', 'notizen', 'bemerkung', 'tags'], used)
  const brand = findColumn(headers, ['brand', 'manufacturer', 'make', 'hersteller', 'marke'], used)
  const specification = findColumn(headers, ['specification', 'spec', 'grade', 'viscosity', 'spezifikation'], used)
  const oemPartNumber = findColumn(headers, ['oempartnumber', 'oempart', 'oem', 'teilenummer'], used)
  const aftermarketPartNumber = findColumn(
    headers,
    ['aftermarketpartnumber', 'aftermarketpart', 'partnumber', 'partno', 'sku'],
    used,
  )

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
  const fuelCsv = isLubeLoggerFuelCSV(headers)
  const resultRows: ParsedImportRow[] = []
  let skippedFuel = 0
  let skippedCompliance = 0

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

    const skipReason = fuelCsv
      ? 'fuel'
      : classifySkipReason([rawType, rawCat, rawDesc].filter(Boolean).join(' '))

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
    }
    if (parseError !== undefined) {
      parsedRow.parseError = parseError
    }
    resultRows.push(parsedRow)
  }

  return { rows: resultRows, skippedFuel, skippedCompliance }
}

export interface HammondVehicle {
  id: string
  name: string
}

export interface HammondExtractOptions {
  distanceUnit: 'km' | 'mi'
  defaultCategoryId: number
  categories: ServiceCategory[]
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

function extractHammondCostCents(obj: Record<string, unknown>): number | null {
  const centsVal = obj.cost_cents
  if (typeof centsVal === 'number') {
    if (!Number.isFinite(centsVal) || centsVal < 0) return Number.NaN
    return Math.round(centsVal)
  }
  const raw = firstValue(obj, ['cost', 'amount', 'price', 'total', 'total_cost'])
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

function collectNestedItems(
  container: Record<string, unknown>,
  fallbackVehicleId: string | null,
  out: HammondRawItem[],
): void {
  const buckets: ReadonlyArray<readonly [string[], HammondRawItem['bucket']]> = [
    [['fuel_logs', 'fuelLogs', 'refuels', 'fuels', 'fillups'], 'fuel'],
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
        const rawDate = firstString(rec, ['date', 'performed_on', 'service_date', 'completed_on', 'installed_on', 'created_at', 'timestamp'])
        const rawOdo = firstValue(rec, ['odometer', 'odometer_km', 'mileage', 'distance', 'reading'])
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

        const skipReason =
          item.bucket === 'fuel'
            ? 'fuel'
            : classifySkipReason([rawType, rawCat, rawDesc].filter(Boolean).join(' '))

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
          })
          continue
        }

        let kind: 'service' | 'repair' | 'accessory' = item.bucket === 'fuel' ? 'service' : item.bucket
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
 * Converts non-skipped, valid parsed rows into a strictly-metric `BatchImportRequest`.
 */
export function toBatchImportRequest(rows: ParsedImportRow[]): BatchImportRequest {
  const services: BatchServiceInput[] = []
  const repairs: BatchRepairInput[] = []
  const accessories: BatchAccessoryInput[] = []

  for (const row of rows) {
    if (row.kind === 'skip' || row.parseError || row.date === '') {
      continue
    }

    if (row.kind === 'service') {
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

  return { services, repairs, accessories }
}
