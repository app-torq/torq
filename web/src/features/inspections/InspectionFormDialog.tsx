import { useId, useState, type SubmitEvent } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Plus, X } from 'lucide-react'
import { createInspection, updateInspection } from '../../lib/api'
import { distanceField, readDistance } from '../../lib/format'
import { fieldErrors, useErrorText } from '../../lib/errors'
import { useCan } from '../../lib/permissions'
import { useFormat } from '../../lib/useFormat'
import type { Inspection, InspectionInput, InspectionResult, InspectionType, Vehicle } from '../../lib/types'
import { useSession } from '../../app/session'
import { Button, IconButton } from '../../components/Button'
import { DateField } from '../../components/DateField'
import { Dialog } from '../../components/Dialog'
import { SelectField, TextAreaField, TextField } from '../../components/Field'
import { NumberField } from '../../components/NumberField'
import { ErrorBanner } from '../../components/ui'
import { useMarkdownHint } from '../../components/RichText'
import { todayISO } from '../repairs/WorkLogSection'
import { addMonths, inspectionResults, invalidateInspections } from './shared'

export interface InspectionFormDialogProps {
  onClose: () => void
  vehicle: Vehicle
  types: InspectionType[]
  /** The inspection to edit; a new one without. */
  inspection?: Inspection
  /** The type a new inspection starts with. */
  typeId?: number
  /** Called with the saved inspection. */
  onSaved?: (i: Inspection) => void
}

const selectedClass: Record<InspectionResult, string> = {
  passed: 'bg-emerald-500/20 text-emerald-200',
  passed_with_defects: 'bg-amber-500/20 text-amber-200',
  failed: 'bg-red-500/20 text-red-200',
}

/** A defect row of the form; id is set for defects already stored. */
interface DefectRow {
  key: number
  id?: number
  description: string
}

/** Modal to record an inspection or change one. */
export function InspectionFormDialog({ onClose, vehicle, types, inspection, typeId, onSaved }: InspectionFormDialogProps) {
  const { t } = useTranslation('inspections')
  const { user } = useSession()
  const nf = user.number_format
  const qc = useQueryClient()
  const fmt = useFormat()
  const errorText = useErrorText()
  const markdownHint = useMarkdownHint()
  const seesNotes = useCan('notes.view')
  const formId = useId()
  const unit = vehicle.odometer_unit

  const [type, setType] = useState(() => String(inspection?.inspection_type_id ?? typeId ?? types[0]?.id ?? ''))
  const [date, setDate] = useState(() => inspection?.inspection_date ?? todayISO())
  const [initialOdometer] = useState(() => distanceField(inspection ? inspection.odometer_km : null, unit, nf))
  const [odometer, setOdometer] = useState(initialOdometer.text)
  const [result, setResult] = useState<InspectionResult>(inspection?.result ?? 'passed')
  const [defects, setDefects] = useState<DefectRow[]>(() => (inspection?.defects ?? []).map((d, i) => ({ key: i, id: d.id, description: d.description })))
  const [nextKey, setNextKey] = useState(() => inspection?.defects.length ?? 0)
  const [notes, setNotes] = useState(inspection?.notes ?? '')
  const intervalOf = (id: string) => types.find((x) => String(x.id) === id)?.interval_months
  const defaultDue = (id: string, d: string) => {
    const months = intervalOf(id)
    return months === undefined ? '' : (addMonths(d, months) ?? '')
  }
  const [nextDue, setNextDue] = useState(() => inspection ? (inspection.next_due_date ?? '') : defaultDue(type, date))
  // The next due date follows date and type until the user changes it; a stored one that differs counts as changed.
  const [dueEdited, setDueEdited] = useState(() => inspection !== undefined && (inspection.next_due_date ?? '') !== defaultDue(type, date))
  const [local, setLocal] = useState<Record<string, string>>({})

  const changeType = (v: string) => {
    setType(v)
    if (!dueEdited) setNextDue(defaultDue(v, date))
  }
  const changeDate = (v: string) => {
    setDate(v)
    if (!dueEdited) setNextDue(defaultDue(type, v))
  }
  const changeNextDue = (v: string) => {
    setNextDue(v)
    setDueEdited(true)
  }
  const addDefect = () => {
    setDefects((cur) => [...cur, { key: nextKey, description: '' }])
    setNextKey((k) => k + 1)
  }

  const save = useMutation({
    mutationFn: (body: InspectionInput) => (inspection ? updateInspection(inspection.id, body) : createInspection(vehicle.id, body)),
    onSuccess: async (saved) => {
      await invalidateInspections(qc)
      onSaved?.(saved)
      onClose()
    },
  })

  const serverErrors = fieldErrors(save.error)
  const fe = { ...serverErrors, ...local }
  const generalError = save.isError && Object.keys(serverErrors).length === 0 ? errorText(save.error) : undefined
  // Blank rows aren't sent, so server errors name the index among the rows that are.
  const sentRows = defects.filter((d) => d.description.trim() !== '')
  const defectError = (row: DefectRow) => {
    const i = sentRows.indexOf(row)
    return i < 0 ? undefined : (fe[`defects.${String(i)}.description`] ?? fe[`defects.${String(i)}.id`])
  }

  const submit = (e: SubmitEvent) => {
    e.preventDefault()
    const errs: Record<string, string> = {}
    if (type === '') errs.inspection_type_id = 'validation.required'
    if (date === '') errs.inspection_date = 'validation.required'
    let km: number | null = null
    if (vehicle.has_odometer && odometer.trim() !== '') {
      km = readDistance(odometer, initialOdometer, unit, nf)
      if (km === null) errs.odometer_km = 'validation.number'
    }
    setLocal(errs)
    if (Object.keys(errs).length > 0) return
    save.mutate({
      inspection_type_id: Number(type),
      inspection_date: date,
      odometer_km: vehicle.has_odometer ? km : (inspection?.odometer_km ?? null),
      result,
      // Hidden notes are left out; the server keeps the stored ones.
      ...(seesNotes ? { notes } : {}),
      next_due_date: nextDue === '' ? null : nextDue,
      defects: sentRows.map((d) => (d.id !== undefined ? { id: d.id, description: d.description.trim() } : { description: d.description.trim() })),
    })
  }

  return (
    <Dialog
      open
      onClose={onClose}
      title={inspection ? t('form.editTitle') : t('form.addTitle')}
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
        <SelectField
          label={t('form.type')}
          value={type}
          onChange={changeType}
          options={types.map((x) => ({ value: String(x.id), label: x.name }))}
          error={fe.inspection_type_id}
        />
        <DateField label={t('form.date')} value={date} onChange={changeDate} error={fe.inspection_date} />
        {vehicle.has_odometer && (
          <NumberField
            label={t('form.odometer')}
            unit={t(`common:units.${unit}`)}
            decimal={false}
            value={odometer}
            onChange={setOdometer}
            hint={t('form.odometerHint', { value: fmt.distance(vehicle.current_odometer_km, unit) })}
            error={fe.odometer_km}
            optional
          />
        )}
        <div className="space-y-1.5">
          <div id={`${formId}-result`} className="text-sm font-medium text-zinc-200">{t('form.result')}</div>
          <div role="radiogroup" aria-labelledby={`${formId}-result`} className="grid grid-cols-3 rounded-md border border-zinc-700 p-0.5">
            {inspectionResults.map((r) => (
              <button
                key={r}
                type="button"
                role="radio"
                aria-checked={result === r}
                onClick={() => { setResult(r) }}
                className={`focus-ring min-h-9 rounded px-2 py-1.5 text-xs ${result === r ? selectedClass[r] : 'text-zinc-400 hover:text-zinc-100'}`}
              >
                {t(`results.${r}`)}
              </button>
            ))}
          </div>
          {fe.result && <p role="alert" className="text-xs text-red-300">{t(fe.result, { ns: 'errors', defaultValue: fe.result })}</p>}
        </div>
        <fieldset className="space-y-2">
          <legend className="mb-1 text-sm font-medium text-zinc-200">{t('defects.title')}</legend>
          {fe.defects && <p role="alert" className="text-xs text-red-300">{t(fe.defects, { ns: 'errors', defaultValue: fe.defects })}</p>}
          {defects.map((d, i) => (
            <div key={d.key} className="flex items-start gap-2">
              <TextField
                label={t('defects.label', { n: i + 1 })}
                value={d.description}
                onChange={(v) => { setDefects((cur) => cur.map((x) => (x.key === d.key ? { ...x, description: v } : x))) }}
                maxLength={300}
                error={defectError(d)}
                className="flex-1"
              />
              <IconButton
                aria-label={t('defects.remove', { n: i + 1 })}
                title={t('defects.remove', { n: i + 1 })}
                onClick={() => { setDefects((cur) => cur.filter((x) => x.key !== d.key)) }}
                className="mt-6"
              >
                <X size={15} />
              </IconButton>
            </div>
          ))}
          {defects.length < 50 && (
            <Button onClick={addDefect}>
              <Plus size={15} />
              {t('defects.add')}
            </Button>
          )}
        </fieldset>
        {seesNotes && (
          <TextAreaField label={t('form.notes')} value={notes} onChange={setNotes} error={fe.notes} hint={markdownHint} rows={3} optional />
        )}
        <DateField label={t('form.nextDue')} value={nextDue} onChange={changeNextDue} error={fe.next_due_date} hint={t('form.nextDueHint')} optional />
      </form>
    </Dialog>
  )
}
