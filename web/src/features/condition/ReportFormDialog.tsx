import { useId, useState, type SubmitEvent } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { createConditionReport, updateConditionReport } from '../../lib/api'
import { distanceField, metricField, readDistance, readMetricField, type MetricField } from '../../lib/format'
import { LENGTH } from '../../lib/units'
import { fieldErrors, useErrorText } from '../../lib/errors'
import { useCan } from '../../lib/permissions'
import { useFormat } from '../../lib/useFormat'
import type { ConditionAreaCode, ConditionMeasurements, ConditionRating, ConditionReport, ConditionReportInput, Vehicle } from '../../lib/types'
import { useSession } from '../../app/session'
import { Button } from '../../components/Button'
import { DateField } from '../../components/DateField'
import { Dialog } from '../../components/Dialog'
import { TextAreaField, TextField } from '../../components/Field'
import { NumberField } from '../../components/NumberField'
import { ErrorBanner } from '../../components/ui'
import { useMarkdownHint } from '../../components/RichText'
import { invalidateOdometerDependents } from '../vehicles/hooks'
import { conditionAreas, conditionRatings, ratingTone } from './shared'
import { defOf, formKeysFor, groupKind, groupMaxMm, measurementDefs, type MeasurementGroup, type MeasurementKey } from './measurements'

export interface ReportFormDialogProps {
  open: boolean
  onClose: () => void
  vehicle: Vehicle
  /** The report to edit; a new one without. */
  report?: ConditionReport
  /** Called with the saved report, e.g. to open a new one. */
  onSaved?: (r: ConditionReport) => void
}

/** Modal to start a condition report or edit its header and area ratings. */
export function ReportFormDialog(props: ReportFormDialogProps) {
  return <ReportFormDialogInner key={`${String(props.open)}:${String(props.report?.id ?? 'new')}`} {...props} />
}

type AreaState = { rating: ConditionRating; note: string }

const selectedClass: Record<ConditionRating, string> = {
  good: 'bg-emerald-500/20 text-emerald-200',
  fair: 'bg-amber-500/20 text-amber-200',
  poor: 'bg-red-500/20 text-red-200',
  not_checked: 'bg-zinc-700 text-zinc-100',
}

/** Segmented rating control; buttons are large enough to tap during a walk-around. */
function RatingSelector({ label, value, onChange }: { label: string; value: ConditionRating; onChange: (r: ConditionRating) => void }) {
  const { t } = useTranslation('condition')
  return (
    <div role="radiogroup" aria-label={label} className="grid grid-cols-4 rounded-md border border-zinc-700 p-0.5">
      {conditionRatings.map((r) => (
        <button
          key={r}
          type="button"
          role="radio"
          aria-checked={value === r}
          data-tone={ratingTone[r]}
          onClick={() => { onChange(r) }}
          className={`focus-ring min-h-9 rounded px-2 py-1.5 text-xs ${value === r ? selectedClass[r] : 'text-zinc-400 hover:text-zinc-100'}`}
        >
          {t(`ratings.${r}`)}
        </button>
      ))}
    </div>
  )
}

function ReportFormDialogInner({ open, onClose, vehicle, report, onSaved }: ReportFormDialogProps) {
  const { t } = useTranslation('condition')
  const { user } = useSession()
  const nf = user.number_format
  const qc = useQueryClient()
  const fmt = useFormat()
  const errorText = useErrorText()
  const markdownHint = useMarkdownHint()
  const seesNotes = useCan('notes.view')
  const formId = useId()
  const unit = vehicle.odometer_unit
  const lengthUnit = user.length_unit
  const specOf = (k: MeasurementKey) => LENGTH[groupKind[defOf(k).group]][lengthUnit]
  const formKeys = formKeysFor(vehicle.vehicle_type)

  const [date, setDate] = useState(() => report?.report_date ?? new Date().toISOString().slice(0, 10))
  // A new report starts at the vehicle's current odometer; the stored value stays exact when untouched.
  const [initialOdometer] = useState(() => distanceField(report ? report.odometer_km : vehicle.current_odometer_km, unit, nf))
  const [odometer, setOdometer] = useState(initialOdometer.text)
  const [title, setTitle] = useState(report?.title ?? '')
  const [notes, setNotes] = useState(report?.notes ?? '')
  const [areas, setAreas] = useState<Record<ConditionAreaCode, AreaState>>(() => {
    const out = {} as Record<ConditionAreaCode, AreaState>
    for (const a of conditionAreas) {
      const cur = report?.areas.find((x) => x.area === a)
      out[a] = { rating: cur?.rating ?? 'not_checked', note: cur?.note ?? '' }
    }
    return out
  })
  // Measurements are typed in the user's length unit; untouched ones keep their stored mm.
  const [initialMeasures] = useState(() => {
    const out = {} as Record<MeasurementKey, MetricField>
    for (const d of measurementDefs) out[d.key] = metricField(report?.measurements[d.key], specOf(d.key), nf)
    return out
  })
  const [measures, setMeasures] = useState<Record<MeasurementKey, string>>(() => {
    const out = {} as Record<MeasurementKey, string>
    for (const d of measurementDefs) out[d.key] = initialMeasures[d.key].text
    return out
  })
  const [local, setLocal] = useState<Record<string, string>>({})
  const setArea = (a: ConditionAreaCode, patch: Partial<AreaState>) => {
    setAreas((cur) => ({ ...cur, [a]: { ...cur[a], ...patch } }))
  }

  const save = useMutation({
    mutationFn: (body: ConditionReportInput) => (report ? updateConditionReport(report.id, body) : createConditionReport(vehicle.id, body)),
    onSuccess: async (saved) => {
      // The report list and detail live under vehicles, as do the odometer and its readings.
      await invalidateOdometerDependents(qc)
      onSaved?.(saved)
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
      km = readDistance(odometer, initialOdometer, unit, nf)
      if (km === null) errs.odometer_km = 'validation.number'
    }
    const m: Partial<ConditionMeasurements> = {}
    for (const d of measurementDefs) {
      if (!formKeys.includes(d.key)) {
        // Not offered for this vehicle type: PUT replaces, so keep what is stored.
        if (report) m[d.key] = report.measurements[d.key]
        continue
      }
      const v = readMetricField(measures[d.key], initialMeasures[d.key], specOf(d.key), nf, false)
      if (v === undefined) errs[`measurements.${d.key}`] = 'validation.number'
      else if (report || v !== null) m[d.key] = v
    }
    setLocal(errs)
    if (Object.keys(errs).length > 0) return
    save.mutate({
      report_date: date,
      odometer_km: vehicle.has_odometer ? km : (report?.odometer_km ?? null),
      title,
      // Hidden notes are left out; the server keeps the stored ones.
      ...(seesNotes ? { notes } : {}),
      areas: conditionAreas.map((a) => ({ area: a, rating: areas[a].rating, note: areas[a].note })),
      // PUT replaces the measurements, so an edit sends all of them; a new report only those given.
      ...(report || Object.keys(m).length > 0 ? { measurements: m } : {}),
    })
  }

  const measureGroup = (group: MeasurementGroup) => {
    const keys = formKeys.filter((k) => defOf(k).group === group)
    const kind = groupKind[group]
    const unitLabel = t(`common:units.${LENGTH[kind][lengthUnit].label}`)
    const name = t(`measurements.groups.${group}`)
    return (
      <fieldset className="space-y-2">
        <legend className="text-xs uppercase tracking-wide text-zinc-400">{name}</legend>
        <p className="text-xs text-zinc-400">{t('measurements.rangeHint', { range: fmt.lengthRange(0, groupMaxMm[group], kind) })}</p>
        <div className="form-grid grid grid-cols-2 gap-3">
          {keys.map((k) => {
            const position = t(`measurements.positions.${defOf(k).position}`)
            return (
              <NumberField
                key={k}
                label={position}
                aria-label={t('measurements.fieldLabel', { measurement: name, position })}
                unit={unitLabel}
                value={measures[k]}
                onChange={(v) => { setMeasures((cur) => ({ ...cur, [k]: v })) }}
                error={fe[`measurements.${k}`]}
                optional
              />
            )
          })}
        </div>
      </fieldset>
    )
  }

  return (
    <Dialog
      open={open}
      onClose={onClose}
      title={report ? t('edit') : t('add')}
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
        <DateField label={t('fields.date')} value={date} onChange={setDate} error={fe.report_date} />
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
        <TextField label={t('fields.title')} value={title} onChange={setTitle} placeholder={t('fields.titlePlaceholder')} maxLength={200} error={fe.title} optional />
        {seesNotes && (
          <TextAreaField label={t('fields.notes')} value={notes} onChange={setNotes} error={fe.notes} hint={markdownHint} rows={3} optional />
        )}
        <fieldset className="space-y-4">
          <legend className="mb-2 text-sm font-medium text-zinc-200">{t('fields.areas')}</legend>
          {fe.areas && <p role="alert" className="text-xs text-red-300">{t(fe.areas, { ns: 'errors', defaultValue: fe.areas })}</p>}
          {conditionAreas.map((a) => (
            <div key={a} className="space-y-2 rounded-lg border border-zinc-800 p-3">
              <div className="text-sm font-medium text-zinc-100">{t(`areas.${a}`)}</div>
              <RatingSelector label={t('fields.ratingOf', { area: t(`areas.${a}`) })} value={areas[a].rating} onChange={(r) => { setArea(a, { rating: r }) }} />
              <TextField
                label={t('fields.areaNote')}
                value={areas[a].note}
                onChange={(v) => { setArea(a, { note: v }) }}
                maxLength={2000}
                aria-label={t('fields.noteOf', { area: t(`areas.${a}`) })}
                optional
              />
              {a === 'tyres' && measureGroup('tread')}
              {a === 'brakes' && (
                <>
                  {measureGroup('pad')}
                  {measureGroup('disc')}
                </>
              )}
            </div>
          ))}
        </fieldset>
      </form>
    </Dialog>
  )
}
