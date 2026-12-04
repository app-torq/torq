import { useState } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { api } from '../../lib/api'
import { queryKeys } from '../../lib/queryKeys'
import { distanceField, hoursToInput, parseHours, parseNumber, readDistance, type MetricField } from '../../lib/format'
import { kmIn, type DistanceUnit } from '../../lib/units'
import { fieldErrors, useErrorText } from '../../lib/errors'
import { canOn } from '../../lib/permissions'
import { vehicleName, type Reminder } from '../../lib/types'
import { useSession } from '../../app/session'
import { Button } from '../../components/Button'
import { Checkbox, FieldPair, SelectField, TextField } from '../../components/Field'
import { DateField } from '../../components/DateField'
import { NumberField } from '../../components/NumberField'
import { Dialog } from '../../components/Dialog'
import { ErrorBanner } from '../../components/ui'
import { invalidateOdometerDependents, useOdometerUnit, useVehicles } from '../vehicles/hooks'
import { appliesTo, categoryLabel, useCategories } from '../service-log/hooks'
import { useServicePlan } from './hooks'

interface Props {
  reminder: Reminder | null
  vehicleId?: number
  onClose: () => void
}

const str = (n: number | null | undefined) => (n === null || n === undefined ? '' : String(n))

/** A category's default interval in unit; miles are rounded to 500 for a sensible prefill. */
function defaultInterval(km: number | null, unit: DistanceUnit): string {
  if (km === null) return ''
  return unit === 'mi' ? String(Math.max(500, Math.round(kmIn(km, 'mi') / 500) * 500)) : String(km)
}

export function ReminderForm({ reminder, vehicleId, onClose }: Props) {
  const { t } = useTranslation('reminders')
  const { user } = useSession()
  const nf = user.number_format
  const qc = useQueryClient()
  const errorText = useErrorText()
  const vehicles = useVehicles('false')
  const categories = useCategories(reminder !== null)

  const [vehicle, setVehicle] = useState(String(reminder?.vehicle_id ?? vehicleId ?? ''))
  // Distance only for vehicles with an odometer; hours for vehicles with a meter.
  const selected = vehicles.data?.items.find((v) => String(v.id) === vehicle)
  const hasOdometer = selected?.has_odometer ?? true
  const meter = selected?.hour_meters[0]
  const unitOf = useOdometerUnit()
  const unit = vehicle ? unitOf(Number(vehicle)) : user.distance_unit
  // Distances are entered in the vehicle's unit; untouched fields keep their km.
  const [initial] = useState(() => {
    const f = (km: number | null | undefined): MetricField => distanceField(km, unit, nf)
    return { intervalKm: f(reminder?.interval_km), leadKm: f(reminder?.lead_km), startKm: f(reminder?.start_odometer_km) }
  })
  const [kind, setKind] = useState<'linked' | 'standalone'>(reminder && reminder.service_category_id === null ? 'standalone' : 'linked')
  const [categoryId, setCategoryId] = useState(str(reminder?.service_category_id))
  const [title, setTitle] = useState(reminder?.title ?? '')
  const [intervalKm, setIntervalKm] = useState(initial.intervalKm.text)
  // The km the distance text stands for: a plan interval shown in miles is saved unchanged.
  const [intervalKmBase, setIntervalKmBase] = useState(initial.intervalKm)
  // New reminders start from the vehicle's service plan (#28).
  const plan = useServicePlan(vehicle ? Number(vehicle) : undefined, reminder === null)
  const [timeUnit, setTimeUnit] = useState<'months' | 'days'>(reminder?.interval_days ? 'days' : 'months')
  const [intervalTime, setIntervalTime] = useState(str(reminder?.interval_months ?? reminder?.interval_days))
  const [leadKm, setLeadKm] = useState(initial.leadKm.text)
  const [leadDays, setLeadDays] = useState(str(reminder?.lead_days))
  const [startDate, setStartDate] = useState(reminder?.start_date ?? '')
  const [startKm, setStartKm] = useState(initial.startKm.text)
  const [unknown, setUnknown] = useState(reminder?.last_done_unknown ?? false)
  const [intervalHours, setIntervalHours] = useState(str(reminder?.interval_hours))
  const [leadHours, setLeadHours] = useState(str(reminder?.lead_hours))
  const [startHours, setStartHours] = useState(hoursToInput(reminder?.hour_meter_id ? reminder.start_hours : null, nf))
  const [local, setLocal] = useState<Record<string, string>>({})

  const save = useMutation({
    mutationFn: (body: Record<string, unknown>) => (reminder ? api.patch(`/reminders/${reminder.id}`, body) : api.post('/reminders', body)),
    onSuccess: async () => {
      await invalidateOdometerDependents(qc)
      await qc.invalidateQueries({ queryKey: queryKeys.reminders })
      onClose()
    },
  })
  const fe = { ...fieldErrors(save.error), ...local }

  const onCategory = (id: string) => {
    setCategoryId(id)
    const c = categories.data?.items.find((x) => String(x.id) === id)
    if (!c || reminder || intervalKm !== '' || intervalTime !== '' || intervalHours !== '') return
    // The plan's intervals come first, then the category's generic default.
    const item = plan.data?.items.find((it) => it.service_category_id === c.id)
    if (item) {
      if (hasOdometer) {
        const base = distanceField(item.interval_km, unit, nf)
        setIntervalKmBase(base)
        setIntervalKm(base.text)
      }
      setIntervalTime(str(item.interval_months))
      if (meter) setIntervalHours(str(item.interval_hours))
    } else {
      if (hasOdometer) setIntervalKm(defaultInterval(c.default_interval_km, unit))
      setIntervalTime(str(c.default_interval_months))
    }
    setTimeUnit('months')
  }

  const submit = () => {
    const errs: Record<string, string> = {}
    const int = (field: string, raw: string): number | null => {
      if (raw.trim() === '') return null
      const n = parseNumber(raw, nf)
      if (n === null || !Number.isInteger(n) || n < 0) {
        errs[field] = 'validation.number'
        return null
      }
      return n
    }
    const dist = (field: string, raw: string, init: MetricField): number | null => {
      if (raw.trim() === '') return null
      const km = readDistance(raw, init, unit, nf)
      if (km === null) errs[field] = 'validation.number'
      return km
    }
    if (!vehicle) errs.vehicle_id = 'validation.required'
    const time = int(timeUnit === 'months' ? 'interval_months' : 'interval_days', intervalTime)
    const body: Record<string, unknown> = {
      vehicle_id: Number(vehicle),
      service_category_id: kind === 'linked' && categoryId ? Number(categoryId) : null,
      title: kind === 'standalone' ? title : '',
      interval_km: hasOdometer ? dist('interval_km', intervalKm, intervalKmBase) : null,
      interval_months: timeUnit === 'months' ? time : null,
      interval_days: timeUnit === 'days' ? time : null,
      start_date: startDate,
      last_done_unknown: unknown,
    }
    if (hasOdometer) body.start_odometer_km = dist('start_odometer_km', startKm, initial.startKm)
    const ih = meter ? int('interval_hours', intervalHours) : null
    body.hour_meter_id = meter && ih !== null ? meter.id : null
    body.interval_hours = ih
    const lh = ih !== null ? int('lead_hours', leadHours) : null
    if (reminder || lh !== null) body.lead_hours = lh
    if (meter && ih !== null && startHours.trim() !== '') {
      const h = parseHours(startHours, nf)
      if (h === null || h === undefined) errs.start_hours = 'validation.number'
      else body.start_hours = h
    }
    const lk = dist('lead_km', leadKm, initial.leadKm)
    const ld = int('lead_days', leadDays)
    // On create, omitted leads use server defaults; on edit, empty means no lead.
    if (reminder || lk !== null) body.lead_km = lk
    if (reminder || ld !== null) body.lead_days = ld
    if (kind === 'linked' && !categoryId) errs.service_category_id = 'validation.required'
    setLocal(errs)
    if (Object.keys(errs).length === 0) save.mutate(body)
  }

  const km = t(`common:units.${unit}`)
  return (
    <Dialog
      open
      wide
      onClose={onClose}
      title={reminder ? t('edit') : t('add')}
      footer={
        <>
          <Button onClick={onClose}>{t('common:actions.cancel')}</Button>
          <Button variant="primary" onClick={submit} disabled={save.isPending}>
            {t('common:actions.save')}
          </Button>
        </>
      }
    >
      <div className="space-y-4">
        {save.isError && Object.keys(fieldErrors(save.error)).length === 0 && <ErrorBanner message={errorText(save.error)} />}
        <div className="form-grid grid grid-cols-1 gap-4 sm:grid-cols-2">
          <SelectField
            label={t('fields.vehicle')}
            value={vehicle}
            onChange={setVehicle}
            disabled={reminder !== null || vehicleId !== undefined}
            error={fe.vehicle_id}
            options={[{ value: '', label: '—' }, ...(vehicles.data?.items ?? []).filter((v) => canOn(v, 'reminders.write') || String(v.id) === vehicle).map((v) => ({ value: String(v.id), label: vehicleName(v) }))]}
          />
          <SelectField
            label={t('fields.kind')}
            value={kind}
            onChange={(v) => { setKind(v as 'linked' | 'standalone') }}
            options={[{ value: 'linked', label: t('kind.linked') }, { value: 'standalone', label: t('kind.standalone') }]}
          />
          {kind === 'linked' ? (
            <SelectField
              label={t('fields.category')}
              value={categoryId}
              onChange={onCategory}
              error={fe.service_category_id}
              className="sm:col-span-2"
              options={[
                { value: '', label: '—' },
                ...(categories.data?.items ?? [])
                  .filter((c) => String(c.id) === categoryId || appliesTo(c, selected?.vehicle_type))
                  .map((c) => ({ value: String(c.id), label: categoryLabel(c, t) })),
              ]}
            />
          ) : (
            <TextField label={t('fields.title')} value={title} onChange={setTitle} hint={t('fields.titleHint')} error={fe.title} maxLength={120} className="sm:col-span-2" />
          )}
          {hasOdometer && <NumberField label={t('fields.intervalKm')} unit={km} decimal={false} value={intervalKm} onChange={setIntervalKm} error={fe.interval_km} optional />}
          {meter && <NumberField label={t('fields.intervalHours', { name: meter.name })} unit={t('common:units.h')} decimal={false} value={intervalHours} onChange={setIntervalHours} error={fe.interval_hours ?? fe.hour_meter_id} optional />}
          <FieldPair>
            <NumberField label={t('fields.intervalTime')} decimal={false} value={intervalTime} onChange={setIntervalTime} error={fe.interval_months ?? fe.interval_days} className="flex-1" optional />
            <SelectField
              label={t('fields.timeUnit')}
              value={timeUnit}
              onChange={(v) => { setTimeUnit(v as 'months' | 'days') }}
              options={[{ value: 'months', label: t('fields.months') }, { value: 'days', label: t('fields.days') }]}
              className="w-32"
            />
          </FieldPair>
          {hasOdometer && <NumberField label={t('fields.leadKm')} unit={km} decimal={false} value={leadKm} onChange={setLeadKm} error={fe.lead_km} hint={t('fields.leadHint')} optional />}
          {meter && <NumberField label={t('fields.leadHours')} unit={t('common:units.h')} decimal={false} value={leadHours} onChange={setLeadHours} error={fe.lead_hours} hint={t('fields.leadHoursHint')} optional />}
          <NumberField label={t('fields.leadDays')} unit={t('fields.days')} decimal={false} value={leadDays} onChange={setLeadDays} error={fe.lead_days} optional />
          <div className="sm:col-span-2">
            <Checkbox label={t('fields.lastDoneUnknown')} checked={unknown} onChange={setUnknown} />
            <p className="mt-1 text-xs text-zinc-400">{t('fields.lastDoneUnknownHint')}</p>
          </div>
          {!unknown && (
            <>
              <DateField label={t('fields.startDate')} value={startDate} onChange={setStartDate} error={fe.start_date} hint={t('fields.startHint')} optional />
              {hasOdometer && <NumberField label={t('fields.startOdometer')} unit={km} decimal={false} value={startKm} onChange={setStartKm} error={fe.start_odometer_km} optional />}
              {meter && <NumberField label={t('fields.startHours', { name: meter.name })} unit={t('common:units.h')} value={startHours} onChange={setStartHours} error={fe.start_hours} optional />}
            </>
          )}
        </div>
      </div>
    </Dialog>
  )
}
