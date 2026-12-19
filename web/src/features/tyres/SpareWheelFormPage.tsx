import { useState, type SubmitEvent } from 'react'
import { useNavigate } from 'react-router'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { api } from '../../lib/api'
import { queryKeys } from '../../lib/queryKeys'
import { metricField, parseMoneyToCents, readMetricField, toInputValue } from '../../lib/format'
import { useFormat } from '../../lib/useFormat'
import { LENGTH, PRESSURE, SPEED } from '../../lib/units'
import { fieldErrors, useErrorText } from '../../lib/errors'
import { useCan } from '../../lib/permissions'
import type { SpareWheelKind, SpareWheelLocation, SpareWheelType, TyreSpareWheel, Vehicle } from '../../lib/types'
import { useSession } from '../../app/session'
import { BackLink } from '../../components/BackLink'
import { Button } from '../../components/Button'
import { DateField } from '../../components/DateField'
import { SelectField, TextAreaField, TextField } from '../../components/Field'
import { NumberField } from '../../components/NumberField'
import { Card, ErrorBanner, Loading, PageHeader } from '../../components/ui'
import { useMarkdownHint } from '../../components/RichText'
import { useVehicleContext } from '../vehicles/VehicleDetailLayout'

const KINDS: readonly SpareWheelKind[] = ['full_size', 'space_saver', 'none']
const WHEEL_TYPES: readonly SpareWheelType[] = ['steel', 'alloy', 'other']
const LOCATIONS: readonly SpareWheelLocation[] = ['trunk', 'underneath', 'tailgate', 'roof', 'other']
/** The usual speed limit of a space-saver, in km/h, for the hint. */
const SPACE_SAVER_KMH = 80

/** Records or edits the vehicle's spare wheel (route tyres/spare). */
export function SpareWheelFormPage() {
  const vehicle = useVehicleContext()
  const errorText = useErrorText()
  const query = useQuery({
    queryKey: queryKeys.tyreSpareWheel(vehicle.id),
    queryFn: () =>
      api.get<{ spare_wheel: TyreSpareWheel | null }>(`/vehicles/${vehicle.id}/spare-wheel`).then((r) => r.spare_wheel ?? null),
  })
  if (query.isPending) return <Loading />
  if (query.isError) return <ErrorBanner message={errorText(query.error)} />
  return <SpareWheelForm vehicle={vehicle} spareWheel={query.data ?? undefined} />
}

export function SpareWheelForm({ vehicle, spareWheel }: { vehicle: Vehicle; spareWheel?: TyreSpareWheel | undefined }) {
  const { t } = useTranslation(['tyres', 'errors', 'common'])
  const markdownHint = useMarkdownHint()
  const fmt = useFormat()
  const { user } = useSession()
  const nf = user.number_format
  const seesCosts = useCan('costs.view')
  const seesNotes = useCan('notes.view')
  const navigate = useNavigate()
  const qc = useQueryClient()
  const errorText = useErrorText()

  const unit = vehicle.odometer_unit
  const treadSpec = LENGTH.tread[user.length_unit]
  const pressureSpec = PRESSURE[user.pressure_unit]
  const speedSpec = SPEED[unit]
  const back = `/vehicles/${vehicle.id}/tyres`
  const none = t('common:state.none')

  const [kind, setKind] = useState<SpareWheelKind>(spareWheel?.kind ?? 'full_size')
  const [brand, setBrand] = useState(spareWheel?.brand ?? '')
  const [model, setModel] = useState(spareWheel?.model ?? '')
  const [size, setSize] = useState(spareWheel?.size ?? '')
  const [dot, setDot] = useState(spareWheel?.dot ?? '')
  const [initTread] = useState(() => metricField(spareWheel?.tread_mm, treadSpec, nf))
  const [tread, setTread] = useState(initTread.text)
  const [wheelType, setWheelType] = useState<string>(spareWheel?.wheel_type ?? '')
  const [wheelSize, setWheelSize] = useState(spareWheel?.wheel_size ?? '')
  const [location, setLocation] = useState<string>(spareWheel?.location ?? '')
  const [initPressure] = useState(() => metricField(spareWheel?.pressure_bar, pressureSpec, nf))
  const [pressure, setPressure] = useState(initPressure.text)
  const [initSpeed] = useState(() => metricField(spareWheel?.max_speed_kmh, speedSpec, nf))
  const [maxSpeed, setMaxSpeed] = useState(initSpeed.text)
  const [purchaseDate, setPurchaseDate] = useState(spareWheel?.purchase_date ?? '')
  const [purchaseCost, setPurchaseCost] = useState(() =>
    spareWheel?.purchase_cost_cents == null ? '' : toInputValue(spareWheel.purchase_cost_cents / 100, nf, 2),
  )
  const [lastChecked, setLastChecked] = useState(spareWheel?.last_checked_on ?? '')
  const [notes, setNotes] = useState(spareWheel?.notes ?? '')
  const [local, setLocal] = useState<Record<string, string>>({})

  const save = useMutation({
    mutationFn: (body: Record<string, unknown>) =>
      api.put<{ spare_wheel: TyreSpareWheel }>(`/vehicles/${vehicle.id}/spare-wheel`, body),
    onSuccess: async (res) => {
      qc.setQueryData(queryKeys.tyreSpareWheel(vehicle.id), res.spare_wheel)
      await qc.invalidateQueries({ queryKey: queryKeys.reports })
      void navigate(back, { replace: true })
    },
  })

  const fe = { ...fieldErrors(save.error), ...local }
  const generalError = save.isError && Object.keys(fieldErrors(save.error)).length === 0 ? errorText(save.error) : undefined

  const hasTyre = kind !== 'none'
  const isSpaceSaver = kind === 'space_saver'

  const submit = (e: SubmitEvent) => {
    e.preventDefault()
    const errs: Record<string, string> = {}

    const metric = (raw: string, initial: typeof initTread, spec: typeof treadSpec, integer: boolean, field: string) => {
      const v = readMetricField(raw, initial, spec, nf, integer)
      if (v === undefined) {
        errs[field] = 'validation.number'
        return null
      }
      return v
    }
    const treadMM = hasTyre ? metric(tread, initTread, treadSpec, false, 'tread_mm') : null
    const pressureBar = hasTyre ? metric(pressure, initPressure, pressureSpec, false, 'pressure_bar') : null
    const speedKmh = isSpaceSaver ? metric(maxSpeed, initSpeed, speedSpec, true, 'max_speed_kmh') : null

    let costCents: number | null = null
    if (seesCosts && purchaseCost.trim() !== '') {
      costCents = parseMoneyToCents(purchaseCost, nf)
      if (costCents === null) errs.purchase_cost_cents = 'validation.number'
    }

    setLocal(errs)
    if (Object.keys(errs).length > 0) return

    save.mutate({
      kind,
      brand: hasTyre ? brand : '',
      model: hasTyre ? model : '',
      size: hasTyre ? size : '',
      dot: hasTyre ? dot : '',
      tread_mm: treadMM,
      wheel_type: hasTyre && wheelType ? wheelType : null,
      wheel_size: hasTyre ? wheelSize : '',
      location: hasTyre && location ? location : null,
      pressure_bar: pressureBar,
      max_speed_kmh: speedKmh,
      purchase_date: purchaseDate || null,
      last_checked_on: lastChecked || null,
      // Without costs.view or notes.view the server keeps the stored values.
      ...(seesCosts ? { purchase_cost_cents: costCents } : {}),
      ...(seesNotes ? { notes } : {}),
    })
  }

  const kindOptions = KINDS.map((k) => ({ value: k, label: t(`tyres:spare.kinds.${k}`) }))
  const wheelTypeOptions = [{ value: '', label: none }, ...WHEEL_TYPES.map((w) => ({ value: w, label: t(`tyres:spare.wheelTypes.${w}`) }))]
  const locationOptions = [{ value: '', label: none }, ...LOCATIONS.map((l) => ({ value: l, label: t(`tyres:spare.locations.${l}`) }))]

  return (
    <div className="max-w-3xl space-y-4">
      <BackLink fallback={back} />
      <PageHeader title={spareWheel ? t('tyres:spare.edit') : t('tyres:spare.add')} />
      <form onSubmit={submit} className="space-y-6" noValidate>
        {generalError && <ErrorBanner message={generalError} />}

        <Card>
          <div className="form-grid grid grid-cols-1 gap-4 sm:grid-cols-2">
            <SelectField
              label={t('tyres:spare.fields.kind')}
              value={kind}
              onChange={(v) => { setKind(v as SpareWheelKind) }}
              options={kindOptions}
              error={fe.kind}
              {...(hasTyre ? {} : { hint: t('tyres:spare.noneHint') })}
              className="sm:col-span-2"
            />
            {hasTyre && <>
              <TextField label={t('tyres:fields.brand')} value={brand} onChange={setBrand} maxLength={120} error={fe.brand} optional />
              <TextField label={t('tyres:fields.model')} value={model} onChange={setModel} maxLength={120} error={fe.model} optional />
              <TextField
                label={t('tyres:fields.size')}
                value={size}
                onChange={setSize}
                maxLength={64}
                placeholder={t('tyres:fields.sizePlaceholder')}
                error={fe.size}
                optional
              />
              <TextField
                label={t('tyres:fields.dot')}
                value={dot}
                onChange={setDot}
                maxLength={4}
                inputMode="numeric"
                hint={t('tyres:fields.dotHint')}
                error={fe.dot}
                optional
              />
              <NumberField
                label={t('tyres:spare.fields.tread')}
                unit={t(`common:units.${treadSpec.label}`)}
                value={tread}
                onChange={setTread}
                error={fe.tread_mm}
                optional
              />
              <NumberField
                label={t('tyres:spare.fields.pressure')}
                unit={t(`common:units.${pressureSpec.label}`)}
                value={pressure}
                onChange={setPressure}
                error={fe.pressure_bar}
                optional
              />
              <SelectField
                label={t('tyres:spare.fields.wheelType')}
                value={wheelType}
                onChange={setWheelType}
                options={wheelTypeOptions}
                error={fe.wheel_type}
                optional
              />
              <TextField
                label={t('tyres:spare.fields.wheelSize')}
                value={wheelSize}
                onChange={setWheelSize}
                maxLength={60}
                placeholder={t('tyres:spare.fields.wheelSizePlaceholder')}
                error={fe.wheel_size}
                optional
              />
              <SelectField
                label={t('tyres:spare.fields.location')}
                value={location}
                onChange={setLocation}
                options={locationOptions}
                error={fe.location}
                optional
              />
              {isSpaceSaver && (
                <NumberField
                  label={t('tyres:spare.fields.maxSpeed')}
                  unit={t(`common:units.${speedSpec.label}`)}
                  decimal={false}
                  value={maxSpeed}
                  onChange={setMaxSpeed}
                  hint={t('tyres:spare.maxSpeedHint', { speed: fmt.speed(SPACE_SAVER_KMH, unit) })}
                  error={fe.max_speed_kmh}
                  optional
                />
              )}
            </>}
          </div>
        </Card>

        <Card>
          <div className="form-grid grid grid-cols-1 gap-4 sm:grid-cols-2">
            <DateField
              label={t('tyres:fields.purchaseDate')}
              value={purchaseDate}
              onChange={setPurchaseDate}
              error={fe.purchase_date}
              optional
            />
            {seesCosts && (
              <NumberField
                label={t('tyres:spare.fields.purchaseCost')}
                value={purchaseCost}
                onChange={setPurchaseCost}
                error={fe.purchase_cost_cents}
                optional
              />
            )}
            <DateField
              label={t('tyres:spare.fields.lastChecked')}
              value={lastChecked}
              onChange={setLastChecked}
              error={fe.last_checked_on}
              optional
            />
            {seesNotes && (
              <TextAreaField
                label={t('tyres:spare.fields.notes')}
                value={notes}
                onChange={setNotes}
                error={fe.notes}
                hint={markdownHint}
                className="sm:col-span-2"
                optional
              />
            )}
          </div>
        </Card>

        <div className="flex gap-2">
          <Button type="submit" variant="primary" disabled={save.isPending}>
            {save.isPending ? t('common:actions.saving') : t('common:actions.save')}
          </Button>
          <Button onClick={() => void navigate(-1)}>{t('common:actions.cancel')}</Button>
        </div>
      </form>
    </div>
  )
}
