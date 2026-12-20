import { useMemo, useState } from 'react'
import { Link } from 'react-router'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { CheckCircle2, ChevronDown, ChevronRight, RotateCcw, SkipForward } from 'lucide-react'
import { commitVehicleImport, previewVehicleImport } from '../../lib/api'
import { useErrorText } from '../../lib/errors'
import { canOn, userCan } from '../../lib/permissions'
import { queryKeys } from '../../lib/queryKeys'
import {
  vehicleName,
  type BatchRecordKind,
  type ImportResult,
  type Vehicle,
} from '../../lib/types'
import { useFormat } from '../../lib/useFormat'
import { useSession } from '../../app/session'
import { Button } from '../../components/Button'
import { SelectField, inputClass } from '../../components/Field'
import { Badge, Card, DefinitionList, ErrorBanner, Loading, Notice, Table } from '../../components/ui'
import { appliesTo, categoryLabel, useCategories } from '../service-log/hooks'
import { useVehicles } from '../vehicles/hooks'
import { parseCSV, type CsvDelimiter, type ParsedCsv } from './csv'
import { ImportFilePicker, MAX_IMPORT_BYTES, readFileText } from './ImportFilePicker'
import { defaultImportVolumeUnit, type DateFormat, type ImportVolumeUnit } from './parse'
import {
  buildRowsFromCSV,
  guessColumnMapping,
  isFuelCSV,
  parseHammondJSON,
  toBatchImportRequest,
  type BuildRowsResult,
  type ColumnMapping,
  type HammondParsedFile,
  type ImportRecordKind,
  type ImportSource,
  type ParsedImportRow,
  type SkipReason,
} from './presets'

export type ExternalMode = 'lubelogger' | 'hammond' | 'generic'

interface ExternalFlowProps {
  initialVehicleId?: number | undefined
  mode: ExternalMode
}

const PRESETS_BY_MODE: Record<ExternalMode, readonly ImportSource[]> = {
  lubelogger: ['lubelogger_service', 'lubelogger_repair', 'lubelogger_upgrade'],
  hammond: ['hammond_json', 'hammond_csv'],
  generic: ['generic_csv'],
}

const DEFAULT_KIND_BY_PRESET: Record<ImportSource, 'service' | 'repair' | 'accessory'> = {
  lubelogger_service: 'service',
  lubelogger_repair: 'repair',
  lubelogger_upgrade: 'accessory',
  hammond_json: 'service',
  hammond_csv: 'service',
  generic_csv: 'service',
}

const MAPPING_FIELDS: readonly { key: keyof ColumnMapping; labelKey: string }[] = [
  { key: 'date', labelKey: 'mapping.date' },
  { key: 'odometer', labelKey: 'mapping.odometer' },
  { key: 'description', labelKey: 'mapping.description' },
  { key: 'category', labelKey: 'mapping.category' },
  { key: 'cost', labelKey: 'mapping.cost' },
  { key: 'notes', labelKey: 'mapping.notes' },
  { key: 'recordType', labelKey: 'mapping.recordType' },
  { key: 'brand', labelKey: 'mapping.brand' },
  { key: 'specification', labelKey: 'mapping.specification' },
  { key: 'oemPartNumber', labelKey: 'mapping.oemPartNumber' },
  { key: 'aftermarketPartNumber', labelKey: 'mapping.aftermarketPartNumber' },
]

/** Mapped only for fuel CSVs. */
const FUEL_MAPPING_FIELDS: readonly { key: keyof ColumnMapping; labelKey: string }[] = [
  { key: 'volume', labelKey: 'mapping.volume' },
  { key: 'fullTank', labelKey: 'mapping.fullTank' },
  { key: 'partialFill', labelKey: 'mapping.partialFill' },
  { key: 'missedPrevious', labelKey: 'mapping.missedPrevious' },
]

const VOLUME_UNITS: readonly ImportVolumeUnit[] = ['l', 'gal_us', 'gal_uk']

const EMPTY_MAPPING: ColumnMapping = {
  date: null,
  odometer: null,
  description: null,
  category: null,
  cost: null,
  notes: null,
  recordType: null,
  brand: null,
  specification: null,
  oemPartNumber: null,
  aftermarketPartNumber: null,
  volume: null,
  fullTank: null,
  partialFill: null,
  missedPrevious: null,
}

const ROW_RENDER_LIMIT = 200

interface RowOverride {
  kind?: ImportRecordKind
  categoryId?: number
}

function canWriteVehicle(v: Vehicle): boolean {
  return (
    canOn(v, 'service_logs.write') || canOn(v, 'repairs.write') || canOn(v, 'accessories.write') || canOn(v, 'fuel.write')
  )
}

/** Why fill-ups can't go to the target vehicle, if they can't. */
type FillUpBlock = 'no_write' | 'logging_off'

function rowKey(kind: BatchRecordKind, rowIndex: number): string {
  return `${kind}:${rowIndex}`
}

export function ExternalFlow({ initialVehicleId, mode }: ExternalFlowProps) {
  const { t } = useTranslation(['importer', 'errors', 'vehicles', 'service', 'common'])
  const { user, instance } = useSession()
  const fmt = useFormat()
  const qc = useQueryClient()
  const errorText = useErrorText()

  const vehiclesQuery = useVehicles('false')
  const categoriesQuery = useCategories(false)

  const writableVehicles = useMemo(
    () => (vehiclesQuery.data?.items ?? []).filter(canWriteVehicle),
    [vehiclesQuery.data],
  )

  const [vehicleIdOverride, setVehicleIdOverride] = useState<string | null>(
    initialVehicleId !== undefined ? String(initialVehicleId) : null,
  )
  const selectedVehicleIdStr = useMemo(() => {
    if (vehicleIdOverride !== null) return vehicleIdOverride
    if (writableVehicles.length === 1 && writableVehicles[0]) {
      return String(writableVehicles[0].id)
    }
    return ''
  }, [vehicleIdOverride, writableVehicles])

  const selectedVehicleId = Number(selectedVehicleIdStr) || 0
  const targetVehicle = useMemo(
    () => writableVehicles.find((v) => v.id === selectedVehicleId),
    [writableVehicles, selectedVehicleId],
  )

  const presets = PRESETS_BY_MODE[mode]
  const [source, setSource] = useState<ImportSource>(presets[0] ?? 'generic_csv')
  const [delimiterMode, setDelimiterMode] = useState<'auto' | CsvDelimiter>('auto')
  const [dateFormat, setDateFormat] = useState<DateFormat>('auto')
  const [distanceUnitOverride, setDistanceUnitOverride] = useState<'km' | 'mi' | null>(null)
  const [volumeUnitOverride, setVolumeUnitOverride] = useState<ImportVolumeUnit | null>(null)
  const [defaultKindOverride, setDefaultKindOverride] = useState<'service' | 'repair' | 'accessory' | null>(null)
  const [defaultCategoryOverride, setDefaultCategoryOverride] = useState<number | null>(null)

  const [fileName, setFileName] = useState<string | null>(null)
  const [rawText, setRawText] = useState<string | null>(null)
  const [fileError, setFileError] = useState<string | null>(null)
  const [csvParsed, setCsvParsed] = useState<ParsedCsv | null>(null)
  const [hammondParsed, setHammondParsed] = useState<HammondParsedFile | null>(null)
  const [hammondVehicleId, setHammondVehicleId] = useState<string>('')
  const [mapping, setMapping] = useState<ColumnMapping>(EMPTY_MAPPING)
  const [mappingOpen, setMappingOpen] = useState(false)
  const [rowOverrides, setRowOverrides] = useState<Record<number, RowOverride>>({})
  const [showAllRows, setShowAllRows] = useState(false)
  const [result, setResult] = useState<ImportResult | null>(null)

  const distanceUnit = distanceUnitOverride ?? targetVehicle?.odometer_unit ?? user.distance_unit
  const volumeUnit = volumeUnitOverride ?? defaultImportVolumeUnit(user.volume_unit)
  const defaultKind = defaultKindOverride ?? DEFAULT_KIND_BY_PRESET[source]

  const availableCategories = useMemo(
    () => (categoriesQuery.data?.items ?? []).filter((c) => appliesTo(c, targetVehicle?.vehicle_type)),
    [categoriesQuery.data, targetVehicle?.vehicle_type],
  )

  const otherCategoryId = useMemo(() => {
    const all = categoriesQuery.data?.items ?? []
    return all.find((c) => c.builtin_key === 'other')?.id ?? availableCategories[0]?.id ?? all[0]?.id ?? 0
  }, [categoriesQuery.data, availableCategories])

  const defaultCategoryId = defaultCategoryOverride ?? otherCategoryId

  const canService = targetVehicle ? canOn(targetVehicle, 'service_logs.write') && userCan(user, 'service_logs.view') : true
  const canRepair = targetVehicle ? canOn(targetVehicle, 'repairs.write') && userCan(user, 'repairs.view') : true
  const canAccessory = targetVehicle ? canOn(targetVehicle, 'accessories.write') && userCan(user, 'accessories.view') : true
  const canFuel = targetVehicle ? canOn(targetVehicle, 'fuel.write') && userCan(user, 'fuel.view') : true
  const fuelLoggingOff = targetVehicle !== undefined && targetVehicle.fuel_logging !== true
  const canManageFuelLogging = targetVehicle !== undefined && canOn(targetVehicle, 'fuel_logging.manage')
  let fillUpBlock: FillUpBlock | null = null
  if (!canFuel) fillUpBlock = 'no_write'
  else if (fuelLoggingOff && !canManageFuelLogging) fillUpBlock = 'logging_off'

  const isJsonPreset = source === 'hammond_json'
  const isFuelHeader = csvParsed !== null && isFuelCSV(csvParsed.headers)

  const baseBuilt = useMemo<BuildRowsResult | null>(() => {
    if (isJsonPreset) {
      if (!hammondParsed) return null
      if (hammondParsed.vehicles.length > 1 && hammondVehicleId === '') {
        return null
      }
      return hammondParsed.extract(hammondVehicleId || null, {
        distanceUnit,
        defaultCategoryId,
        categories: availableCategories,
        volumeUnit,
      })
    }
    if (!csvParsed) return null
    return buildRowsFromCSV(csvParsed.headers, csvParsed.rows, {
      source,
      mapping,
      distanceUnit,
      dateFormat,
      defaultKind,
      defaultCategoryId,
      categories: availableCategories,
      volumeUnit,
    })
  }, [
    availableCategories,
    isJsonPreset,
    hammondParsed,
    hammondVehicleId,
    distanceUnit,
    volumeUnit,
    defaultCategoryId,
    csvParsed,
    source,
    mapping,
    dateFormat,
    defaultKind,
  ])

  const fillUpRowIndexes = useMemo(
    () => new Set((baseBuilt?.rows ?? []).filter((r) => r.kind === 'fill_up').map((r) => r.rowIndex)),
    [baseBuilt],
  )
  const hasFillUps = fillUpRowIndexes.size > 0

  const rows = useMemo<ParsedImportRow[]>(() => {
    if (!baseBuilt) return []
    return baseBuilt.rows.map((row) => {
      if (row.kind === 'fill_up' && fillUpBlock !== null) {
        const skipped: ParsedImportRow = { ...row, kind: 'skip', skipReason: 'fuel' }
        delete skipped.parseError
        return skipped
      }
      const ov = rowOverrides[row.rowIndex]
      if (!ov) return row
      const nextKind = ov.kind ?? row.kind
      const nextCat = ov.categoryId ?? row.categoryId
      let nextSkipReason: SkipReason | undefined
      let nextParseError = row.parseError
      if (nextKind === 'skip') {
        nextSkipReason = row.skipReason ?? 'user'
        nextParseError = undefined
      } else {
        nextSkipReason = undefined
        if (row.kind === 'skip') {
          if (row.date === '' || !/^\d{4}-\d{2}-\d{2}$/.test(row.date)) {
            nextParseError = row.date === '' ? 'validation.required' : 'validation.date'
          } else if ((nextKind === 'repair' || nextKind === 'accessory') && row.description === '' && row.notes === '') {
            nextParseError = 'validation.required'
          }
        } else if (nextKind === 'service' && nextParseError === 'validation.required' && row.date !== '') {
          nextParseError = undefined
        } else if ((nextKind === 'repair' || nextKind === 'accessory') && !nextParseError && row.description === '' && row.notes === '') {
          nextParseError = 'validation.required'
        }
      }
      const updated: ParsedImportRow = {
        ...row,
        kind: nextKind,
        categoryId: nextCat,
      }
      if (nextSkipReason !== undefined) {
        updated.skipReason = nextSkipReason
      } else {
        delete updated.skipReason
      }
      if (nextParseError !== undefined) {
        updated.parseError = nextParseError
      } else {
        delete updated.parseError
      }
      return updated
    })
  }, [baseBuilt, rowOverrides, fillUpBlock])

  const batch = useMemo(() => toBatchImportRequest(rows), [rows])
  const fillUpCount = batch.fill_ups?.length ?? 0
  const batchCount = batch.services.length + batch.repairs.length + batch.accessories.length + fillUpCount
  const localInvalidCount = useMemo(
    () => rows.filter((r) => r.kind !== 'skip' && r.parseError !== undefined).length,
    [rows],
  )

  const previewQuery = useQuery({
    queryKey: ['import-preview', selectedVehicleId, batch],
    queryFn: () => previewVehicleImport(selectedVehicleId, batch),
    enabled: selectedVehicleId > 0 && batchCount > 0 && batchCount <= 5000 && result === null,
    retry: false,
  })

  const duplicateMap = useMemo(() => {
    const map = new Map<string, string>()
    for (const d of previewQuery.data?.duplicates ?? []) {
      map.set(rowKey(d.kind, d.row_index), d.reason)
    }
    return map
  }, [previewQuery.data])

  const serverErrorMap = useMemo(() => {
    const map = new Map<string, string>()
    for (const err of previewQuery.data?.errors ?? []) {
      const k = rowKey(err.kind, err.row_index)
      if (!map.has(k)) map.set(k, err.code)
    }
    return map
  }, [previewQuery.data])

  const totalErrorCount = localInvalidCount + (previewQuery.data?.errors.length ?? 0)
  const duplicateCount = previewQuery.data?.duplicates.length ?? 0

  const commitMutation = useMutation({
    mutationFn: () => commitVehicleImport(selectedVehicleId, batch),
    onSuccess: async (data) => {
      setResult(data)
      await Promise.all([
        qc.invalidateQueries({ queryKey: queryKeys.vehicles }),
        qc.invalidateQueries({ queryKey: queryKeys.serviceLogs }),
        qc.invalidateQueries({ queryKey: queryKeys.repairs }),
        qc.invalidateQueries({ queryKey: ['accessories'] }),
        qc.invalidateQueries({ queryKey: ['timeline'] }),
        qc.invalidateQueries({ queryKey: queryKeys.reports }),
        qc.invalidateQueries({ queryKey: queryKeys.reminders }),
        qc.invalidateQueries({ queryKey: queryKeys.dashboard }),
      ])
    },
  })

  const parseLoadedText = (text: string, nextSource: ImportSource, delim: 'auto' | CsvDelimiter) => {
    setFileError(null)
    setRowOverrides({})
    setShowAllRows(false)

    if (nextSource === 'hammond_json') {
      setCsvParsed(null)
      try {
        const parsed = parseHammondJSON(text)
        const extracted = parsed.vehicles.length <= 1
          ? parsed.extract(parsed.vehicles[0]?.id ?? null, {
              distanceUnit,
              defaultCategoryId,
              categories: availableCategories,
              volumeUnit,
            })
          : null
        if (parsed.vehicles.length === 0 && (!extracted || extracted.rows.length === 0)) {
          setHammondParsed(null)
          setHammondVehicleId('')
          setFileError(t('importer:upload.noVehiclesInExport'))
          return
        }
        setHammondParsed(parsed)
        setHammondVehicleId(parsed.vehicles.length === 1 ? (parsed.vehicles[0]?.id ?? '') : '')
      } catch {
        setHammondParsed(null)
        setHammondVehicleId('')
        setFileError(t('importer:upload.invalidJson'))
      }
      return
    }

    setHammondParsed(null)
    setHammondVehicleId('')
    const parsedCsv = parseCSV(text, delim === 'auto' ? undefined : delim)
    setCsvParsed(parsedCsv)
    setMapping(guessColumnMapping(parsedCsv.headers, nextSource))
    if (parsedCsv.rows.length === 0) {
      setFileError(t('importer:upload.emptyCsv'))
    }
  }

  const handleFile = async (file: File) => {
    setFileName(file.name)
    setFileError(null)
    setResult(null)
    commitMutation.reset()

    if (file.size > MAX_IMPORT_BYTES) {
      setRawText(null)
      setCsvParsed(null)
      setHammondParsed(null)
      setFileError(t('importer:upload.tooLarge'))
      return
    }

    const text = await readFileText(file)
    setRawText(text)
    parseLoadedText(text, source, delimiterMode)
  }

  const handleSourceChange = (nextSource: ImportSource) => {
    const wasJson = source === 'hammond_json'
    const willBeJson = nextSource === 'hammond_json'
    setSource(nextSource)
    setDefaultKindOverride(null)
    setRowOverrides({})
    commitMutation.reset()
    if (wasJson !== willBeJson) {
      setFileName(null)
      setRawText(null)
      setCsvParsed(null)
      setHammondParsed(null)
      setHammondVehicleId('')
      setFileError(null)
      setMapping(EMPTY_MAPPING)
    } else if (rawText !== null) {
      parseLoadedText(rawText, nextSource, delimiterMode)
    }
  }

  const handleDelimiterChange = (nextDelim: 'auto' | CsvDelimiter) => {
    setDelimiterMode(nextDelim)
    setRowOverrides({})
    if (rawText !== null && !isJsonPreset) {
      parseLoadedText(rawText, source, nextDelim)
    }
  }

  const skipAllDuplicates = () => {
    if (!previewQuery.data?.duplicates.length) return
    const dupIndexes = new Set(previewQuery.data.duplicates.map((d) => d.row_index))
    setRowOverrides((prev) => {
      const next = { ...prev }
      for (const idx of dupIndexes) {
        next[idx] = { ...next[idx], kind: 'skip' }
      }
      return next
    })
  }

  const resetAll = () => {
    setFileName(null)
    setRawText(null)
    setFileError(null)
    setCsvParsed(null)
    setHammondParsed(null)
    setHammondVehicleId('')
    setMapping(EMPTY_MAPPING)
    setRowOverrides({})
    setShowAllRows(false)
    setResult(null)
    commitMutation.reset()
  }

  if (result) {
    return (
      <Card title={t('importer:result.title')}>
        <div className="space-y-4">
          <div className="flex items-center gap-2 text-emerald-300">
            <CheckCircle2 size={20} aria-hidden />
            <p className="text-sm font-medium">{t('importer:result.summary')}</p>
          </div>
          <DefinitionList
            items={[
              { label: t('importer:preview.counts.serviceLogs'), value: fmt.number(result.created.service_logs) },
              { label: t('importer:preview.counts.repairs'), value: fmt.number(result.created.repairs) },
              { label: t('importer:preview.counts.accessories'), value: fmt.number(result.created.accessories) },
              ...(result.created.fill_ups !== undefined && (result.created.fill_ups > 0 || hasFillUps)
                ? [{ label: t('importer:preview.counts.fillUps'), value: fmt.number(result.created.fill_ups) }]
                : []),
              ...(result.odometer_updated_to_km !== null
                ? [
                    {
                      label: t('vehicles:fields.odometer'),
                      value: fmt.distance(result.odometer_updated_to_km, targetVehicle?.odometer_unit ?? 'km'),
                    },
                  ]
                : []),
            ]}
          />
          {result.fuel_logging_enabled === true && (
            <Notice tone="sky">{t('importer:result.fuelLoggingEnabled')}</Notice>
          )}
          <div className="flex flex-wrap gap-2 pt-2">
            <Link
              to={`/vehicles/${result.vehicle_id}`}
              className="focus-ring inline-flex h-10 items-center rounded-md bg-sky-500 px-4 text-sm font-medium text-zinc-950 hover:bg-sky-400"
            >
              {t('importer:result.openVehicle')}
            </Link>
            <Button onClick={resetAll}>
              <RotateCcw size={15} aria-hidden />
              {t('importer:actions.startOver')}
            </Button>
          </div>
        </div>
      </Card>
    )
  }

  const none = t('common:state.none')
  const skippedFuel = baseBuilt?.skippedFuel ?? 0
  const skippedCompliance = baseBuilt?.skippedCompliance ?? 0
  const showSkippedBanner = skippedFuel > 0 || skippedCompliance > 0
  const fuelLoggingWillEnable = fillUpBlock === null && fuelLoggingOff && fillUpCount > 0
  const visibleRows = showAllRows ? rows : rows.slice(0, ROW_RENDER_LIMIT)

  const headerOptions = [
    { value: '', label: t('importer:mapping.notMapped') },
    ...(csvParsed?.headers ?? []).map((h, idx) => ({
      value: String(idx),
      label: h || String(idx + 1),
    })),
  ]

  const categorySelectOptions = availableCategories.map((c) => ({
    value: String(c.id),
    label: categoryLabel(c, t),
  }))

  const vehicleSelectOptions = [
    { value: '', label: t('importer:targetVehicle.placeholder') },
    ...writableVehicles.map((v) => ({ value: String(v.id), label: vehicleName(v) })),
  ]

  const canConfirm =
    !instance.demo_mode &&
    selectedVehicleId > 0 &&
    batchCount > 0 &&
    batchCount <= 5000 &&
    totalErrorCount === 0 &&
    !commitMutation.isPending

  return (
    <div className="space-y-4">
      <Card>
        <div className="grid grid-cols-1 gap-4 md:grid-cols-2">
          <SelectField
            label={t('importer:targetVehicle.label')}
            value={selectedVehicleIdStr}
            onChange={(val) => {
              setVehicleIdOverride(val)
              setDistanceUnitOverride(null)
              commitMutation.reset()
            }}
            options={vehicleSelectOptions}
          />
          {presets.length > 1 && (
            <SelectField
              label={t('importer:presets.label')}
              value={source}
              onChange={(val) => { handleSourceChange(val as ImportSource) }}
              options={presets.map((p) => ({ value: p, label: t(`importer:presets.${p}`) }))}
            />
          )}
        </div>

        <div className="mt-4">
          <ImportFilePicker
            accept={isJsonPreset ? '.json,application/json' : '.csv,text/csv'}
            fileName={fileName}
            disabled={commitMutation.isPending}
            onFile={(file) => { void handleFile(file) }}
          />
        </div>

        {isJsonPreset && hammondParsed && hammondParsed.vehicles.length > 1 && (
          <div className="mt-4">
            <SelectField
              label={t('importer:hammondVehicle.label')}
              value={hammondVehicleId}
              onChange={(val) => {
                setHammondVehicleId(val)
                setRowOverrides({})
              }}
              options={[
                { value: '', label: t('importer:hammondVehicle.placeholder') },
                ...hammondParsed.vehicles.map((v) => ({ value: v.id, label: v.name })),
              ]}
            />
          </div>
        )}

        {fileError && (
          <div className="mt-4">
            <ErrorBanner message={fileError} />
          </div>
        )}
      </Card>

      {(csvParsed !== null || hammondParsed !== null) && (
        <Card title={t('importer:options.title')}>
          <div className="grid grid-cols-1 gap-4 sm:grid-cols-2 lg:grid-cols-5">
            {!isJsonPreset && (
              <>
                <SelectField
                  label={t('importer:options.delimiter')}
                  value={delimiterMode}
                  onChange={(val) => { handleDelimiterChange(val as 'auto' | CsvDelimiter) }}
                  options={[
                    { value: 'auto', label: t('importer:options.delimiters.auto') },
                    { value: ',', label: t('importer:options.delimiters.comma') },
                    { value: ';', label: t('importer:options.delimiters.semicolon') },
                  ]}
                />
                <SelectField
                  label={t('importer:options.dateFormat')}
                  value={dateFormat}
                  onChange={(val) => {
                    setDateFormat(val as DateFormat)
                    setRowOverrides({})
                  }}
                  options={[
                    { value: 'auto', label: t('importer:options.dateFormats.auto') },
                    { value: 'ymd', label: t('importer:options.dateFormats.ymd') },
                    { value: 'dmy', label: t('importer:options.dateFormats.dmy') },
                    { value: 'mdy', label: t('importer:options.dateFormats.mdy') },
                  ]}
                />
              </>
            )}
            <SelectField
              label={t('importer:options.distanceUnit')}
              value={distanceUnit}
              onChange={(val) => {
                setDistanceUnitOverride(val as 'km' | 'mi')
                setRowOverrides({})
              }}
              options={[
                { value: 'km', label: t('importer:options.distanceUnits.km') },
                { value: 'mi', label: t('importer:options.distanceUnits.mi') },
              ]}
            />
            {hasFillUps && (
              <SelectField
                label={t('importer:options.volumeUnit')}
                value={volumeUnit}
                onChange={(val) => {
                  setVolumeUnitOverride(val as ImportVolumeUnit)
                }}
                options={VOLUME_UNITS.map((u) => ({ value: u, label: t(`importer:options.volumeUnits.${u}`) }))}
              />
            )}
            {!isJsonPreset && (
              <SelectField
                label={t('importer:options.defaultType')}
                value={defaultKind}
                onChange={(val) => {
                  setDefaultKindOverride(val as 'service' | 'repair' | 'accessory')
                  setRowOverrides({})
                }}
                options={[
                  { value: 'service', label: t('importer:options.defaultTypes.service') },
                  { value: 'repair', label: t('importer:options.defaultTypes.repair') },
                  { value: 'accessory', label: t('importer:options.defaultTypes.accessory') },
                ]}
              />
            )}
            <SelectField
              label={t('importer:options.defaultCategory')}
              value={String(defaultCategoryId)}
              onChange={(val) => {
                setDefaultCategoryOverride(Number(val))
                setRowOverrides({})
              }}
              options={categorySelectOptions}
            />
          </div>

          {!isJsonPreset && csvParsed && csvParsed.headers.length > 0 && (
            <div className="mt-4 border-t border-zinc-800 pt-4">
              <button
                type="button"
                aria-expanded={mappingOpen}
                onClick={() => { setMappingOpen((v) => !v) }}
                className="focus-ring inline-flex items-center gap-1.5 rounded text-sm font-medium text-zinc-200 hover:text-zinc-100"
              >
                {mappingOpen ? <ChevronDown size={16} aria-hidden /> : <ChevronRight size={16} aria-hidden />}
                {t('importer:mapping.title')}
              </button>
              {mappingOpen && (
                <div className="mt-3 grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-3">
                  {[...MAPPING_FIELDS, ...(isFuelHeader ? FUEL_MAPPING_FIELDS : [])].map((field) => {
                    const current = mapping[field.key]
                    return (
                      <SelectField
                        key={field.key}
                        label={t(`importer:${field.labelKey}`)}
                        value={current === null ? '' : String(current)}
                        onChange={(val) => {
                          setMapping((prev) => ({
                            ...prev,
                            [field.key]: val === '' ? null : Number(val),
                          }))
                          setRowOverrides({})
                        }}
                        options={headerOptions}
                      />
                    )
                  })}
                </div>
              )}
            </div>
          )}
        </Card>
      )}

      {showSkippedBanner && (
        <Notice tone="amber">
          <div className="space-y-1">
            <p>{t('importer:preview.skippedExplanation')}</p>
            <div className="flex flex-wrap gap-4 text-xs font-medium">
              {skippedFuel > 0 && (
                <span>
                  {t('importer:preview.counts.skippedFuel')}{': '}{fmt.number(skippedFuel)}
                </span>
              )}
              {skippedCompliance > 0 && (
                <span>
                  {t('importer:preview.counts.skippedCompliance')}{': '}{fmt.number(skippedCompliance)}
                </span>
              )}
            </div>
          </div>
        </Notice>
      )}

      {hasFillUps && fillUpBlock === 'no_write' && (
        <Notice tone="amber">{t('importer:preview.fuel.noWrite')}</Notice>
      )}
      {hasFillUps && fillUpBlock === 'logging_off' && (
        <Notice tone="amber">{t('importer:preview.fuel.loggingOff')}</Notice>
      )}
      {fuelLoggingWillEnable && (
        <Notice tone="sky">{t('importer:preview.fuel.willEnable')}</Notice>
      )}

      {batchCount > 5000 && (
        <ErrorBanner message={t('errors:import.too_many_records')} />
      )}

      {baseBuilt && rows.length > 0 && (
        <Card
          title={t('importer:preview.title')}
          actions={
            <div className="flex flex-wrap items-center gap-2">
              {duplicateCount > 0 && (
                <Button size="sm" onClick={skipAllDuplicates}>
                  <SkipForward size={14} aria-hidden />
                  {t('importer:table.skipAllDuplicates')}
                </Button>
              )}
              {selectedVehicleId > 0 && batchCount > 0 && batchCount <= 5000 && (
                <Button size="sm" onClick={() => { void previewQuery.refetch() }} disabled={previewQuery.isFetching}>
                  {t('importer:actions.preview')}
                </Button>
              )}
            </div>
          }
        >
          <div className="space-y-4">
            <DefinitionList
              items={[
                { label: t('importer:preview.counts.serviceLogs'), value: fmt.number(batch.services.length) },
                { label: t('importer:preview.counts.repairs'), value: fmt.number(batch.repairs.length) },
                { label: t('importer:preview.counts.accessories'), value: fmt.number(batch.accessories.length) },
                ...(hasFillUps ? [{ label: t('importer:preview.counts.fillUps'), value: fmt.number(fillUpCount) }] : []),
                { label: t('importer:preview.counts.duplicates'), value: fmt.number(duplicateCount) },
                { label: t('importer:preview.counts.errors'), value: fmt.number(totalErrorCount) },
              ]}
            />

            {previewQuery.data?.odometer_update_km != null && (
              <Notice tone="sky">
                {t('importer:preview.odometerUpdate', {
                  value: fmt.distance(previewQuery.data.odometer_update_km, targetVehicle?.odometer_unit ?? 'km'),
                })}
              </Notice>
            )}

            {previewQuery.isFetching && <Loading />}
            {previewQuery.isError && <ErrorBanner message={errorText(previewQuery.error)} />}

            <Table>
              <thead>
                <tr>
                  <th>{t('importer:table.row')}</th>
                  <th>{t('importer:table.type')}</th>
                  <th>{t('importer:table.date')}</th>
                  <th>{t('importer:table.odometer')}</th>
                  <th>{t('importer:table.description')}</th>
                  <th>{t('importer:table.category')}</th>
                  <th>{t('importer:table.cost')}</th>
                  <th>{t('importer:table.status')}</th>
                </tr>
              </thead>
              <tbody>
                {visibleRows.map((row) => {
                  const isSkipped = row.kind === 'skip'
                  const serverCode = row.kind !== 'skip' ? serverErrorMap.get(rowKey(row.kind, row.rowIndex)) : undefined
                  const dupReason = row.kind !== 'skip' ? duplicateMap.get(rowKey(row.kind, row.rowIndex)) : undefined
                  const rowErrCode = row.parseError ?? serverCode
                  const isFillUpRow = fillUpRowIndexes.has(row.rowIndex)

                  let statusBadge = <Badge tone="emerald">{t('importer:table.badges.ready')}</Badge>
                  if (isSkipped) {
                    if (row.skipReason === 'fuel') {
                      statusBadge = <Badge tone="amber">{t('importer:table.badges.fuelSkipped')}</Badge>
                    } else if (row.skipReason === 'compliance') {
                      statusBadge = <Badge tone="amber">{t('importer:table.badges.complianceSkipped')}</Badge>
                    } else {
                      statusBadge = <Badge tone="zinc">{t('importer:table.badges.skipped')}</Badge>
                    }
                  } else if (rowErrCode) {
                    statusBadge = <Badge tone="red">{t('importer:table.badges.invalid')}</Badge>
                  } else if (dupReason) {
                    statusBadge = <Badge tone="amber">{t('importer:table.badges.duplicate')}</Badge>
                  }

                  return (
                    <tr key={row.rowIndex} className={isSkipped ? 'opacity-60' : undefined}>
                      <td className="tabular-nums text-zinc-400">{fmt.number(row.rowIndex)}</td>
                      <td>
                        <select
                          aria-label={`${t('importer:table.type')} ${row.rowIndex}`}
                          value={row.kind}
                          onChange={(e) => {
                            const nextKind = e.target.value as ImportRecordKind
                            setRowOverrides((prev) => ({
                              ...prev,
                              [row.rowIndex]: { ...prev[row.rowIndex], kind: nextKind },
                            }))
                          }}
                          className={`${inputClass} h-8 min-w-36 py-1 text-xs`}
                        >
                          {isFillUpRow ? (
                            <option value="fill_up" disabled={fillUpBlock !== null}>
                              {t('importer:table.types.fill_up')}
                            </option>
                          ) : (
                            <>
                              <option value="service" disabled={!canService}>
                                {t('importer:options.defaultTypes.service')}
                              </option>
                              <option value="repair" disabled={!canRepair}>
                                {t('importer:options.defaultTypes.repair')}
                              </option>
                              <option value="accessory" disabled={!canAccessory}>
                                {t('importer:options.defaultTypes.accessory')}
                              </option>
                            </>
                          )}
                          <option value="skip">{t('importer:table.types.skip')}</option>
                        </select>
                      </td>
                      <td className="whitespace-nowrap tabular-nums">
                        {row.date ? fmt.date(row.date) : none}
                      </td>
                      <td className="whitespace-nowrap tabular-nums">
                        {row.odometerKm !== null ? fmt.distance(row.odometerKm, 'km') : none}
                      </td>
                      <td className="max-w-xs truncate" title={row.description || row.notes}>
                        {isFillUpRow
                          ? [row.volumeMl !== null ? fmt.fuelVolume(row.volumeMl) : '', row.notes].filter(Boolean).join(' · ') || none
                          : row.description || row.notes || none}
                      </td>
                      <td>
                        {row.kind === 'service' ? (
                          <select
                            aria-label={`${t('importer:table.category')} ${row.rowIndex}`}
                            value={String(row.categoryId)}
                            onChange={(e) => {
                              const nextCat = Number(e.target.value)
                              setRowOverrides((prev) => ({
                                ...prev,
                                [row.rowIndex]: { ...prev[row.rowIndex], categoryId: nextCat },
                              }))
                            }}
                            className={`${inputClass} h-8 min-w-36 py-1 text-xs`}
                          >
                            {availableCategories.map((c) => (
                              <option key={c.id} value={String(c.id)}>
                                {categoryLabel(c, t)}
                              </option>
                            ))}
                          </select>
                        ) : (
                          none
                        )}
                      </td>
                      <td className="whitespace-nowrap tabular-nums">
                        {row.costCents !== null ? fmt.money(row.costCents) : none}
                      </td>
                      <td>
                        <div className="flex flex-col items-start gap-1">
                          {statusBadge}
                          {rowErrCode && (
                            <span className="text-xs text-red-400">
                              {t(`errors:${rowErrCode}`, { defaultValue: rowErrCode })}
                            </span>
                          )}
                        </div>
                      </td>
                    </tr>
                  )
                })}
              </tbody>
            </Table>

            {rows.length > ROW_RENDER_LIMIT && !showAllRows && (
              <Button size="sm" onClick={() => { setShowAllRows(true) }}>
                {t('common:actions.loadMore')}
              </Button>
            )}
          </div>
        </Card>
      )}

      {commitMutation.isError && <ErrorBanner message={errorText(commitMutation.error)} />}

      {baseBuilt && (
        <div className="flex flex-wrap items-center gap-3">
          <Button
            variant="primary"
            disabled={!canConfirm}
            onClick={() => { commitMutation.mutate() }}
          >
            {commitMutation.isPending ? t('importer:actions.importing') : t('importer:actions.confirm')}
          </Button>
          <Button onClick={resetAll} disabled={commitMutation.isPending}>
            {t('importer:actions.startOver')}
          </Button>
        </div>
      )}
    </div>
  )
}
