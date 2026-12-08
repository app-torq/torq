import { useId, useState, type SubmitEvent } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { api } from '../../lib/api'
import { queryKeys } from '../../lib/queryKeys'
import { distanceField, hoursToInput, metricField, parseHours, readDistance, readMetricField } from '../../lib/format'
import { LENGTH } from '../../lib/units'
import { fieldErrors, useErrorText } from '../../lib/errors'
import { useCan } from '../../lib/permissions'
import type { TyreSet, TyreTreadMeasurement, Vehicle } from '../../lib/types'
import { useSession } from '../../app/session'
import { Button } from '../../components/Button'
import { DateField } from '../../components/DateField'
import { Dialog } from '../../components/Dialog'
import { TextAreaField } from '../../components/Field'
import { NumberField } from '../../components/NumberField'
import { ErrorBanner } from '../../components/ui'
import { useMarkdownHint } from '../../components/RichText'

export interface TreadDialogProps {
  open: boolean
  onClose: () => void
  vehicle: Vehicle
  set: Pick<TyreSet, 'id' | 'name'>
  measurement?: TyreTreadMeasurement | undefined
}

/** Modal to log or edit a per-wheel tread depth measurement. */
export function TreadDialog(props: TreadDialogProps) {
  const key = `${String(props.open)}:${String(props.set.id)}:${String(props.measurement?.id ?? 'new')}`
  return <TreadDialogInner key={key} {...props} />
}

function TreadDialogInner({ open, onClose, vehicle, set, measurement }: TreadDialogProps) {
  const { t } = useTranslation('tyres')
  const markdownHint = useMarkdownHint()
  const { user } = useSession()
  const nf = user.number_format
  const lengthUnit = user.length_unit
  const treadSpec = LENGTH.tread[lengthUnit]
  const treadUnitLabel = t(`common:units.${treadSpec.label}`)
  const qc = useQueryClient()
  const errorText = useErrorText()
  const seesNotes = useCan('notes.view')
  const formId = useId()
  const unit = vehicle.odometer_unit
  const meter = vehicle.hour_meters[0]
  const isMoto = vehicle.vehicle_type === 'motorcycle'

  const [measuredOn, setMeasuredOn] = useState(() => measurement?.measured_on ?? new Date().toISOString().slice(0, 10))
  const [initialOdometer] = useState(() => distanceField(measurement?.odometer_km, unit, nf))
  const [odometer, setOdometer] = useState(initialOdometer.text)
  const [hours, setHours] = useState(() => hoursToInput(measurement?.hours, nf))
  const [notes, setNotes] = useState(() => measurement?.notes ?? '')

  const [initFL] = useState(() => metricField(measurement?.front_left_mm, treadSpec, nf))
  const [initFR] = useState(() => metricField(measurement?.front_right_mm, treadSpec, nf))
  const [initRL] = useState(() => metricField(measurement?.rear_left_mm, treadSpec, nf))
  const [initRR] = useState(() => metricField(measurement?.rear_right_mm, treadSpec, nf))
  const [initFront] = useState(() => metricField(measurement?.front_mm, treadSpec, nf))
  const [initRear] = useState(() => metricField(measurement?.rear_mm, treadSpec, nf))

  const [fl, setFl] = useState(initFL.text)
  const [fr, setFr] = useState(initFR.text)
  const [rl, setRl] = useState(initRL.text)
  const [rr, setRr] = useState(initRR.text)
  const [front, setFront] = useState(initFront.text)
  const [rear, setRear] = useState(initRear.text)

  const [local, setLocal] = useState<Record<string, string>>({})

  const save = useMutation({
    mutationFn: (body: Record<string, unknown>) =>
      measurement
        ? api.put<{ measurement: TyreTreadMeasurement }>(`/tyre-tread/${measurement.id}`, body)
        : api.post<{ measurement: TyreTreadMeasurement }>(`/tyre-sets/${set.id}/tread`, body),
    onSuccess: async () => {
      await Promise.all([
        qc.invalidateQueries({ queryKey: queryKeys.tyreSets(vehicle.id) }),
        qc.invalidateQueries({ queryKey: queryKeys.tyreSet(set.id) }),
        qc.invalidateQueries({ queryKey: queryKeys.tyreTread(set.id) }),
      ])
      onClose()
    },
  })

  const fe = { ...fieldErrors(save.error), ...local }
  const generalError = save.isError && Object.keys(fieldErrors(save.error)).length === 0 ? errorText(save.error) : undefined

  const submit = (e: SubmitEvent) => {
    e.preventDefault()
    const errs: Record<string, string> = {}

    const parseDepth = (raw: string, initial: typeof initFL, field: string) => {
      const val = readMetricField(raw, initial, treadSpec, nf, false)
      if (val === undefined) {
        errs[field] = 'validation.number'
        return null
      }
      return val
    }

    let km: number | null = null
    if (vehicle.has_odometer && odometer.trim() !== '') {
      km = readDistance(odometer, initialOdometer, unit, nf)
      if (km === null) errs.odometer_km = 'validation.number'
    }

    const h = meter ? parseHours(hours, nf) : null
    if (h === undefined) errs.hours = 'validation.number'

    const body: Record<string, unknown> = {
      measured_on: measuredOn,
      odometer_km: km,
      hour_meter_id: meter && h != null ? meter.id : null,
      hours: meter && h != null ? h : null,
      front_left_mm: isMoto ? null : parseDepth(fl, initFL, 'front_left_mm'),
      front_right_mm: isMoto ? null : parseDepth(fr, initFR, 'front_right_mm'),
      rear_left_mm: isMoto ? null : parseDepth(rl, initRL, 'rear_left_mm'),
      rear_right_mm: isMoto ? null : parseDepth(rr, initRR, 'rear_right_mm'),
      front_mm: isMoto ? parseDepth(front, initFront, 'front_mm') : null,
      rear_mm: isMoto ? parseDepth(rear, initRear, 'rear_mm') : null,
      ...(seesNotes ? { notes } : {}),
    }

    setLocal(errs)
    if (Object.keys(errs).length > 0) return
    save.mutate(body)
  }

  return (
    <Dialog
      open={open}
      onClose={onClose}
      title={measurement ? t('tread.edit') : t('tread.add')}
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
        <div className="text-sm font-medium text-zinc-300">{set.name}</div>
        {isMoto ? (
          <div className="form-grid grid grid-cols-1 gap-4 sm:grid-cols-2">
            <NumberField label={t('tread.positions.front')} unit={treadUnitLabel} value={front} onChange={setFront} error={fe.front_mm} />
            <NumberField label={t('tread.positions.rear')} unit={treadUnitLabel} value={rear} onChange={setRear} error={fe.rear_mm} />
          </div>
        ) : (
          <div className="form-grid grid grid-cols-1 gap-4 sm:grid-cols-2">
            <NumberField label={t('tread.positions.frontLeft')} unit={treadUnitLabel} value={fl} onChange={setFl} error={fe.front_left_mm} />
            <NumberField label={t('tread.positions.frontRight')} unit={treadUnitLabel} value={fr} onChange={setFr} error={fe.front_right_mm} />
            <NumberField label={t('tread.positions.rearLeft')} unit={treadUnitLabel} value={rl} onChange={setRl} error={fe.rear_left_mm} />
            <NumberField label={t('tread.positions.rearRight')} unit={treadUnitLabel} value={rr} onChange={setRr} error={fe.rear_right_mm} />
          </div>
        )}
        <div className="form-grid grid grid-cols-1 gap-4 sm:grid-cols-2">
          <DateField label={t('tread.measuredOn')} value={measuredOn} onChange={setMeasuredOn} error={fe.measured_on} className="sm:col-span-2" />
          {vehicle.has_odometer && (
            <NumberField
              label={t('tread.odometer')}
              unit={t(`common:units.${unit}`)}
              decimal={false}
              value={odometer}
              onChange={setOdometer}
              error={fe.odometer_km}
              optional
            />
          )}
          {meter && (
            <NumberField
              label={t('tread.hours', { name: meter.name })}
              unit={t('common:units.h')}
              value={hours}
              onChange={setHours}
              error={fe.hours ?? fe.hour_meter_id}
              optional
            />
          )}
        </div>
        {seesNotes && (
          <TextAreaField
            label={t('tread.notes')}
            value={notes}
            onChange={setNotes}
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
