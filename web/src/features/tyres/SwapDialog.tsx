import { useId, useState, type SubmitEvent } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { api } from '../../lib/api'
import { queryKeys } from '../../lib/queryKeys'
import { distanceField, hoursToInput, parseHours, readDistance } from '../../lib/format'
import { fieldErrors, useErrorText } from '../../lib/errors'
import { useCan } from '../../lib/permissions'
import { useFormat } from '../../lib/useFormat'
import type { ListResponse, ServiceLog, TyreAxle, TyreSet, TyreSwap, Vehicle } from '../../lib/types'
import { useSession } from '../../app/session'
import { Button } from '../../components/Button'
import { DateField } from '../../components/DateField'
import { Dialog } from '../../components/Dialog'
import { SelectField, TextAreaField } from '../../components/Field'
import { NumberField } from '../../components/NumberField'
import { ErrorBanner } from '../../components/ui'
import { categoryLabel, useCategories } from '../service-log/hooks'
import { useMarkdownHint } from '../../components/RichText'

/** How many of the vehicle's service entries the link picker offers (the list endpoint's maximum). */
const SERVICE_LOG_LIMIT = 200

const AXLES: readonly TyreAxle[] = ['all', 'front', 'rear']

/** Whether a set mounted on `mounted` occupies `axle` (front or rear); all occupies both. */
function onAxle(mounted: TyreAxle | null, axle: 'front' | 'rear'): boolean {
  return mounted === 'all' || mounted === axle
}

export interface SwapDialogProps {
  open: boolean
  onClose: () => void
  vehicle: Vehicle
  sets?: TyreSet[]
  swap?: TyreSwap
  initialMountedSetId?: number | null
  initialUnmountedSetId?: number | null
}

/** Modal to record a mount, swap, or unmount event, or edit an existing swap. */
export function SwapDialog(props: SwapDialogProps) {
  const key = `${String(props.open)}:${String(props.swap?.id ?? 'new')}:${String(props.initialMountedSetId ?? '')}:${String(props.initialUnmountedSetId ?? '')}`
  return <SwapDialogInner key={key} {...props} />
}

function SwapDialogInner({ open, onClose, vehicle, sets: propSets, swap, initialMountedSetId, initialUnmountedSetId }: SwapDialogProps) {
  const { t } = useTranslation('tyres')
  const markdownHint = useMarkdownHint()
  const { user } = useSession()
  const nf = user.number_format
  const qc = useQueryClient()
  const errorText = useErrorText()
  const seesNotes = useCan('notes.view')
  // The swap only points at the service entry that holds the fitting cost and invoice.
  const seesServiceLogs = useCan('service_logs.view')
  const fmt = useFormat()
  const formId = useId()
  const unit = vehicle.odometer_unit
  const meter = vehicle.hour_meters[0]

  const setsQuery = useQuery({
    queryKey: queryKeys.tyreSets(vehicle.id),
    queryFn: () => api.get<{ items: TyreSet[] }>(`/vehicles/${vehicle.id}/tyre-sets`).then((r) => r.items),
    enabled: open && !propSets,
  })
  const sets = propSets ?? setsQuery.data ?? []
  // Only a new swap needs the history: the server fills in the mounted set as unmounted.
  const swapsQuery = useQuery({
    queryKey: queryKeys.tyreSwaps(vehicle.id),
    queryFn: () => api.get<{ items: TyreSwap[] }>(`/vehicles/${vehicle.id}/tyre-swaps`).then((r) => r.items),
    enabled: open && !swap,
  })
  // The newest entries of the vehicle; the server lists them newest first.
  const logsQuery = useQuery({
    queryKey: queryKeys.serviceLogList({ vehicle_id: vehicle.id, limit: SERVICE_LOG_LIMIT }),
    queryFn: () => api.get<ListResponse<ServiceLog>>('/service-logs', { vehicle_id: vehicle.id, limit: SERVICE_LOG_LIMIT }),
    enabled: open && seesServiceLogs,
  })
  const categories = useCategories(true)

  const [mountedSetId, setMountedSetId] = useState(() =>
    swap ? (swap.mounted_set_id !== null ? String(swap.mounted_set_id) : '') : (initialMountedSetId != null ? String(initialMountedSetId) : ''),
  )
  const [unmountedSetId, setUnmountedSetId] = useState(() =>
    swap ? (swap.unmounted_set_id !== null ? String(swap.unmounted_set_id) : '') : (initialUnmountedSetId != null ? String(initialUnmountedSetId) : ''),
  )
  // An unmount of a set on one axle only starts on that axle.
  const [axle, setAxle] = useState<TyreAxle>(() => {
    if (swap) return swap.axle
    if (initialMountedSetId == null && initialUnmountedSetId != null) {
      const mountedAxle = sets.find((s) => s.id === initialUnmountedSetId)?.mounted_axle
      if (mountedAxle === 'front' || mountedAxle === 'rear') return mountedAxle
    }
    return 'all'
  })
  const [swappedOn, setSwappedOn] = useState(() => swap?.swapped_on ?? new Date().toISOString().slice(0, 10))
  const [initialOdometer] = useState(() =>
    distanceField(swap ? swap.odometer_km : (vehicle.has_odometer ? vehicle.current_odometer_km : null), unit, nf),
  )
  const [odometer, setOdometer] = useState(initialOdometer.text)
  const [hours, setHours] = useState(() => hoursToInput(swap ? swap.hours : meter?.current_hours, nf))
  const [notes, setNotes] = useState(() => swap?.notes ?? '')
  const [serviceLogId, setServiceLogId] = useState(() => (swap?.service_log_id != null ? String(swap.service_log_id) : ''))
  const [local, setLocal] = useState<Record<string, string>>({})

  const save = useMutation({
    mutationFn: (body: Record<string, unknown>) =>
      swap
        ? api.put<{ tyre_swap: TyreSwap }>(`/tyre-swaps/${swap.id}`, body)
        : api.post<{ tyre_swap: TyreSwap }>(`/vehicles/${vehicle.id}/tyre-swaps`, body),
    onSuccess: async () => {
      await Promise.all([
        qc.invalidateQueries({ queryKey: queryKeys.tyreSets(vehicle.id) }),
        qc.invalidateQueries({ queryKey: queryKeys.tyreSwaps(vehicle.id) }),
        qc.invalidateQueries({ queryKey: ['tyre-sets'] }),
        qc.invalidateQueries({ queryKey: queryKeys.timeline(vehicle.id) }),
        qc.invalidateQueries({ queryKey: queryKeys.reports }),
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
      km = readDistance(odometer, initialOdometer, unit, nf)
      if (km === null) errs.odometer_km = 'validation.number'
    }

    const h = meter ? parseHours(hours, nf) : null
    if (h === undefined) errs.hours = 'validation.number'

    setLocal(errs)
    if (Object.keys(errs).length > 0) return

    const body: Record<string, unknown> = {
      mounted_set_id: mountedSetId === '' ? null : Number(mountedSetId),
      unmounted_set_id: unmountedSetId === '' ? null : Number(unmountedSetId),
      axle,
      swapped_on: swappedOn,
      odometer_km: km,
      hour_meter_id: meter && h != null ? meter.id : null,
      hours: meter && h != null ? h : null,
      ...(seesNotes ? { notes } : {}),
      // Without service_logs.view the field is left out, so the stored link stays.
      ...(seesServiceLogs ? { service_log_id: serviceLogId === '' ? null : Number(serviceLogId) } : {}),
    }
    save.mutate(body)
  }

  const mountOptions = [
    { value: '', label: t('swaps.noneOption') },
    ...sets.filter((s) => !s.retired || String(s.id) === mountedSetId).map((s) => ({ value: String(s.id), label: s.name })),
  ]
  const unmountOptions = [
    { value: '', label: t('swaps.noneOption') },
    ...sets.map((s) => ({ value: String(s.id), label: s.name })),
  ]

  const axleOptions = AXLES.map((a) => ({ value: a, label: t(`axles.${a}`) }))

  // A new mount without an unmounted set, on or after the latest swap, unmounts the sets
  // on the chosen axles on the server (one set per axle); say so up front, front first.
  const latestSwap = swapsQuery.data?.[0]
  const displaced: TyreSet[] = []
  if (!swap && mountedSetId !== '' && unmountedSetId === '' && (latestSwap === undefined || swappedOn >= latestSwap.swapped_on)) {
    for (const a of axle === 'all' ? (['front', 'rear'] as const) : [axle]) {
      const on = sets.find((s) => s.mounted && String(s.id) !== mountedSetId && onAxle(s.mounted_axle, a))
      if (on && !displaced.includes(on)) displaced.push(on)
    }
  }
  const [firstDisplaced, secondDisplaced] = displaced
  const replacesHint = firstDisplaced === undefined
    ? undefined
    : secondDisplaced === undefined
      ? t('swaps.replacesMounted', { name: firstDisplaced.name })
      : t('swaps.replacesMountedTwo', { front: firstDisplaced.name, rear: secondDisplaced.name })

  const catById = new Map((categories.data?.items ?? []).map((c) => [c.id, c]))
  const logs = logsQuery.data?.items ?? []
  const serviceLogOptions = [
    { value: '', label: t('swaps.noneOption') },
    ...logs.map((l) => {
      const cats = [...new Set(l.items.map((it) => categoryLabel(catById.get(it.category_id), t)).filter(Boolean))].join(', ')
      return { value: String(l.id), label: cats ? `${fmt.date(l.service_date)} · ${cats}` : fmt.date(l.service_date) }
    }),
  ]
  // A linked entry older than the loaded ones still shows as chosen.
  if (serviceLogId !== '' && !logs.some((l) => String(l.id) === serviceLogId)) {
    serviceLogOptions.push({ value: serviceLogId, label: t('swaps.serviceLogLinked') })
  }

  const title = swap
    ? t('swaps.edit')
    : mountedSetId && !unmountedSetId
      ? t('swaps.mount')
      : !mountedSetId && unmountedSetId
        ? t('swaps.unmount')
        : t('swaps.add')

  return (
    <Dialog
      open={open}
      onClose={onClose}
      title={title}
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
          label={t('swaps.mountedSet')}
          value={mountedSetId}
          onChange={setMountedSetId}
          options={mountOptions}
          error={fe.mounted_set_id}
        />
        <SelectField
          label={t('swaps.unmountedSet')}
          value={unmountedSetId}
          onChange={setUnmountedSetId}
          options={unmountOptions}
          hint={replacesHint}
          error={fe.unmounted_set_id}
        />
        <SelectField
          label={t('swaps.axle')}
          value={axle}
          onChange={(v) => { setAxle(v as TyreAxle) }}
          options={axleOptions}
          error={fe.axle}
        />
        <DateField
          label={t('swaps.swappedOn')}
          value={swappedOn}
          onChange={setSwappedOn}
          error={fe.swapped_on}
        />
        {vehicle.has_odometer && (
          <NumberField
            label={t('swaps.odometer')}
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
            label={t('swaps.hours', { name: meter.name })}
            unit={t('common:units.h')}
            value={hours}
            onChange={setHours}
            error={fe.hours ?? fe.hour_meter_id}
            optional
          />
        )}
        {seesServiceLogs && (
          <SelectField
            label={t('swaps.serviceLog')}
            value={serviceLogId}
            onChange={setServiceLogId}
            options={serviceLogOptions}
            hint={t('swaps.serviceLogHint')}
            error={fe.service_log_id}
          />
        )}
        {seesNotes && (
          <TextAreaField
            label={t('swaps.notes')}
            value={notes}
            onChange={setNotes}
            placeholder={t('swaps.notesPlaceholder')}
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
