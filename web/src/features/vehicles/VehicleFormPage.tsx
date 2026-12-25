import { useCallback, useState, type SubmitEvent } from 'react'
import { useNavigate, useParams } from 'react-router'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { api, setFuelLogging, setInspectionTracking } from '../../lib/api'
import { queryKeys } from '../../lib/queryKeys'
import { metricField, metricToInput, parseDistance, parseHours, powerW, readMetricField } from '../../lib/format'
import { DISPLACEMENT, POWER, type DisplacementUnit, type DistanceUnit, type PowerUnit, type UnitSpec } from '../../lib/units'
import { vinWarning } from '../../lib/vin'
import { fieldErrors, useErrorText } from '../../lib/errors'
import { FUEL_TYPES, VEHICLE_TYPES, knownVehicleType, type CatalogEngine, type CatalogGeneration, type CatalogModel, type KbaVariant, type NumberFormat, type User, type Vehicle, type VehicleType } from '../../lib/types'
import { useSession } from '../../app/session'
import { Forbidden } from '../../app/RequireAdmin'
import { canOn, useCan } from '../../lib/permissions'
import { Button } from '../../components/Button'
import { Checkbox, SelectField, TextField } from '../../components/Field'
import { NumberField } from '../../components/NumberField'
import { Card, ErrorBanner, Loading, PageHeader } from '../../components/ui'
import { useVehicle } from './hooks'
import { AvatarUpload } from './AvatarUpload'
import { HsnTsnQuickFill } from './HsnTsnQuickFill'
import { useAutoFill } from './useAutoFill'
import { hasVersions, useCatalogEngines, useCatalogGenerations, useCatalogMakes, useCatalogModels, versionLabel, yearRange as years } from './catalog'
import { CreatableCombobox } from '../../components/CreatableCombobox'
import { useDebouncedValue } from '../../lib/useDebouncedValue'
import { useFormat } from '../../lib/useFormat'

export function VehicleFormPage() {
  const { id } = useParams()
  const canCreate = useCan('vehicles.create')
  if (id) return <EditVehicle id={Number(id)} />
  if (!canCreate) return <Forbidden />
  return <VehicleForm />
}

function EditVehicle({ id }: { id: number }) {
  const vehicle = useVehicle(id)
  const errorText = useErrorText()
  if (vehicle.isPending) return <Loading />
  if (vehicle.isError) return <ErrorBanner message={errorText(vehicle.error)} />
  if (!canOn(vehicle.data, 'vehicles.edit')) return <Forbidden />
  return <VehicleForm vehicle={vehicle.data} />
}

/** Raw form text per field; numbers are parsed on submit with the user's number format. */
export interface VehicleFormValues extends Record<string, string> {
  vehicleType: VehicleType
  make: string
  model: string
  chassis: string
  engine: string
  /** Engine/trim label picked from the catalog; shown only, never stored (the engine code is). */
  trim: string
  year: string
  vin: string
  plate: string
  hsn: string
  tsn: string
  displacement: string
  power: string
  fuel: string
  odometer: string
  odometerUnit: DistanceUnit
  /** What the vehicle is tracked by; an hour meter is created with it on create. */
  trackBy: TrackBy
  meterName: string
  meterHours: string
  /** '' follows the user's preference. */
  displacementUnit: DisplacementUnit | ''
  powerUnit: PowerUnit | ''
}

type TrackBy = 'odometer' | 'hours' | 'both'

const DISPLACEMENT_UNITS: DisplacementUnit[] = ['cc', 'l', 'ci']
const POWER_UNITS: PowerUnit[] = ['kw', 'ps', 'hp']

const num = (n: number | null | undefined) => (n == null ? '' : String(n))

/** Converts catalog and stored metric values to input text in the units the form shows. */
interface ValueText {
  displacement: (cc: number | null) => string
  power: (w: number | null) => string
}

interface Specs {
  displacement: UnitSpec
  power: UnitSpec
}

/** The input units: the vehicle's when set, otherwise the user's preference. */
function specsFor(user: User, displacementUnit: DisplacementUnit | '', powerUnit: PowerUnit | ''): Specs {
  return { displacement: DISPLACEMENT[displacementUnit || user.displacement_unit], power: POWER[powerUnit || user.power_unit] }
}

function valueText(specs: Specs, nf: NumberFormat): ValueText {
  return {
    displacement: (cc) => metricToInput(cc, specs.displacement, nf),
    power: (w) => metricToInput(w, specs.power, nf),
  }
}

function initialValues(user: User, v?: Vehicle): VehicleFormValues {
  const displacementUnit = v?.displacement_unit ?? ''
  const powerUnit = v?.power_unit ?? ''
  const text = valueText(specsFor(user, displacementUnit, powerUnit), user.number_format)
  return {
    vehicleType: knownVehicleType(v?.vehicle_type),
    make: v?.make ?? '',
    model: v?.model ?? '',
    chassis: v?.chassis_code ?? '',
    engine: v?.engine_code ?? '',
    trim: '',
    year: num(v?.model_year),
    vin: v?.vin ?? '',
    plate: v?.license_plate ?? '',
    hsn: v?.hsn ?? '',
    tsn: v?.tsn ?? '',
    displacement: text.displacement(v?.displacement_cc ?? null),
    power: text.power(v ? powerW(v) : null),
    fuel: v?.fuel_type ?? '',
    odometer: '',
    odometerUnit: v?.odometer_unit ?? user.distance_unit,
    trackBy: !v ? 'odometer' : !v.has_odometer ? 'hours' : v.hour_meters.length > 0 ? 'both' : 'odometer',
    meterName: '',
    meterHours: '',
    displacementUnit,
    powerUnit,
  }
}

/** Values a quick-fill sets; empty catalog values never overwrite the form (spec edge case "partial data"). */
function kbaFill(v: KbaVariant, text: ValueText): Partial<VehicleFormValues> {
  const out: Partial<VehicleFormValues> = { make: v.make }
  if (v.model) out.model = v.model
  if (v.generation) out.chassis = v.generation
  if (v.engine_code) out.engine = v.engine_code
  if (v.displacement_cc != null) out.displacement = text.displacement(v.displacement_cc)
  if (v.power_kw != null) out.power = text.power(v.power_kw * 1000)
  if (v.fuel_type) out.fuel = v.fuel_type
  return out
}

type TaxonomyField = 'make' | 'model' | 'chassis' | 'trim'

/** Fields cleared when a taxonomy level changes (FR-015); technical values stay. */
const dependants: Record<TaxonomyField, TaxonomyField[]> = {
  make: ['model', 'chassis', 'trim'],
  model: ['chassis', 'trim'],
  chassis: ['trim'],
  trim: [],
}

function VehicleForm({ vehicle }: { vehicle?: Vehicle }) {
  const seesIds = useCan('vehicle_ids.view')
  const { t } = useTranslation('vehicles')
  const { user } = useSession()
  const navigate = useNavigate()
  const qc = useQueryClient()
  const errorText = useErrorText()
  const nf = user.number_format
  const [values, setValues] = useState(() => initialValues(user, vehicle))
  const specs = specsFor(user, values.displacementUnit, values.powerUnit)
  const text = valueText(specs, nf)
  const displacementSpec = specs.displacement
  const powerSpec = specs.power
  // The stored values behind the converted texts, so an untouched field keeps its exact value.
  const [stored, setStored] = useState(() => ({
    displacement: metricField(vehicle?.displacement_cc, displacementSpec, nf),
    power: metricField(vehicle ? powerW(vehicle) : null, powerSpec, nf),
  }))
  const [local, setLocal] = useState<Record<string, string>>({})
  // Fuel logging has its own endpoint and permission; it is switched after the vehicle is saved.
  const [fuelLogging, setFuelLoggingOn] = useState(vehicle?.fuel_logging === true)
  const canSwitchFuel = canOn(vehicle, 'fuel_logging.manage')
  // Inspections likewise (#186).
  const [inspections, setInspectionsOn] = useState(vehicle?.inspection_tracking === true)
  const canSwitchInspections = canOn(vehicle, 'inspection_tracking.manage')
  const auto = useAutoFill(values, setValues)
  const { touch, fill } = auto

  /** Manual edit: updates the value and drops it from the undo snapshot. */
  const set = useCallback(
    (field: keyof VehicleFormValues) => (value: string) => {
      setValues((prev) => ({ ...prev, [field]: value }))
      touch(field)
    },
    [touch],
  )
  const onKbaFill = (v: KbaVariant) => { fill(kbaFill(v, text)) }

  /** Switching a vehicle's unit converts the typed value so it keeps its meaning. */
  const switchUnit = (field: 'displacement' | 'power', unitField: 'displacementUnit' | 'powerUnit', unit: string, to: UnitSpec) => {
    const value = readMetricField(values[field], stored[field], specs[field], nf, true)
    touch(unitField)
    if (value === undefined) {
      setValues((prev) => ({ ...prev, [unitField]: unit }))
      return
    }
    const next = metricField(value, to, nf)
    setStored((prev) => ({ ...prev, [field]: next }))
    setValues((prev) => ({ ...prev, [unitField]: unit, [field]: next.text }))
    touch(field)
  }
  const setDisplacementUnit = (u: string) => {
    switchUnit('displacement', 'displacementUnit', u, DISPLACEMENT[(u as DisplacementUnit | '') || user.displacement_unit])
  }
  const setPowerUnit = (u: string) => {
    switchUnit('power', 'powerUnit', u, POWER[(u as PowerUnit | '') || user.power_unit])
  }
  const unitLabel = (spec: UnitSpec) => t(`common:units.${spec.label}`)

  // Cascading catalog suggestions (US2). Each level queries only while its
  // field has focus; parents are matched by normalized text on the server.
  const fmt = useFormat()
  const [focused, setFocused] = useState<TaxonomyField | null>(null)
  const focus = (field: TaxonomyField) => (on: boolean) => { setFocused((f) => (on ? field : f === field ? null : f)) }
  const q = useDebouncedValue(values, 120)
  // Vans and motorcycles have no catalog generations: the chassis code stays free
  // text and the step after Model lists versions (specs/006-motorcycles).
  const vt = values.vehicleType
  const versions = hasVersions(vt)
  const makes = useCatalogMakes(vt, q.make, focused === 'make')
  const models = useCatalogModels(vt, values.make, q.model, focused === 'model')
  const modelsAll = useCatalogModels(vt, values.make, '', focused === 'model')
  const gens = useCatalogGenerations(vt, values.make, values.model, q.chassis, focused === 'chassis' && !versions)
  const gensAll = useCatalogGenerations(vt, values.make, values.model, '', focused === 'chassis' && !versions)
  const engines = useCatalogEngines(vt, values.make, values.model, values.chassis, q.trim, focused === 'trim')
  const enginesAll = useCatalogEngines(vt, values.make, values.model, values.chassis, '', focused === 'trim')

  /** A committed change of a taxonomy level clears the levels below it. */
  const commit = (field: TaxonomyField) => (_text: string, changed: boolean) => {
    if (!changed) return
    const cleared = Object.fromEntries(dependants[field].map((f) => [f, '']))
    setValues((prev) => ({ ...prev, ...cleared }))
  }
  const engineText = (e: CatalogEngine) =>
    versions ? versionLabel(e, fmt, vt === 'van' && e.fuel_type ? t(`fuel.${e.fuel_type}`) : null) : e.name
  const pickEngine = (e: CatalogEngine) => {
    setValues((prev) => ({ ...prev, trim: engineText(e) }))
    fill({
      ...(e.engine_code ? { engine: e.engine_code } : {}),
      ...(e.power_kw != null ? { power: text.power(e.power_kw * 1000) } : {}),
      ...(e.displacement_cc != null ? { displacement: text.displacement(e.displacement_cc) } : {}),
      ...(e.fuel_type ? { fuel: e.fuel_type } : {}),
    })
  }
  const engineLabel = (e: CatalogEngine) => {
    const details = [
      e.engine_code || null,
      e.power_kw != null ? fmt.powerShort(e.power_kw * 1000) : null,
      e.displacement_cc != null ? fmt.displacement(e.displacement_cc) : null,
    ].filter(Boolean)
    return details.length > 0 ? `${e.name} (${details.join(', ')})` : e.name
  }
  // Chassis codes ("S203") get body and years; fallback names already carry the years.
  const generationLabel = (g: CatalogGeneration) => {
    const y = years(g.year_from, g.year_to)
    const details = [g.body ? t(`catalogBody.${g.body}`) : '', y && !g.name.includes(y) ? y : ''].filter(Boolean)
    return details.length > 0 ? `${g.name} (${details.join(', ')})` : g.name
  }
  const vinIssue = vinWarning(values.vin)
  const vinHint = vinIssue ? <span className="text-amber-300">{t(`vinWarning.${vinIssue}`)}</span> : undefined
  // Power is entered in the vehicle's or preferred unit; the hint shows kW (or PS when that is kW).
  const enteredW = readMetricField(values.power, stored.power, powerSpec, nf, true)
  const otherSpec = POWER[powerSpec === POWER.kw ? 'ps' : 'kw']
  const powerHint = enteredW != null && enteredW > 0 ? `≈ ${fmt.number(Math.round(enteredW / otherSpec.factor))} ${t(`common:units.${otherSpec.label}`)}` : undefined
  const modelLabel = (m: CatalogModel) => {
    const y = years(m.year_from, m.year_to)
    return y ? `${m.name} (${y})` : m.name
  }

  const save = useMutation({
    mutationFn: async (body: Record<string, unknown>) => {
      if (!vehicle) return api.post<{ vehicle: Vehicle }>('/vehicles', body)
      const res = await api.patch<{ vehicle: Vehicle }>(`/vehicles/${vehicle.id}`, body)
      if (canSwitchFuel && fuelLogging !== (vehicle.fuel_logging === true)) await setFuelLogging(vehicle.id, fuelLogging)
      if (canSwitchInspections && inspections !== (vehicle.inspection_tracking === true)) await setInspectionTracking(vehicle.id, inspections)
      return res
    },
    onSuccess: async ({ vehicle: saved }) => {
      await qc.invalidateQueries({ queryKey: queryKeys.vehicles })
      await qc.invalidateQueries({ queryKey: queryKeys.dashboard })
      void navigate(`/vehicles/${saved.id}`)
    },
  })
  const fe = { ...fieldErrors(save.error), ...local }

  const submit = (e: SubmitEvent) => {
    e.preventDefault()
    const v = values
    const errs: Record<string, string> = {}
    const yearNum = v.year.trim() === '' ? null : Number(v.year)
    if (yearNum !== null && !Number.isInteger(yearNum)) errs.model_year = 'validation.number'
    const cc = readMetricField(v.displacement, stored.displacement, displacementSpec, nf, true)
    if (cc === undefined) errs.displacement_cc = 'validation.number'
    const w = readMetricField(v.power, stored.power, powerSpec, nf, true)
    if (w === undefined) errs.power_kw = 'validation.number'
    const body: Record<string, unknown> = {
      vehicle_type: v.vehicleType, make: v.make, model: v.model, chassis_code: v.chassis, model_year: yearNum, engine_code: v.engine,
      // Hidden VIN and plate aren't sent; the server keeps them.
      ...(seesIds ? { vin: v.vin.trim() === '' ? null : v.vin, license_plate: v.plate.trim() === '' ? null : v.plate } : {}),
      // HSN/TSN are saved whenever present, whether or not they matched (FR-022).
      hsn: v.hsn === '' ? null : v.hsn, tsn: v.tsn === '' ? null : v.tsn,
      // power_w is the precise value; power_kw (whole kW) is sent too so that clearing works on update.
      displacement_cc: cc ?? null, power_w: w ?? null, power_kw: w == null ? null : Math.max(1, Math.round(w / 1000)),
      fuel_type: v.fuel === '' ? null : v.fuel, odometer_unit: v.odometerUnit,
      displacement_unit: v.displacementUnit === '' ? null : v.displacementUnit,
      power_unit: v.powerUnit === '' ? null : v.powerUnit,
    }
    const hasOdometer = v.trackBy !== 'hours'
    if (!vehicle || vehicle.hour_meters.length > 0) body.has_odometer = hasOdometer
    if (!vehicle && hasOdometer) {
      const km = parseDistance(v.odometer, v.odometerUnit, nf)
      if (km === null) errs.current_odometer_km = 'validation.number'
      body.current_odometer_km = km
    }
    if (!vehicle && v.trackBy !== 'odometer') {
      const hours = parseHours(v.meterHours, nf)
      if (hours === null || hours === undefined) errs.meter_hours = 'validation.number'
      body.hour_meters = [{ name: v.meterName.trim() || t('hours.defaultName'), hours }]
    }
    setLocal(errs)
    if (Object.keys(errs).length === 0) save.mutate(body)
  }

  const hi = auto.isHighlighted
  // A new vehicle can be tracked any way; an existing one switches between
  // both and hours only once it has a meter (meters are added on its page).
  const trackByOptions: TrackBy[] = !vehicle ? ['odometer', 'hours', 'both'] : vehicle.hour_meters.length > 0 ? ['both', 'hours'] : ['odometer']

  return (
    <div className="max-w-2xl">
      <PageHeader title={vehicle ? t('edit') : t('add')} />
      <Card>
        <form onSubmit={submit} className="space-y-4" noValidate>
          {save.isError && Object.keys(fieldErrors(save.error)).length === 0 && <ErrorBanner message={errorText(save.error)} />}
          <HsnTsnQuickFill
            hsn={values.hsn}
            tsn={values.tsn}
            onChange={(hsn, tsn) => { setValues((prev) => ({ ...prev, hsn, tsn })) }}
            onFill={onKbaFill}
            canUndo={auto.canUndo}
            onUndo={auto.undo}
            hsnError={fe.hsn}
            tsnError={fe.tsn}
          />
          <div className="form-grid grid grid-cols-1 gap-4 sm:grid-cols-2">
            {/* Switching the type never clears what is filled in (spec US1, scenario 6). */}
            <SelectField
              label={t('fields.vehicleType')}
              value={values.vehicleType}
              onChange={(type) => { setValues((prev) => ({ ...prev, vehicleType: type as VehicleType })) }}
              options={VEHICLE_TYPES.map((type) => ({ value: type, label: t(`vehicleType.${type}`) }))}
              error={fe.vehicle_type}
              className="sm:col-span-2"
            />
            <CreatableCombobox
              label={t('fields.make')}
              value={values.make}
              onChange={set('make')}
              onSelect={(name: string) => { set('make')(name) }}
              onCommit={commit('make')}
              onFocusChange={focus('make')}
              items={makes.data?.map((m) => m.name)}
              itemText={(name) => name}
              catalogAvailable
              loading={makes.isFetching}
              error={fe.make}
              highlighted={hi('make')}
              required
            />
            <CreatableCombobox
              label={t('fields.model')}
              value={values.model}
              onChange={set('model')}
              onSelect={(m: CatalogModel) => { set('model')(m.name) }}
              onCommit={commit('model')}
              onFocusChange={focus('model')}
              items={models.data}
              itemText={(m) => m.name}
              renderItem={modelLabel}
              catalogAvailable={(modelsAll.data?.length ?? 0) > 0}
              loading={models.isFetching}
              error={fe.model}
              highlighted={hi('model')}
              required
            />
            <CreatableCombobox
              label={t('fields.chassisCode')}
              value={values.chassis}
              onChange={set('chassis')}
              onSelect={(g: CatalogGeneration) => { set('chassis')(g.name) }}
              onCommit={commit('chassis')}
              onFocusChange={focus('chassis')}
              items={versions ? undefined : gens.data}
              itemText={(g) => g.name}
              renderItem={generationLabel}
              catalogAvailable={!versions && (gensAll.data?.length ?? 0) > 0}
              loading={gens.isFetching}
              error={fe.chassis_code}
              hint={vt === 'motorcycle' ? t('fields.frameCodeHint') : t('fields.chassisCodeHint')}
              highlighted={hi('chassis')}
              optional
            />
            <CreatableCombobox
              label={versions ? t('fields.version') : t('fields.engineTrim')}
              value={values.trim}
              onChange={set('trim')}
              onSelect={pickEngine}
              onCommit={commit('trim')}
              onFocusChange={focus('trim')}
              items={engines.data}
              itemText={engineText}
              renderItem={versions ? engineText : engineLabel}
              catalogAvailable={(enginesAll.data?.length ?? 0) > 0}
              loading={engines.isFetching}
              hint={vt === 'van' ? t('fields.vanVersionHint') : versions ? t('fields.versionHint') : t('fields.engineTrimHint')}
              optional
            />
            <TextField label={t('fields.engineCode')} value={values.engine} onChange={set('engine')} error={fe.engine_code} hint={t('fields.engineCodeHint')} highlighted={hi('engine')} optional />
            <NumberField label={t('fields.displacement')} value={values.displacement} onChange={set('displacement')} error={fe.displacement_cc} unit={unitLabel(displacementSpec)} decimal={displacementSpec.decimals > 0} highlighted={hi('displacement')} optional />
            <NumberField label={t('fields.power')} value={values.power} onChange={set('power')} error={fe.power_kw ?? fe.power_w} unit={unitLabel(powerSpec)} decimal={false} hint={powerHint} highlighted={hi('power')} optional />
            <SelectField
              label={t('fields.displacementUnit')}
              value={values.displacementUnit}
              onChange={setDisplacementUnit}
              options={[
                { value: '', label: t('fields.unitPreference', { unit: unitLabel(DISPLACEMENT[user.displacement_unit]) }) },
                ...DISPLACEMENT_UNITS.map((u) => ({ value: u, label: t(`settings:preferences.displacement_unit.options.${u}`) })),
              ]}
              hint={t('fields.vehicleUnitHint')}
              error={fe.displacement_unit}
            />
            <SelectField
              label={t('fields.powerUnit')}
              value={values.powerUnit}
              onChange={setPowerUnit}
              options={[
                { value: '', label: t('fields.unitPreference', { unit: unitLabel(POWER[user.power_unit]) }) },
                ...POWER_UNITS.map((u) => ({ value: u, label: t(`settings:preferences.power_unit.options.${u}`) })),
              ]}
              error={fe.power_unit}
            />
            <SelectField
              label={t('fields.fuelType')}
              value={values.fuel}
              onChange={set('fuel')}
              options={[{ value: '', label: t('fields.notSet') }, ...FUEL_TYPES.map((f) => ({ value: f, label: t(`fuel.${f}`) }))]}
              error={fe.fuel_type}
              highlighted={hi('fuel')}
              optional
            />
            <NumberField label={t('fields.modelYear')} value={values.year} onChange={set('year')} error={fe.model_year} decimal={false} optional />
            {trackByOptions.length > 1 && (
              <SelectField
                label={t('fields.trackBy')}
                value={values.trackBy}
                onChange={set('trackBy')}
                options={trackByOptions.map((o) => ({ value: o, label: t(`trackBy.${o}`) }))}
                hint={t(vehicle ? 'fields.trackByEditHint' : 'fields.trackByHint')}
                error={fe.has_odometer}
              />
            )}
            {!vehicle && values.trackBy !== 'odometer' && (
              <>
                <TextField label={t('hours.name')} value={values.meterName} onChange={set('meterName')} placeholder={t('hours.defaultName')} error={fe['hour_meters.name']} maxLength={40} hint={t('hours.nameHint')} optional />
                <NumberField label={t('hours.current')} value={values.meterHours} onChange={set('meterHours')} unit={t('common:units.h')} error={fe.meter_hours ?? fe['hour_meters.hours']} />
              </>
            )}
            {!vehicle && values.trackBy !== 'hours' && (
              <NumberField label={t('fields.odometer')} value={values.odometer} onChange={set('odometer')} error={fe.current_odometer_km} unit={t(`common:units.${values.odometerUnit}`)} decimal={false} />
            )}
            {values.trackBy !== 'hours' && (
              <SelectField
                label={t('fields.odometerUnit')}
                value={values.odometerUnit}
                onChange={set('odometerUnit')}
                options={[{ value: 'km', label: t('odometerUnits.km') }, { value: 'mi', label: t('odometerUnits.mi') }]}
                hint={t('fields.odometerUnitHint')}
                error={fe.odometer_unit}
              />
            )}
            {seesIds && <>
            <TextField label={t('fields.vin')} value={values.vin} onChange={set('vin')} error={fe.vin} hint={vinHint} maxLength={32} optional />
            <TextField label={t('fields.licensePlate')} value={values.plate} onChange={set('plate')} error={fe.license_plate} maxLength={16} optional />
            </>}
            {vehicle && (
              <div className="sm:col-span-2">
                <Checkbox label={t('fuelLogging.label')} checked={fuelLogging} onChange={setFuelLoggingOn} disabled={!canSwitchFuel} />
                <p className="ml-6 text-xs text-zinc-400">{t('fuelLogging.hint')}</p>
                {!canSwitchFuel && <p className="ml-6 text-xs text-zinc-500">{t('fuelLogging.noPermission')}</p>}
              </div>
            )}
            {vehicle && (
              <div className="sm:col-span-2">
                <Checkbox label={t('inspectionTracking.label')} checked={inspections} onChange={setInspectionsOn} disabled={!canSwitchInspections} />
                <p className="ml-6 text-xs text-zinc-400">{t('inspectionTracking.hint')}</p>
                {!canSwitchInspections && <p className="ml-6 text-xs text-zinc-500">{t('inspectionTracking.noPermission')}</p>}
              </div>
            )}
          </div>
          <div className="flex gap-2">
            <Button type="submit" variant="primary" disabled={save.isPending}>
              {save.isPending ? t('common:actions.saving') : t('common:actions.save')}
            </Button>
            <Button onClick={() => void navigate(-1)}>{t('common:actions.cancel')}</Button>
          </div>
        </form>
      </Card>
      {vehicle && <AvatarUpload vehicle={vehicle} />}
    </div>
  )
}
