import { useState, type SubmitEvent } from 'react'
import { useNavigate, useParams, useSearchParams } from 'react-router'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { ClipboardList, History, Plus, Trash2 } from 'lucide-react'
import { api } from '../../lib/api'
import { queryKeys } from '../../lib/queryKeys'
import { distanceField, hoursToInput, metricField, type MetricField, parseHours, parseMoneyToCents, readDistance, readMetricField, toInputValue } from '../../lib/format'
import { QUANTITY, QUANTITY_UNITS, type QuantityUnit } from '../../lib/units'
import { fieldErrors, useErrorText } from '../../lib/errors'
import { canOn, useCan } from '../../lib/permissions'
import { vehicleName, type CostType, type ServiceCategory, type ServiceItemAxle, type ServiceItemDefaults, type ServiceItemLast, type ServiceLog } from '../../lib/types'
import { useFormat } from '../../lib/useFormat'
import { useSession } from '../../app/session'
import { Button, IconButton } from '../../components/Button'
import { FieldPair, SelectField, TextAreaField, TextField } from '../../components/Field'
import { DateField } from '../../components/DateField'
import { NumberField } from '../../components/NumberField'
import { Card, ErrorBanner, Loading, PageHeader } from '../../components/ui'
import { PendingAttachments, usePendingAttachments } from '../../components/PendingAttachments'
import { invalidateOdometerDependents, useOdometerUnit, useVehicles } from '../vehicles/hooks'
import { appliesTo, categoryLabel, useCategories, useServiceItemDefaults } from './hooks'
import { axleAllowed, fillEmpty, filledAnything, hasFill, isAxleCategory, lastForItem, padsCoverAxle, sameGroup, undoFill, type ItemDraft } from './itemDefaults'
import { SpecHint } from './SpecHint'
import { useMarkdownHint } from '../../components/RichText'

let nextKey = 1
function emptyItem(unit: QuantityUnit): ItemDraft {
  return { key: nextKey++, categoryId: '', name: '', brand: '', specification: '', quantity: '', unit, initialQuantity: { text: '', value: null }, oemPart: '', aftermarketPart: '', cost: '', costType: '', axle: '' }
}

export function ServiceLogFormPage() {
  const { id } = useParams()
  const errorText = useErrorText()
  const log = useQuery({
    queryKey: queryKeys.serviceLog(Number(id)),
    queryFn: () => api.get<{ service_log: ServiceLog }>(`/service-logs/${id ?? ''}`).then((r) => r.service_log),
    enabled: id !== undefined,
  })
  // Odometer and quantities are converted to the vehicle's units on load.
  const vehicles = useVehicles('all')
  if (vehicles.isPending) return <Loading />
  if (id === undefined) return <ServiceLogForm />
  if (log.isPending) return <Loading />
  if (log.isError) return <ErrorBanner message={errorText(log.error)} />
  return <ServiceLogForm log={log.data} />
}

function ServiceLogForm({ log }: { log?: ServiceLog }) {
  const { t } = useTranslation('service')
  const markdownHint = useMarkdownHint()
  const { user } = useSession()
  const nf = user.number_format
  const seesCosts = useCan('costs.view')
  const seesNotes = useCan('notes.view')
  const navigate = useNavigate()
  const [params] = useSearchParams()
  const qc = useQueryClient()
  const errorText = useErrorText()
  const vehicles = useVehicles('false')
  const categories = useCategories(log !== undefined)
  const odometerUnit = useOdometerUnit()
  const fmt = useFormat()
  const largeUnit = QUANTITY_UNITS[user.volume_unit][0] ?? 'L'

  const [vehicleId, setVehicleId] = useState(String(log?.vehicle_id ?? params.get('vehicle') ?? ''))
  const [date, setDate] = useState(log?.service_date ?? new Date().toISOString().slice(0, 10))
  const unit = vehicleId ? odometerUnit(Number(vehicleId)) : user.distance_unit
  const [initialOdometer] = useState(() => distanceField(log?.odometer_recorded === false ? null : log?.odometer_km, unit, nf))
  const [odometer, setOdometer] = useState(initialOdometer.text)
  // Vehicles without an odometer log hours instead; a meter next to the odometer is optional.
  const vehicle = vehicles.data?.items.find((v) => String(v.id) === vehicleId)
  const hasOdometer = vehicle?.has_odometer ?? true
  const meter = vehicle?.hour_meters[0]
  // What each category's item used last time on this vehicle, for "Same as last time".
  const defaults = useServiceItemDefaults(Number(vehicleId) || undefined, log?.id, vehicle !== undefined && canOn(vehicle, 'service_logs.write'))
  const defaultsByCategory = new Map<number, ServiceItemDefaults>(defaults.data?.map((d) => [d.service_category_id, d]))
  // The plan's parts per category, filled in when an item's category is chosen.
  const planByCategory = new Map(defaults.data?.flatMap((d) => (d.plan ? [[d.service_category_id, d.plan] as const] : [])))
  const [hours, setHours] = useState(() => hoursToInput(log?.meter_readings.find((r) => r.hour_meter_id === meter?.id)?.hours ?? log?.meter_readings[0]?.hours, nf))
  const [notes, setNotes] = useState(log?.notes ?? '')
  const [extraCost, setExtraCost] = useState(log && log.extra_cost_cents > 0 ? toInputValue(log.extra_cost_cents / 100, nf, 2) : '')
  const [extraLabel, setExtraLabel] = useState(log?.extra_cost_label ?? '')
  const [items, setItems] = useState<ItemDraft[]>(() =>
    log
      ? log.items.map((it) => ({
          key: nextKey++,
          id: it.id,
          categoryId: String(it.category_id),
          name: it.name,
          brand: it.brand,
          specification: it.specification,
          ...((q: MetricField) => ({ quantity: q.text, initialQuantity: q }))(metricField(it.quantity_ml, QUANTITY[it.quantity_unit ?? largeUnit], nf)),
          unit: it.quantity_unit ?? largeUnit,
          oemPart: it.oem_part_number,
          aftermarketPart: it.aftermarket_part_number,
          cost: it.cost_cents === null ? '' : toInputValue(it.cost_cents / 100, nf, 2),
          costType: it.cost_type,
          axle: it.axle ?? '',
        }))
      : [emptyItem(largeUnit)],
  )
  const [local, setLocal] = useState<Record<string, string>>({})
  // A new entry takes files right away; they are uploaded once it is saved.
  const pending = usePendingAttachments()
  const takesFiles = log === undefined && pending.enabled

  const save = useMutation({
    mutationFn: async (body: Record<string, unknown>) => {
      type Saved = { service_log: ServiceLog; warnings?: string[] }
      const res = log ? await api.put<Saved>(`/service-logs/${log.id}`, body) : await api.post<Saved>('/service-logs', body)
      const failedUploads = takesFiles ? await pending.upload(`/service-logs/${res.service_log.id}/attachments`) : []
      return { ...res, failedUploads }
    },
    onSuccess: async (res) => {
      await Promise.all([invalidateOdometerDependents(qc), qc.invalidateQueries({ queryKey: queryKeys.serviceLogs })])
      void navigate(`/service/${res.service_log.id}`, { state: { warnings: res.warnings ?? [], failedUploads: res.failedUploads } })
    },
  })
  const fe = { ...fieldErrors(save.error), ...local }

  const catById = new Map(categories.data?.items.map((c) => [c.id, c]))
  const update = (key: number, patch: Partial<ItemDraft>) => {
    setItems((prev) => prev.map((it) => (it.key === key ? { ...it, ...patch } : it)))
  }
  const fillFromLast = (key: number, last: ServiceItemLast) => {
    setItems((prev) => prev.map((it) => (it.key === key ? fillEmpty(it, last, nf).draft : it)))
  }
  const defaultAxleForCategory = (prev: ItemDraft[], cur: ItemDraft, categoryId: string): ServiceItemAxle | '' => {
    if (!isAxleCategory(catById.get(Number(categoryId)))) return ''
    const siblings = prev.filter((x) => x.key !== cur.key && sameGroup(x, { categoryId, name: cur.name }))
    const hasFront = siblings.some((s) => s.axle === 'front')
    const hasRear = siblings.some((s) => s.axle === 'rear')
    if (hasFront && !hasRear) return 'rear'
    if (hasRear && !hasFront) return 'front'
    return 'both'
  }
  // Choosing a category fills its plan parts into the empty fields; a note
  // about an earlier fill no longer applies, but its values stay. The plan
  // describes one item per category, so a second item of a category without
  // axles gets nothing from it.
  const withCategory = (it: ItemDraft, categoryId: string, axle: ServiceItemAxle | '', others: ItemDraft[]): ItemDraft => {
    const plan = planByCategory.get(Number(categoryId))
    const next: ItemDraft = { ...it, categoryId, axle, planFill: undefined, companionOf: undefined }
    if (!hasFill(plan)) return next
    if (!isAxleCategory(catById.get(Number(categoryId))) && others.some((x) => x.key !== it.key && x.categoryId === categoryId)) return next
    const { draft, filled } = fillEmpty(next, plan, nf)
    return filledAnything(filled) ? { ...draft, planFill: filled } : next
  }
  // New brake rotors usually come with new pads (issue #211): choosing rotors
  // adds a pads item for the same axle unless the entry already has pads there.
  const padsCategory = categories.data?.items.find((c) => c.builtin_key === 'brake_pads' && !c.archived && appliesTo(c, vehicle?.vehicle_type))
  const chooseCategory = (key: number, categoryId: string) => {
    setItems((prev) => {
      const next = prev.map((it) => {
        if (it.key === key) return withCategory(it, categoryId, defaultAxleForCategory(prev, it, categoryId), prev)
        // A pads item added for this one no longer follows it.
        return it.companionOf === key ? { ...it, companionOf: undefined } : it
      })
      const idx = next.findIndex((x) => x.key === key)
      const rotor = next[idx]
      if (!rotor || !padsCategory || catById.get(Number(categoryId))?.builtin_key !== 'brake_rotors') return next
      const padsId = String(padsCategory.id)
      if (padsCoverAxle(next.filter((x) => x.categoryId === padsId), rotor.axle)) return next
      const pads: ItemDraft = { ...withCategory(emptyItem(largeUnit), padsId, rotor.axle, next), companionOf: key }
      return [...next.slice(0, idx + 1), pads, ...next.slice(idx + 1)]
    })
  }
  // A pads item added for a rotor item follows its axle while that is allowed;
  // changing the pads' own axle ends the link.
  const chooseAxle = (key: number, axle: ServiceItemAxle | '') => {
    setItems((prev) => prev.map((it) => {
      if (it.key === key) return { ...it, axle, companionOf: undefined }
      if (it.companionOf !== key) return it
      const siblings = prev.filter((x) => x.key !== it.key && sameGroup(x, it))
      return axleAllowed(siblings, axle) ? { ...it, axle } : { ...it, companionOf: undefined }
    }))
  }
  const splitAxle = (key: number) => {
    setItems((prev) => {
      const split = (cur: ItemDraft): [ItemDraft, ItemDraft] => [
        { ...cur, axle: 'front' },
        { ...emptyItem(largeUnit), categoryId: cur.categoryId, name: cur.name, axle: 'rear' },
      ]
      const cur = prev.find((x) => x.key === key)
      if (!cur) return prev
      const [front, rear] = split(cur)
      return prev.flatMap((it): ItemDraft[] => {
        if (it.key === key) return [front, rear]
        // The linked pads split with the rotors; each half follows its rotor half.
        if (it.companionOf === key && it.axle === 'both') {
          const [padsFront, padsRear] = split(it)
          return [padsFront, { ...padsRear, companionOf: rear.key }]
        }
        return [it]
      })
    })
  }
  const removeItem = (key: number) => {
    setItems((prev) => prev.filter((x) => x.key !== key).map((x) => (x.companionOf === key ? { ...x, companionOf: undefined } : x)))
  }
  const undoPlanFill = (key: number) => {
    setItems((prev) => prev.map((it) => (it.key === key && it.planFill ? { ...undoFill(it, it.planFill), planFill: undefined } : it)))
  }
  const lastPreview = (last: ServiceItemLast) =>
    [
      fmt.date(last.service_date),
      last.name.trim(),
      last.brand.trim(),
      last.quantity_ml === null ? '' : fmt.quantity(last.quantity_ml, last.quantity_unit ?? largeUnit),
    ].filter((s) => s !== '').join(' · ')

  const submit = (e: SubmitEvent) => {
    e.preventDefault()
    const errs: Record<string, string> = {}
    const km = hasOdometer ? readDistance(odometer, initialOdometer, unit, nf) : null
    if (hasOdometer && km === null) errs.odometer_km = 'validation.number'
    const h = meter ? parseHours(hours, nf) : null
    if (h === undefined || (!hasOdometer && h === null)) errs.meter_readings = 'validation.number'
    if (!vehicleId) errs.vehicle_id = 'validation.required'
    let extraCents = 0
    if (extraCost.trim() !== '') {
      const c = parseMoneyToCents(extraCost, nf)
      if (c === null) errs.extra_cost_cents = 'validation.number'
      else extraCents = c
    }
    const bodyItems = items.map((it, i) => {
      const p = `items.${i}.`
      if (!it.categoryId) errs[`${p}category_id`] = 'validation.required'
      let quantityMl: number | null = null
      if (it.quantity.trim() !== '') {
        const q = readMetricField(it.quantity, it.initialQuantity, QUANTITY[it.unit], nf, true)
        if (q === null || q === undefined || q <= 0) errs[`${p}quantity_ml`] = 'validation.positive'
        else quantityMl = q
      }
      let costCents: number | null = null
      if (it.cost.trim() !== '') {
        costCents = parseMoneyToCents(it.cost, nf)
        if (costCents === null) errs[`${p}cost_cents`] = 'validation.number'
      }
      const cat = catById.get(Number(it.categoryId))
      // Items of one category need different names; only a front and a rear item may share one.
      const axle = isAxleCategory(cat) ? it.axle : ''
      if (it.categoryId && !axleAllowed(items.slice(0, i).filter((x) => sameGroup(x, it)), axle)) errs[`${p}name`] = 'service:items.nameTaken'
      return {
        ...(it.id !== undefined ? { id: it.id } : {}),
        category_id: Number(it.categoryId),
        name: it.name.trim(),
        brand: it.brand,
        specification: it.specification,
        quantity_ml: quantityMl,
        quantity_unit: quantityMl === null ? '' : it.unit,
        oem_part_number: it.oemPart,
        aftermarket_part_number: it.aftermarketPart,
        cost_cents: costCents,
        cost_type: it.costType,
        axle: isAxleCategory(cat) && it.axle ? it.axle : null,
      }
    })
    setLocal(errs)
    if (Object.keys(errs).length > 0) return
    save.mutate({
      vehicle_id: Number(vehicleId), service_date: date, notes,
      ...(hasOdometer ? { odometer_km: km } : {}),
      meter_readings: meter && h != null ? [{ hour_meter_id: meter.id, hours: h }] : [],
      extra_cost_cents: extraCents, extra_cost_label: extraLabel, items: bodyItems,
    })
  }

  // A category may be chosen for several items; their names tell them apart.
  const categoryOptions = (current: string) => [
    { value: '', label: '—' },
    ...(categories.data?.items ?? [])
      // The category already chosen stays, even when it no longer applies.
      .filter((c) => String(c.id) === current || (!c.archived && appliesTo(c, vehicle?.vehicle_type)))
      .map((c) => ({ value: String(c.id), label: categoryLabel(c, t) })),
  ]
  const axleOptions = (current: ServiceItemAxle | '', siblings: ItemDraft[]) => [
    ...(current === '' ? [{ value: '', label: '—', disabled: siblings.length > 0 }] : []),
    { value: 'both', label: t('axle.both'), disabled: siblings.length > 0 },
    { value: 'front', label: t('axle.front'), disabled: siblings.some((s) => s.axle === 'front' || s.axle === 'both') },
    { value: 'rear', label: t('axle.rear'), disabled: siblings.some((s) => s.axle === 'rear' || s.axle === 'both') },
  ]
  const costTypeDefault = (c: ServiceCategory | undefined): CostType => (c?.is_fluid ? 'fluids' : 'parts')
  const generalError = save.isError && Object.keys(fieldErrors(save.error)).length === 0 ? errorText(save.error) : undefined
  const quantityOptions = (current: QuantityUnit) =>
    [...new Set([...QUANTITY_UNITS[user.volume_unit], current])].map((u) => ({ value: u, label: t(`common:units.${QUANTITY[u].label}`) }))

  return (
    <div className="max-w-4xl">
      <PageHeader title={log ? t('edit') : t('add')} />
      <form onSubmit={submit} className="space-y-6" noValidate>
        {generalError && <ErrorBanner message={generalError} />}
        <Card>
          <div className="form-grid grid grid-cols-1 gap-4 sm:grid-cols-3">
            <SelectField
              label={t('fields.vehicle')}
              value={vehicleId}
              onChange={setVehicleId}
              error={fe.vehicle_id}
              options={[{ value: '', label: '—' }, ...(vehicles.data?.items ?? []).filter((v) => canOn(v, 'service_logs.write') || String(v.id) === vehicleId).map((v) => ({ value: String(v.id), label: vehicleName(v) }))]}
            />
            <DateField label={t('fields.date')} value={date} onChange={setDate} error={fe.service_date} />
            {hasOdometer && <NumberField label={t('fields.odometer')} unit={t(`common:units.${unit}`)} decimal={false} value={odometer} onChange={setOdometer} error={fe.odometer_km} />}
            {meter && <NumberField label={meter.name} unit={t('common:units.h')} value={hours} onChange={setHours} error={fe.meter_readings} optional={hasOdometer} />}
          </div>
        </Card>

        <Card
          title={t('items.title')}
          actions={
            <Button size="sm" onClick={() => { setItems((prev) => [...prev, emptyItem(largeUnit)]) }}>
              <Plus size={15} />
              {t('items.add')}
            </Button>
          }
        >
          <div className="space-y-4">
            {items.map((it, i) => {
              const p = `items.${i}.`
              const cat = catById.get(Number(it.categoryId))
              const axleEnabled = isAxleCategory(cat)
              const siblings = it.categoryId ? items.filter((x) => x.key !== it.key && sameGroup(x, it)) : []
              const canSplit = axleEnabled && it.axle === 'both' && siblings.length === 0
              const last = lastForItem(defaultsByCategory.get(Number(it.categoryId)), cat, it.axle, it.name)
              return (
                <fieldset key={it.key} className="space-y-3 rounded-md border border-zinc-800 bg-zinc-950 p-3">
                  <div className="flex flex-wrap items-start gap-2">
                    <SelectField
                      label={t('fields.category')}
                      value={it.categoryId}
                      onChange={(v) => { chooseCategory(it.key, v) }}
                      options={categoryOptions(it.categoryId)}
                      error={fe[`${p}category_id`]}
                      className="min-w-44 flex-1"
                    />
                    <TextField
                      label={t('fields.itemName')}
                      value={it.name}
                      onChange={(v) => { update(it.key, { name: v }) }}
                      placeholder={t('fields.itemNamePlaceholder')}
                      maxLength={120}
                      error={fe[`${p}name`]}
                      className="min-w-40 flex-1"
                      optional
                    />
                    {axleEnabled && (
                      <SelectField
                        label={t('axle.label')}
                        value={it.axle}
                        onChange={(v) => { chooseAxle(it.key, v as ServiceItemAxle | '') }}
                        options={axleOptions(it.axle, siblings)}
                        error={fe[`${p}axle`]}
                        className="w-40 sm:w-44"
                      />
                    )}
                    <IconButton aria-label={t('items.remove')} className="mt-7" disabled={items.length === 1} onClick={() => { removeItem(it.key) }}>
                      <Trash2 size={15} />
                    </IconButton>
                  </div>
                  {it.planFill && (
                    <div className="flex flex-wrap items-center gap-2 text-xs text-zinc-400">
                      <ClipboardList size={14} aria-hidden />
                      <span>{t('items.fromPlan')}</span>
                      <Button size="sm" variant="ghost" className="h-6 px-1.5 text-xs" onClick={() => { undoPlanFill(it.key) }}>
                        {t('items.undoFill')}
                      </Button>
                    </div>
                  )}
                  {vehicleId && <SpecHint vehicleId={Number(vehicleId)} category={cat} />}
                  {(canSplit || last) && (
                    <div className="flex flex-wrap items-center gap-2">
                      {canSplit && (
                        <Button size="sm" onClick={() => { splitAxle(it.key) }}>
                          {t('axle.split')}
                        </Button>
                      )}
                      {last && (
                        <Button size="sm" className="max-w-full" onClick={() => { fillFromLast(it.key, last) }}>
                          <History size={15} aria-hidden />
                          {t('items.sameAsLast')}
                          <span className="truncate font-normal text-zinc-400">{lastPreview(last)}</span>
                        </Button>
                      )}
                    </div>
                  )}
                  <div className="form-grid grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-4">
                    <TextField label={t('fields.brand')} value={it.brand} onChange={(v) => { update(it.key, { brand: v }) }} error={fe[`${p}brand`]} optional />
                    <TextField label={t('fields.specification')} value={it.specification} onChange={(v) => { update(it.key, { specification: v }) }} error={fe[`${p}specification`]} optional />
                    <FieldPair>
                      <NumberField label={t('fields.quantity')} value={it.quantity} onChange={(v) => { update(it.key, { quantity: v }) }} error={fe[`${p}quantity_ml`]} className="flex-1" optional />
                      <SelectField
                        label={t('fields.unit')}
                        value={it.unit}
                        onChange={(v) => { update(it.key, { unit: v as QuantityUnit, initialQuantity: { text: '', value: null } }) }}
                        options={quantityOptions(it.unit)}
                        className="w-20"
                      />
                    </FieldPair>
                    {seesCosts && <NumberField label={t('fields.cost')} value={it.cost} onChange={(v) => { update(it.key, { cost: v }) }} error={fe[`${p}cost_cents`]} optional />}
                    <TextField label={t('fields.oemPart')} value={it.oemPart} onChange={(v) => { update(it.key, { oemPart: v }) }} error={fe[`${p}oem_part_number`]} optional />
                    <TextField label={t('fields.aftermarketPart')} value={it.aftermarketPart} onChange={(v) => { update(it.key, { aftermarketPart: v }) }} error={fe[`${p}aftermarket_part_number`]} optional />
                    {seesCosts && <SelectField
                      label={t('fields.costType')}
                      value={it.costType || costTypeDefault(cat)}
                      onChange={(v) => { update(it.key, { costType: v as CostType }) }}
                      options={[{ value: 'parts', label: t('costTypes.parts') }, { value: 'fluids', label: t('costTypes.fluids') }]}
                    />}
                  </div>
                </fieldset>
              )
            })}
          </div>
        </Card>

        {(seesCosts || seesNotes) && <Card>
          <div className="form-grid grid grid-cols-1 gap-4 sm:grid-cols-2">
            {seesCosts && <>
            <NumberField label={t('fields.extraCost')} value={extraCost} onChange={setExtraCost} error={fe.extra_cost_cents} optional />
            <TextField label={t('fields.extraCostLabel')} value={extraLabel} onChange={setExtraLabel} hint={t('fields.extraCostHint')} error={fe.extra_cost_label} optional />
            </>}
            {seesNotes && <TextAreaField label={t('fields.notes')} value={notes} onChange={setNotes} error={fe.notes} hint={markdownHint} className="sm:col-span-2" optional />}
          </div>
        </Card>}

        {takesFiles && <PendingAttachments pending={pending} />}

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
