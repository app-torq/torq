import { useId, useState, type SubmitEvent } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { createFillUp, updateFillUp } from '../../lib/api'
import { queryKeys } from '../../lib/queryKeys'
import { distanceField, metricField, metricToInput, parseNumber, readDistance, readMetricField, toInputValue } from '../../lib/format'
import { FUEL_VOLUME, fuelPriceSpec, fuelVolumeUnit } from '../../lib/units'
import { fieldErrors, useErrorText } from '../../lib/errors'
import { useCan } from '../../lib/permissions'
import { useFormat } from '../../lib/useFormat'
import type { FillUp, FillUpInput, NumberFormat, Vehicle } from '../../lib/types'
import { useSession } from '../../app/session'
import { Button } from '../../components/Button'
import { DateField } from '../../components/DateField'
import { Dialog } from '../../components/Dialog'
import { Checkbox, TextAreaField } from '../../components/Field'
import { NumberField } from '../../components/NumberField'
import { ErrorBanner } from '../../components/ui'
import { useMarkdownHint } from '../../components/RichText'
import { priceFromTotal, totalFromPrice } from './cost'

export interface FillUpDialogProps {
  open: boolean
  onClose: () => void
  vehicle: Vehicle
  /** The fill-up to edit; a new one without. */
  fillUp?: FillUp
}

/** Modal to log a fill-up or edit one. */
export function FillUpDialog(props: FillUpDialogProps) {
  return <FillUpDialogInner key={`${String(props.open)}:${String(props.fillUp?.id ?? 'new')}`} {...props} />
}

/** Which of price and total the user typed; the other one follows it. */
type CostSource = 'price' | 'total'

/** Input text for cents in currency units. */
function moneyText(cents: number | null, nf: NumberFormat): string {
  return cents === null ? '' : toInputValue(cents / 100, nf, 2)
}

/** Whole cents for money text: null when empty, undefined when it does not parse. */
function parseMoney(raw: string, nf: NumberFormat): number | null | undefined {
  if (raw.trim() === '') return null
  const n = parseNumber(raw, nf)
  return n === null ? undefined : Math.round(n * 100)
}

function FillUpDialogInner({ open, onClose, vehicle, fillUp }: FillUpDialogProps) {
  const { t } = useTranslation('fuel')
  const { user } = useSession()
  const nf = user.number_format
  const qc = useQueryClient()
  const fmt = useFormat()
  const errorText = useErrorText()
  const markdownHint = useMarkdownHint()
  const seesCosts = useCan('costs.view')
  const seesNotes = useCan('notes.view')
  const formId = useId()
  const unit = vehicle.odometer_unit
  const volumeSpec = FUEL_VOLUME[fuelVolumeUnit(user.volume_unit)]
  const priceSpec = fuelPriceSpec(fuelVolumeUnit(user.volume_unit))
  const unitLabel = t(`common:units.${volumeSpec.label}`)

  const [date, setDate] = useState(() => fillUp?.fill_date ?? new Date().toISOString().slice(0, 10))
  // The stored values behind the converted texts, so untouched fields keep their exact value.
  const [initial] = useState(() => ({
    odometer: distanceField(fillUp?.odometer_km ?? null, unit, nf),
    volume: metricField(fillUp?.volume_ml ?? null, volumeSpec, nf),
    price: metricField(fillUp?.price_per_l_cents ?? null, priceSpec, nf),
    total: { text: moneyText(fillUp?.total_cost_cents ?? null, nf), value: fillUp?.total_cost_cents ?? null },
  }))
  const [odometer, setOdometer] = useState(initial.odometer.text)
  const [volume, setVolume] = useState(initial.volume.text)
  const [price, setPrice] = useState(initial.price.text)
  const [total, setTotal] = useState(initial.total.text)
  const [source, setSource] = useState<CostSource>(() => (fillUp && fillUp.price_per_l_cents === null && fillUp.total_cost_cents !== null ? 'total' : 'price'))
  // Until price, total or amount change, an edited fill-up keeps both stored values.
  const [costTouched, setCostTouched] = useState(false)
  const [fullTank, setFullTank] = useState(fillUp?.full_tank ?? true)
  const [missedPrevious, setMissedPrevious] = useState(fillUp?.missed_previous ?? false)
  const [notes, setNotes] = useState(fillUp?.notes ?? '')
  const [local, setLocal] = useState<Record<string, string>>({})

  const readVolume = (raw: string) => readMetricField(raw, initial.volume, volumeSpec, nf, true)
  const readPrice = (raw: string) => readMetricField(raw, initial.price, priceSpec, nf, false)
  const readTotal = (raw: string) => (raw.trim() === initial.total.text.trim() ? initial.total.value : parseMoney(raw, nf))

  /** Recalculates the field that follows the typed one. */
  const follow = (from: CostSource, volumeText: string, priceText: string, totalText: string) => {
    const ml = readVolume(volumeText)
    if (from === 'price') {
      const p = readPrice(priceText)
      if (p === null) setTotal('')
      else if (p !== undefined && ml != null && ml > 0) setTotal(moneyText(totalFromPrice(p, ml), nf))
    } else {
      const c = readTotal(totalText)
      if (c === null) setPrice('')
      else if (c !== undefined && ml != null && ml > 0) setPrice(metricToInput(priceFromTotal(c, ml), priceSpec, nf))
    }
  }
  const changeVolume = (v: string) => {
    setVolume(v)
    setCostTouched(true)
    follow(source, v, price, total)
  }
  const changePrice = (v: string) => {
    setPrice(v)
    setSource('price')
    setCostTouched(true)
    follow('price', volume, v, total)
  }
  const changeTotal = (v: string) => {
    setTotal(v)
    setSource('total')
    setCostTouched(true)
    follow('total', volume, price, v)
  }

  const save = useMutation({
    mutationFn: (body: FillUpInput) => (fillUp ? updateFillUp(fillUp.id, body) : createFillUp(vehicle.id, body)),
    onSuccess: async () => {
      // Under vehicles: the fill-ups, the vehicle (its odometer) and its readings.
      await Promise.all([
        qc.invalidateQueries({ queryKey: queryKeys.vehicles }),
        qc.invalidateQueries({ queryKey: queryKeys.reports }),
        qc.invalidateQueries({ queryKey: queryKeys.dashboard }),
      ])
      onClose()
    },
  })

  const fe = { ...fieldErrors(save.error), ...local }
  const generalError = save.isError && Object.keys(fieldErrors(save.error)).length === 0 ? errorText(save.error) : undefined

  const submit = (e: SubmitEvent) => {
    e.preventDefault()
    const errs: Record<string, string> = {}

    let km: number | null = null
    if (vehicle.has_odometer && odometer.trim() !== '') {
      km = readDistance(odometer, initial.odometer, unit, nf)
      if (km === null) errs.odometer_km = 'validation.number'
    }
    const ml = readVolume(volume)
    if (ml === null) errs.volume_ml = 'validation.required'
    else if (ml === undefined) errs.volume_ml = 'validation.number'

    let priceCents: number | null = null
    let totalCents: number | null = null
    if (seesCosts) {
      if (!costTouched) {
        priceCents = initial.price.value
        totalCents = initial.total.value
      } else if (source === 'price') {
        // Only what the user typed is sent; the server derives the total.
        const p = readPrice(price)
        if (p === undefined) errs.price_per_l_cents = 'validation.number'
        else priceCents = p
      } else {
        const c = readTotal(total)
        if (c === undefined) errs.total_cost_cents = 'validation.number'
        else totalCents = c
      }
    }

    setLocal(errs)
    if (Object.keys(errs).length > 0 || ml == null) return

    save.mutate({
      fill_date: date,
      odometer_km: km,
      volume_ml: ml,
      full_tank: fullTank,
      missed_previous: missedPrevious,
      // Hidden values are left out; the server keeps the stored ones.
      ...(seesCosts ? { price_per_l_cents: priceCents, total_cost_cents: totalCents } : {}),
      ...(seesNotes ? { notes } : {}),
    })
  }

  return (
    <Dialog
      open={open}
      onClose={onClose}
      title={fillUp ? t('edit') : t('add')}
      footer={
        <>
          <Button onClick={onClose}>{t('common:actions.cancel')}</Button>
          <Button type="submit" form={formId} variant="primary" disabled={save.isPending}>
            {save.isPending ? t('common:actions.saving') : t('common:actions.save')}
          </Button>
        </>
      }
    >
      <form id={formId} onSubmit={submit} className="space-y-4" noValidate>
        {generalError && <ErrorBanner message={generalError} />}
        <DateField label={t('fields.date')} value={date} onChange={setDate} error={fe.fill_date} />
        {vehicle.has_odometer && (
          <NumberField
            label={t('fields.odometer')}
            unit={t(`common:units.${unit}`)}
            decimal={false}
            value={odometer}
            onChange={setOdometer}
            hint={t('fields.odometerHint', { value: fmt.distance(vehicle.current_odometer_km, unit) })}
            error={fe.odometer_km}
            optional
          />
        )}
        <NumberField label={t('fields.volume')} unit={unitLabel} value={volume} onChange={changeVolume} error={fe.volume_ml} />
        {seesCosts && (
          <>
            <NumberField
              label={t('fields.price', { unit: unitLabel })}
              unit={user.currency_symbol ?? user.currency_code}
              value={price}
              onChange={changePrice}
              error={fe.price_per_l_cents}
              optional
            />
            <NumberField
              label={t('fields.total')}
              unit={user.currency_symbol ?? user.currency_code}
              value={total}
              onChange={changeTotal}
              hint={t('fields.totalHint')}
              error={fe.total_cost_cents}
              optional
            />
          </>
        )}
        <div>
          <Checkbox label={t('fields.fullTank')} checked={fullTank} onChange={setFullTank} />
          <p className="ml-6 text-xs text-zinc-400">{t('fields.fullTankHint')}</p>
        </div>
        <div>
          <Checkbox label={t('fields.missedPrevious')} checked={missedPrevious} onChange={setMissedPrevious} />
          <p className="ml-6 text-xs text-zinc-400">{t('fields.missedPreviousHint')}</p>
        </div>
        {seesNotes && (
          <TextAreaField
            label={t('fields.notes')}
            value={notes}
            onChange={setNotes}
            placeholder={t('fields.notesPlaceholder')}
            error={fe.notes}
            hint={markdownHint}
            rows={3}
            optional
          />
        )}
      </form>
    </Dialog>
  )
}
