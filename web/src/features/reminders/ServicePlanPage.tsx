import { useMemo, useState } from 'react'
import { Link } from 'react-router'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { ArrowDown, ArrowLeft, ArrowUp, ClipboardList, Loader2, Plus, Sparkles, Trash2 } from 'lucide-react'
import { api } from '../../lib/api'
import { queryKeys } from '../../lib/queryKeys'
import { useFormat } from '../../lib/useFormat'
import { fieldErrors, useErrorText } from '../../lib/errors'
import { canOn } from '../../lib/permissions'
import { QUANTITY, QUANTITY_UNITS, type QuantityUnit } from '../../lib/units'
import type { PlanReminderResult, Reminder, ServiceCategory, ServiceItemParts, ServicePlanAutofill, ServicePlanItem } from '../../lib/types'
import { useSession } from '../../app/session'
import { Button, IconButton } from '../../components/Button'
import { FieldPair, SelectField, TextField } from '../../components/Field'
import { NumberField } from '../../components/NumberField'
import { Badge, Card, ErrorBanner, Loading, Notice, PageHeader } from '../../components/ui'
import { useVehicleContext } from '../vehicles/VehicleDetailLayout'
import { useSpecs } from '../vehicles/SpecSheet'
import { appliesTo, categoryLabel, useCategories } from '../service-log/hooks'
import { useCreateRemindersFromPlan, usePutServicePlan, useServicePlan } from './hooks'
import { intervalText } from './dueText'
import { PlanAutofillDialog, suggestionRows, type SuggestionRow } from './PlanAutofillDialog'
import { applyPlanBody, emptyRow, mergeSuggestions, planBody, planDiffers, rowOf, type PlanRow } from './servicePlan'
import { canFill, fillFromSpecs, specValues, type SpecValues } from './specFill'

/**
 * The vehicle's service plan (#28): the owner's manual intervals per service
 * category. New reminders start from it, and "Create reminders" adds the
 * missing ones in one step.
 */
export function ServicePlanPage() {
  const v = useVehicleContext()
  const { t } = useTranslation('reminders')
  const fmt = useFormat()
  const { user, instance } = useSession()
  const nf = user.number_format
  const unit = v.odometer_unit
  const meter = v.hour_meters[0]
  const largeUnit = QUANTITY_UNITS[user.volume_unit][0] ?? 'L'
  const canEdit = canOn(v, 'reminders.write')
  const errorText = useErrorText()
  const qc = useQueryClient()
  const plan = useServicePlan(v.id)
  const categories = useCategories(true)
  const save = usePutServicePlan(v.id)
  const create = useCreateRemindersFromPlan(v.id)
  // A failed spec query only hides the spec sheet fill.
  const specs = useSpecs(v.id)

  // Unsaved edits; without them the form shows the saved plan.
  const [edits, setEdits] = useState<PlanRow[] | null>(null)
  const savedRows = useMemo(() => plan.data?.items.map((it) => rowOf(it, unit, nf, largeUnit)) ?? null, [plan.data, unit, nf, largeUnit])
  const rows = edits ?? savedRows
  const dirty = edits !== null
  const [local, setLocal] = useState<Record<string, string>>({})
  const [adding, setAdding] = useState('')
  const [suggestions, setSuggestions] = useState<SuggestionRow[] | null>(null)
  const [applied, setApplied] = useState(false)

  const autofill = useMutation({
    mutationFn: () => api.post<ServicePlanAutofill>(`/vehicles/${String(v.id)}/autofill-service-plan`),
    onSuccess: ({ items }) => {
      const inPlan = planBody(rows ?? [], unit, nf).items
      const current = new Map(inPlan.map((it) => [it.service_category_id, { km: it.interval_km, months: it.interval_months, hours: it.interval_hours }]))
      setSuggestions(suggestionRows(items, current, inPlan.map((it) => it.service_category_id)))
    },
  })
  const applyToReminder = useMutation({
    mutationFn: async (item: ServicePlanItem) => {
      if (!item.reminder) return
      const { reminder } = await api.get<{ reminder: Reminder }>(`/reminders/${String(item.reminder.id)}`)
      await api.patch(`/reminders/${String(reminder.id)}`, applyPlanBody(reminder, item, meter?.id ?? null))
    },
    onSuccess: async () => {
      setApplied(true)
      await qc.invalidateQueries({ queryKey: queryKeys.reminders })
    },
  })

  if (plan.isPending || categories.isPending || rows === null) return <Loading />
  if (plan.isError) return <ErrorBanner message={errorText(plan.error)} onRetry={() => void plan.refetch()} />

  const catById = new Map((categories.data?.items ?? []).map((c) => [c.id, c]))
  const saved = new Map(plan.data.items.map((it) => [it.service_category_id, it]))
  const inRows = new Set(rows.map((r) => r.categoryId))
  const addable = (categories.data?.items ?? []).filter((c) => !c.archived && appliesTo(c, v.vehicle_type) && !inRows.has(String(c.id)))
  const fe = { ...fieldErrors(save.error), ...local }
  // The spec sheet values per row, null without a match (#130).
  const sheet = (r: PlanRow): SpecValues | null =>
    canEdit && specs.data ? specValues(catById.get(Number(r.categoryId))?.builtin_key ?? null, specs.data.specs, v.fuel_type) : null
  const sheetRows = rows.map(sheet)
  const anySheet = sheetRows.some((x) => x !== null)
  const anyFill = rows.some((r, i) => { const x = sheetRows[i]; return x ? canFill(r, x) : false })
  const sheetText = (r: PlanRow, x: SpecValues) => {
    const quantity = x.quantityMl === null ? '' : fmt.quantity(x.quantityMl, r.unit)
    return [x.specification, x.perLeg && quantity !== '' ? t('plan.specSheet.perLeg', { quantity }) : quantity, x.oemPart]
      .filter((s) => s !== '').join(' · ')
  }

  const change = (next: PlanRow[]) => {
    setEdits(next)
    setApplied(false)
    create.reset()
  }
  const edit = (i: number, patch: Partial<PlanRow>) => { change(rows.map((r, j) => (j === i ? { ...r, ...patch } : r))) }
  const fillRows = (only?: number) => {
    change(rows.map((r, j) => {
      const x = sheetRows[j]
      return x && (only === undefined || only === j) ? fillFromSpecs(r, x, nf) : r
    }))
  }
  const move = (i: number, delta: number) => {
    const next = [...rows]
    const a = next[i]
    const b = next[i + delta]
    if (!a || !b) return
    next[i] = b
    next[i + delta] = a
    change(next)
  }
  const submit = () => {
    const { items, errors } = planBody(rows, unit, nf)
    setLocal(errors)
    if (Object.keys(errors).length > 0) return
    save.mutate(items, { onSuccess: () => { setEdits(null) } })
  }
  const quantityOptions = (current: QuantityUnit) =>
    [...new Set([...QUANTITY_UNITS[user.volume_unit], current])].map((u) => ({ value: u, label: t(`common:units.${QUANTITY[u].label}`) }))
  const partsSummary = (p: ServiceItemParts) =>
    [
      p.brand,
      p.specification,
      p.quantity_ml === null ? '' : fmt.quantity(p.quantity_ml, p.quantity_unit ?? largeUnit),
      p.oem_part_number,
      p.aftermarket_part_number,
    ].filter((x) => x.trim() !== '').join(' · ')
  const interval = (it: { interval_km: number | null; interval_months: number | null; interval_hours: number | null; interval_days?: number | null }) =>
    intervalText({ ...it, interval_days: it.interval_days ?? null }, t, fmt, unit)

  return (
    <div className="space-y-4">
      <div>
        <Link to=".." relative="path" className="focus-ring mb-2 inline-flex items-center gap-1 text-sm text-zinc-400 hover:text-zinc-200">
          <ArrowLeft size={14} />
          {t('plan.back')}
        </Link>
        <PageHeader
          title={t('plan.title')}
          subtitle={t('plan.intro')}
          actions={canEdit && (
            <Button onClick={() => { autofill.mutate() }} disabled={!instance.spec_autofill || autofill.isPending}>
              {autofill.isPending ? <Loader2 aria-hidden size={15} className="animate-spin" /> : <Sparkles aria-hidden size={15} />}
              {autofill.isPending ? t('plan.autofill.running') : t('plan.autofill.button')}
            </Button>
          )}
        />
        {canEdit && !instance.spec_autofill && <p className="-mt-4 mb-2 text-xs text-zinc-400">{t('plan.autofill.unavailable')}</p>}
      </div>
      {!canEdit && <Notice>{t('plan.readOnly')}</Notice>}
      {autofill.isError && <ErrorBanner message={errorText(autofill.error)} />}
      {save.isError && Object.keys(fieldErrors(save.error)).length === 0 && <ErrorBanner message={errorText(save.error)} />}
      {applyToReminder.isError && <ErrorBanner message={errorText(applyToReminder.error)} />}
      {applied && <Notice tone="emerald">{t('plan.reminder.applied')}</Notice>}

      <Card>
        {rows.length === 0 && <p className="text-sm text-zinc-400">{t('plan.empty')}</p>}
        <ul className="divide-y divide-zinc-800">
          {rows.map((r, i) => {
            const c = catById.get(Number(r.categoryId))
            const item = saved.get(Number(r.categoryId))
            const name = categoryLabel(c, t)
            const err = (field: string) => fe[`items.${String(i)}.${field}`]
            const fromSheet = sheetRows[i] ?? null
            return (
              <li key={r.key} className="space-y-3 py-4 first:pt-0 last:pb-0">
                <div className="flex flex-wrap items-center gap-2">
                  <span className="font-medium text-zinc-100">{name}</span>
                  {c?.archived && <Badge tone="amber">{t('plan.archived')}</Badge>}
                  {c && !c.archived && !appliesTo(c, v.vehicle_type) && <Badge tone="amber">{t('plan.notForType')}</Badge>}
                  {err('service_category_id') && <span role="alert" className="text-xs text-red-400">{t(err('service_category_id') ?? '', { ns: 'errors' })}</span>}
                  {canEdit && (
                    <span className="ml-auto flex gap-0.5">
                      <IconButton aria-label={t('common:actions.moveUp')} disabled={i === 0} onClick={() => { move(i, -1) }}><ArrowUp size={15} /></IconButton>
                      <IconButton aria-label={t('common:actions.moveDown')} disabled={i === rows.length - 1} onClick={() => { move(i, 1) }}><ArrowDown size={15} /></IconButton>
                      <IconButton aria-label={t('plan.remove', { name })} onClick={() => { change(rows.filter((_, j) => j !== i)) }}><Trash2 size={15} /></IconButton>
                    </span>
                  )}
                </div>
                {canEdit ? (
                  <div className="form-grid grid grid-cols-1 gap-3 sm:grid-cols-4">
                    {v.has_odometer && (
                      <NumberField label={t('plan.fields.distance')} unit={t(`common:units.${unit}`)} decimal={false} optional
                        value={r.km} onChange={(x) => { edit(i, { km: x }) }} error={err('interval_km')} />
                    )}
                    <NumberField label={t('plan.fields.months')} unit={t('fields.months')} decimal={false} optional
                      value={r.months} onChange={(x) => { edit(i, { months: x }) }} error={err('interval_months')} />
                    {meter && (
                      <NumberField label={t('plan.fields.hours')} unit={t('common:units.h')} decimal={false} optional
                        value={r.hours} onChange={(x) => { edit(i, { hours: x }) }} error={err('interval_hours')} />
                    )}
                    <TextField label={t('plan.fields.note')} placeholder={t('plan.fields.notePlaceholder')} maxLength={200} optional
                      className={v.has_odometer && meter ? '' : 'sm:col-span-2'} value={r.note} onChange={(x) => { edit(i, { note: x }) }} error={err('note')} />
                  </div>
                ) : item && (
                  <p className="text-sm text-zinc-300">{interval(item)}{item.note && <span className="text-zinc-400"> · {item.note}</span>}</p>
                )}
                {canEdit ? (
                  <div className="space-y-2">
                    <div>
                      <h3 className="text-sm font-medium text-zinc-200">{t('plan.parts.title')}</h3>
                      <p className="text-xs text-zinc-400">{t('plan.parts.hint')}</p>
                      {fromSheet && (
                        <div className="mt-2 flex flex-wrap items-center gap-3">
                          <p className="text-xs text-zinc-300">{t('plan.specSheet.values', { values: sheetText(r, fromSheet) })}</p>
                          <Button size="sm" disabled={!canFill(r, fromSheet)} onClick={() => { fillRows(i) }}>
                            <ClipboardList aria-hidden size={14} />
                            {t('plan.specSheet.fill')}
                          </Button>
                        </div>
                      )}
                    </div>
                    <div className="form-grid grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-4">
                      <TextField label={t('service:fields.brand')} maxLength={120} optional
                        value={r.brand} onChange={(x) => { edit(i, { brand: x }) }} error={err('parts.brand')} />
                      <TextField label={t('service:fields.specification')} maxLength={120} optional
                        value={r.specification} onChange={(x) => { edit(i, { specification: x }) }} error={err('parts.specification')} />
                      <FieldPair>
                        <NumberField label={t('service:fields.quantity')} className="flex-1" optional
                          value={r.quantity} onChange={(x) => { edit(i, { quantity: x }) }} error={err('parts.quantity_ml')} />
                        <SelectField label={t('service:fields.unit')} className="w-20"
                          value={r.unit} options={quantityOptions(r.unit)} error={err('parts.quantity_unit')}
                          onChange={(x) => { edit(i, { unit: x as QuantityUnit, quantityBase: { text: '', value: null } }) }} />
                      </FieldPair>
                      <TextField label={t('service:fields.oemPart')} maxLength={64} optional
                        value={r.oemPart} onChange={(x) => { edit(i, { oemPart: x }) }} error={err('parts.oem_part_number')} />
                      <TextField label={t('service:fields.aftermarketPart')} maxLength={64} optional
                        value={r.aftermarketPart} onChange={(x) => { edit(i, { aftermarketPart: x }) }} error={err('parts.aftermarket_part_number')} />
                    </div>
                  </div>
                ) : item?.parts && (
                  <p className="text-sm text-zinc-300"><span className="text-zinc-400">{t('plan.parts.title')}:</span> {partsSummary(item.parts)}</p>
                )}
                {item && !dirty && <ReminderStatus item={item} interval={interval} canEdit={canEdit}
                  busy={applyToReminder.isPending} onApply={() => { applyToReminder.mutate(item) }} />}
              </li>
            )
          })}
        </ul>
      </Card>

      {canEdit && (
        <div className="flex flex-wrap items-end gap-3">
          <SelectField
            label={t('plan.addCategory')}
            value={adding}
            onChange={setAdding}
            className="min-w-64 flex-1 sm:flex-none"
            options={[{ value: '', label: '—' }, ...addable.map((c: ServiceCategory) => ({ value: String(c.id), label: categoryLabel(c, t) }))]}
          />
          <Button disabled={adding === ''} onClick={() => { change([...rows, emptyRow(adding, largeUnit)]); setAdding('') }}>
            <Plus size={15} />
            {t('plan.add')}
          </Button>
          {anySheet && (
            <Button disabled={!anyFill} onClick={() => { fillRows() }}>
              <ClipboardList aria-hidden size={15} />
              {t('plan.specSheet.fillAll')}
            </Button>
          )}
          <span className="flex-1" />
          <Button variant="primary" onClick={submit} disabled={save.isPending || !dirty}>
            {t('plan.save')}
          </Button>
        </div>
      )}

      {canEdit && plan.data.items.length > 0 && (
        <Card title={t('plan.create.button')}>
          <div className="space-y-3">
            <p className="text-sm text-zinc-400">{dirty ? t('plan.unsaved') : t('plan.create.hint')}</p>
            <Button onClick={() => { create.mutate(undefined) }} disabled={dirty || create.isPending}>
              {create.isPending && <Loader2 aria-hidden size={15} className="animate-spin" />}
              {t('plan.create.button')}
            </Button>
            {create.isError && <ErrorBanner message={errorText(create.error)} />}
            {create.data && <CreateResult result={create.data} categories={catById} />}
          </div>
        </Card>
      )}

      {suggestions && (
        <PlanAutofillDialog
          rows={suggestions}
          categories={catById}
          unit={unit}
          onApply={(picks) => { change(mergeSuggestions(rows, picks, { unit, nf, hasOdometer: v.has_odometer, hasMeter: meter !== undefined, quantityUnit: largeUnit })) }}
          onClose={() => { setSuggestions(null) }}
        />
      )}
    </div>
  )
}

/** Whether the vehicle has a reminder for the item, and whether it follows the plan. */
function ReminderStatus({ item, interval, canEdit, busy, onApply }: {
  item: ServicePlanItem
  interval: (it: { interval_km: number | null; interval_months: number | null; interval_hours: number | null; interval_days?: number | null }) => string
  canEdit: boolean
  busy: boolean
  onApply: () => void
}) {
  const { t } = useTranslation('reminders')
  const r = item.reminder
  if (!r) return <p className="text-xs text-zinc-400">{t('plan.reminder.none')}</p>
  const paused = r.paused ? ` (${t('plan.reminder.paused')})` : ''
  if (!planDiffers(item, r)) return <p className="text-xs text-emerald-300">{t('plan.reminder.matches')}{paused}</p>
  return (
    <div className="flex flex-wrap items-center gap-3">
      <p className="text-xs text-amber-300">{t('plan.reminder.differs', { interval: interval(r) })}{paused}</p>
      {canEdit && <Button size="sm" onClick={onApply} disabled={busy}>{t('plan.reminder.apply')}</Button>}
    </div>
  )
}

function CreateResult({ result, categories }: { result: PlanReminderResult; categories: Map<number, ServiceCategory> }) {
  const { t } = useTranslation('reminders')
  const reason = (s: PlanReminderResult['skipped'][number]) => {
    if (s.reason === 'exists') return t(s.paused ? 'plan.reasons.existsPaused' : 'plan.reasons.exists')
    const known = ['category_unavailable', 'no_odometer', 'no_hour_meter']
    return t(known.includes(s.reason) ? `plan.reasons.${s.reason}` : 'plan.reasons.other')
  }
  return (
    <Notice tone={result.created.length > 0 ? 'emerald' : 'amber'}>
      <p>{result.created.length > 0 ? t('plan.create.created', { count: result.created.length }) : t('plan.create.none')}</p>
      {result.skipped.length > 0 && (
        <>
          <p className="mt-1">{t('plan.create.skipped')}</p>
          <ul className="list-disc pl-5">
            {result.skipped.map((s) => <li key={s.service_category_id}>{categoryLabel(categories.get(s.service_category_id), t)}: {reason(s)}</li>)}
          </ul>
        </>
      )}
    </Notice>
  )
}
