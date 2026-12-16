import { useState } from 'react'
import { Link, useLocation, useNavigate, useParams } from 'react-router'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Pencil, Trash2 } from 'lucide-react'
import { api } from '../../lib/api'
import { queryKeys } from '../../lib/queryKeys'
import { useFormat } from '../../lib/useFormat'
import { useErrorText } from '../../lib/errors'
import { canOn, useCan } from '../../lib/permissions'
import type { TyreSet, TyreSwap, TyreTreadMeasurement } from '../../lib/types'
import { BackLink } from '../../components/BackLink'
import { Button, IconButton } from '../../components/Button'
import { ConfirmDialog } from '../../components/Dialog'
import { Card, DefinitionList, ErrorBanner, Loading, PageHeader, Table } from '../../components/ui'
import { AttachmentGallery } from '../../components/AttachmentGallery'
import { FileDrop } from '../../components/FileDrop'
import { FailedUploads, type FailedUpload } from '../../components/PendingAttachments'
import { useVehicleContext } from '../vehicles/VehicleDetailLayout'
import { tyreReading } from './dot'
import { SwapDialog } from './SwapDialog'
import { TreadDialog } from './TreadDialog'
import { DotAgeDisplay, SeasonBadge, SetStatusBadge, SwapHistoryList, TreadStatusBadge } from './TyreShared'
import { RichText } from '../../components/RichText'

type SwapModalState = {
  swap?: TyreSwap
  initialMountedSetId?: number | null
  initialUnmountedSetId?: number | null
}

type TreadModalState = {
  measurement?: TyreTreadMeasurement
}

export function TyreSetDetailPage() {
  const { setId } = useParams()
  const id = Number(setId)
  const vehicle = useVehicleContext()
  const { t } = useTranslation('tyres')
  const fmt = useFormat()
  const qc = useQueryClient()
  const navigate = useNavigate()
  const errorText = useErrorText()

  const seesCosts = useCan('costs.view')
  const seesNotes = useCan('notes.view')
  const seesAttachments = useCan('attachments.view')
  const failedUploads = (useLocation().state as { failedUploads?: FailedUpload[] } | null)?.failedUploads ?? []
  const canWrite = canOn(vehicle, 'tyres.write')
  const canDelete = canOn(vehicle, 'tyres.delete')

  const [deletingSet, setDeletingSet] = useState(false)
  const [deletingTread, setDeletingTread] = useState<TyreTreadMeasurement | null>(null)
  const [swapModal, setSwapModal] = useState<SwapModalState | null>(null)
  const [treadModal, setTreadModal] = useState<TreadModalState | null>(null)

  const back = `/vehicles/${vehicle.id}/tyres`

  const setQuery = useQuery({
    queryKey: queryKeys.tyreSet(id),
    queryFn: () => api.get<{ tyre_set: TyreSet }>(`/tyre-sets/${id}`).then((r) => r.tyre_set),
  })
  const treadQuery = useQuery({
    queryKey: queryKeys.tyreTread(id),
    queryFn: () => api.get<{ items: TyreTreadMeasurement[] }>(`/tyre-sets/${id}/tread`).then((r) => r.items),
  })
  const swapsQuery = useQuery({
    queryKey: queryKeys.tyreSwaps(vehicle.id),
    queryFn: () => api.get<{ items: TyreSwap[] }>(`/vehicles/${vehicle.id}/tyre-swaps`).then((r) => r.items),
  })
  const allSetsQuery = useQuery({
    queryKey: queryKeys.tyreSets(vehicle.id),
    queryFn: () => api.get<{ items: TyreSet[] }>(`/vehicles/${vehicle.id}/tyre-sets`).then((r) => r.items),
  })

  const removeSet = useMutation({
    mutationFn: () => api.del(`/tyre-sets/${id}`),
    onSuccess: async () => {
      qc.removeQueries({ queryKey: queryKeys.tyreSet(id) })
      qc.removeQueries({ queryKey: queryKeys.tyreTread(id) })
      await Promise.all([
        qc.invalidateQueries({ queryKey: queryKeys.tyreSets(vehicle.id) }),
        qc.invalidateQueries({ queryKey: queryKeys.tyreSwaps(vehicle.id) }),
        qc.invalidateQueries({ queryKey: queryKeys.timeline(vehicle.id) }),
        qc.invalidateQueries({ queryKey: queryKeys.reports }),
      ])
      void navigate(back)
    },
  })

  const removeTread = useMutation({
    mutationFn: (treadId: number) => api.del(`/tyre-tread/${treadId}`),
    onSuccess: async () => {
      setDeletingTread(null)
      await Promise.all([
        qc.invalidateQueries({ queryKey: queryKeys.tyreSets(vehicle.id) }),
        qc.invalidateQueries({ queryKey: queryKeys.tyreSet(id) }),
        qc.invalidateQueries({ queryKey: queryKeys.tyreTread(id) }),
      ])
    },
  })

  if (setQuery.isPending) return <Loading />
  if (setQuery.isError) return <ErrorBanner message={errorText(setQuery.error)} onRetry={() => void setQuery.refetch()} />

  const set = setQuery.data
  const none = t('common:state.none')
  const isMoto = vehicle.vehicle_type === 'motorcycle'
  const showReading = vehicle.has_odometer || vehicle.hour_meters.length > 0
  const currentMounted = allSetsQuery.data?.find((s) => s.mounted && s.id !== set.id) ?? null
  const staggeredSize = Boolean(set.size_front && set.size_rear && set.size_front !== set.size_rear)
  const staggeredDot = Boolean(set.dot_front && set.dot_rear && set.dot_front !== set.dot_rear)
  const measurements = treadQuery.data ?? []
  const latest = measurements[0] ?? set.latest_tread
  const setSwaps = (swapsQuery.data ?? []).filter((sw) => sw.mounted_set_id === id || sw.unmounted_set_id === id)

  const money = (c: number | null) => (c === null ? none : <span className="tabular-nums">{fmt.money(c)}</span>)
  const formatDepth = (mm: number | null) => (mm === null ? none : fmt.lengthRange(mm, null, 'tread'))

  const detailItems = [
    { label: t('fields.season'), value: <SeasonBadge season={set.season} /> },
    { label: t('fields.status'), value: <SetStatusBadge set={set} /> },
    { label: t('fields.brand'), value: set.brand || none },
    { label: t('fields.model'), value: set.model || none },
    ...(staggeredSize
      ? [
          { label: t('fields.sizeFront'), value: <span className="font-mono text-xs">{set.size_front}</span> },
          { label: t('fields.sizeRear'), value: <span className="font-mono text-xs">{set.size_rear}</span> },
        ]
      : [{ label: t('fields.size'), value: (set.size_front || set.size_rear) ? <span className="font-mono text-xs">{set.size_front || set.size_rear}</span> : none }]),
    ...(staggeredDot
      ? [
          { label: t('fields.dotFront'), value: <DotAgeDisplay dot={set.dot_front} /> },
          { label: t('fields.dotRear'), value: <DotAgeDisplay dot={set.dot_rear} /> },
        ]
      : [{ label: t('fields.dot'), value: (set.dot_front || set.dot_rear) ? <DotAgeDisplay dot={set.dot_front || set.dot_rear} /> : none }]),
    { label: t('fields.wheelDetails'), value: set.wheel_details || none },
    // A mounted set is on the vehicle; its storage location applies again once it is unmounted.
    { label: t('fields.storageLocation'), value: set.mounted ? t('status.mounted') : (set.storage_location || none) },
    ...(vehicle.has_odometer
      ? [{ label: t('fields.distance'), value: <span className="tabular-nums">{set.distance_km !== null ? fmt.distance(set.distance_km, vehicle.odometer_unit) : none}</span> }]
      : []),
    { label: t('fields.purchaseDate'), value: set.purchase_date ? fmt.date(set.purchase_date) : none },
    ...(seesCosts
      ? [
          { label: t('fields.tyresCost'), value: money(set.purchase_cost_cents) },
          { label: t('fields.wheelsCost'), value: money(set.wheels_cost_cents) },
          { label: t('fields.totalCost'), value: <span className="tabular-nums">{fmt.money(set.total_cents)}</span> },
        ]
      : []),
  ]
  const refresh = () => {
    void qc.invalidateQueries({ queryKey: queryKeys.tyreSet(id) })
  }

  const latestBoxes = latest
    ? (isMoto
        ? [
            { label: t('tread.positions.front'), value: latest.front_mm },
            { label: t('tread.positions.rear'), value: latest.rear_mm },
          ]
        : [
            { label: t('tread.positions.frontLeft'), value: latest.front_left_mm },
            { label: t('tread.positions.frontRight'), value: latest.front_right_mm },
            { label: t('tread.positions.rearLeft'), value: latest.rear_left_mm },
            { label: t('tread.positions.rearRight'), value: latest.rear_right_mm },
          ])
    : []

  return (
    <div className="space-y-6">
      <BackLink fallback={back} />
      <PageHeader
        title={set.name}
        subtitle={[set.brand, set.model].filter(Boolean).join(' ') || undefined}
        actions={
          <>
            {canWrite && (
              <>
                {set.mounted ? (
                  <Button onClick={() => { setSwapModal({ initialMountedSetId: null, initialUnmountedSetId: set.id }) }}>
                    {t('swaps.unmount')}
                  </Button>
                ) : !set.retired ? (
                  <Button variant="primary" onClick={() => { setSwapModal({ initialMountedSetId: set.id, initialUnmountedSetId: currentMounted?.id ?? null }) }}>
                    {t('swaps.mount')}
                  </Button>
                ) : null}
                <Button onClick={() => { setTreadModal({}) }}>{t('tread.add')}</Button>
                <Link to={`${back}/${set.id}/edit`} className="focus-ring inline-flex h-10 items-center gap-2 rounded-md border border-zinc-700 bg-zinc-900 px-4 text-sm hover:bg-zinc-800">
                  <Pencil size={15} />
                  {t('common:actions.edit')}
                </Link>
              </>
            )}
            {canDelete && (
              <Button variant="danger" onClick={() => { setDeletingSet(true) }}>
                <Trash2 size={15} />
                {t('common:actions.delete')}
              </Button>
            )}
          </>
        }
      />

      <Card>
        <DefinitionList items={detailItems} />
        {seesNotes && set.notes && (
          <RichText text={set.notes} className="mt-4 border-t border-zinc-800 pt-4 text-sm text-zinc-300" />
        )}
      </Card>

      <FailedUploads failed={failedUploads} />

      <Card
        title={t('tread.title')}
        actions={canWrite ? <Button size="sm" onClick={() => { setTreadModal({}) }}>{t('tread.add')}</Button> : undefined}
      >
        {treadQuery.isPending ? (
          <Loading />
        ) : treadQuery.isError ? (
          <ErrorBanner message={errorText(treadQuery.error)} onRetry={() => void treadQuery.refetch()} />
        ) : measurements.length === 0 ? (
          <p className="text-sm text-zinc-400">{t('tread.empty')}</p>
        ) : (
          <div className="space-y-4">
            {latest && (
              <div className="space-y-2">
                <div className="flex flex-wrap items-center gap-2 text-sm text-zinc-300">
                  <span>{t('tread.latest', { date: fmt.date(latest.measured_on) })}</span>
                  <TreadStatusBadge minDepthMM={latest.min_depth_mm} season={set.season} />
                </div>
                <div className={`grid gap-2 ${isMoto ? 'grid-cols-2 max-w-md' : 'grid-cols-2 sm:grid-cols-4'}`}>
                  {latestBoxes.map((b) => (
                    <div key={b.label} className="rounded-md border border-zinc-800 bg-zinc-950 px-3 py-2">
                      <div className="text-xs text-zinc-400">{b.label}</div>
                      <div className="mt-0.5 text-sm font-medium tabular-nums text-zinc-100">{formatDepth(b.value)}</div>
                    </div>
                  ))}
                </div>
              </div>
            )}

            <Table>
              <thead>
                <tr>
                  <th>{t('tread.measuredOn')}</th>
                  {showReading && <th>{t('tread.reading')}</th>}
                  {isMoto ? (
                    <>
                      <th>{t('tread.positions.front')}</th>
                      <th>{t('tread.positions.rear')}</th>
                    </>
                  ) : (
                    <>
                      <th>{t('tread.positions.fl')}</th>
                      <th>{t('tread.positions.fr')}</th>
                      <th>{t('tread.positions.rl')}</th>
                      <th>{t('tread.positions.rr')}</th>
                    </>
                  )}
                  <th>{t('tread.min')}</th>
                  {seesNotes && <th>{t('tread.notes')}</th>}
                  {(canWrite || canDelete) && <th className="w-px" />}
                </tr>
              </thead>
              <tbody>
                {measurements.map((m) => {
                  const reading = tyreReading(fmt, vehicle, m)
                  return (
                    <tr key={m.id}>
                      <td className="tabular-nums">{fmt.date(m.measured_on)}</td>
                      {showReading && <td className="tabular-nums text-zinc-300">{reading || none}</td>}
                      {isMoto ? (
                        <>
                          <td className="tabular-nums">{formatDepth(m.front_mm)}</td>
                          <td className="tabular-nums">{formatDepth(m.rear_mm)}</td>
                        </>
                      ) : (
                        <>
                          <td className="tabular-nums">{formatDepth(m.front_left_mm)}</td>
                          <td className="tabular-nums">{formatDepth(m.front_right_mm)}</td>
                          <td className="tabular-nums">{formatDepth(m.rear_left_mm)}</td>
                          <td className="tabular-nums">{formatDepth(m.rear_right_mm)}</td>
                        </>
                      )}
                      <td className="tabular-nums">
                        <span className="inline-flex items-center gap-1.5">
                          {formatDepth(m.min_depth_mm)}
                          <TreadStatusBadge minDepthMM={m.min_depth_mm} season={set.season} />
                        </span>
                      </td>
                      {seesNotes && <td className="max-w-xs text-zinc-300">{m.notes ? <RichText text={m.notes} /> : none}</td>}
                      {(canWrite || canDelete) && (
                        <td>
                          <div className="flex items-center justify-end gap-1">
                            {canWrite && (
                              <IconButton aria-label={t('common:actions.edit')} onClick={() => { setTreadModal({ measurement: m }) }}>
                                <Pencil size={15} />
                              </IconButton>
                            )}
                            {canDelete && (
                              <IconButton aria-label={t('common:actions.delete')} onClick={() => { setDeletingTread(m) }}>
                                <Trash2 size={15} />
                              </IconButton>
                            )}
                          </div>
                        </td>
                      )}
                    </tr>
                  )
                })}
              </tbody>
            </Table>
          </div>
        )}
      </Card>

      <Card title={t('swaps.title')}>
        {swapsQuery.isPending ? (
          <Loading />
        ) : swapsQuery.isError ? (
          <ErrorBanner message={errorText(swapsQuery.error)} onRetry={() => void swapsQuery.refetch()} />
        ) : (
          <SwapHistoryList
            vehicle={vehicle}
            swaps={setSwaps}
            canWrite={canWrite}
            canDelete={canDelete}
            onEdit={(sw) => { setSwapModal({ swap: sw }) }}
          />
        )}
      </Card>

      {seesAttachments && (
        <Card title={t('attachments')}>
          <div className="space-y-4">
            <p className="text-sm text-zinc-400">{t('attachmentsHint')}</p>
            <AttachmentGallery items={set.attachments ?? []} onChanged={refresh} readOnly={!canWrite} />
            {canWrite && <FileDrop path={`/tyre-sets/${set.id}/attachments`} onUploaded={refresh} />}
          </div>
        </Card>
      )}

      {swapModal && (
        <SwapDialog
          open
          onClose={() => { setSwapModal(null) }}
          vehicle={vehicle}
          {...(allSetsQuery.data ? { sets: allSetsQuery.data } : {})}
          {...(swapModal.swap ? { swap: swapModal.swap } : {})}
          initialMountedSetId={swapModal.initialMountedSetId ?? null}
          initialUnmountedSetId={swapModal.initialUnmountedSetId ?? null}
        />
      )}

      {treadModal && (
        <TreadDialog
          open
          onClose={() => { setTreadModal(null) }}
          vehicle={vehicle}
          set={set}
          measurement={treadModal.measurement}
        />
      )}

      <ConfirmDialog
        open={deletingSet}
        title={t('deleteTitle', { name: set.name })}
        body={t('deleteBody')}
        confirmLabel={t('common:actions.delete')}
        danger
        busy={removeSet.isPending}
        error={removeSet.isError ? errorText(removeSet.error) : undefined}
        onConfirm={() => { removeSet.mutate() }}
        onClose={() => { setDeletingSet(false); removeSet.reset() }}
      />

      <ConfirmDialog
        open={deletingTread !== null}
        title={t('tread.deleteTitle')}
        body={deletingTread ? t('tread.deleteBody', { date: fmt.date(deletingTread.measured_on) }) : ''}
        confirmLabel={t('common:actions.delete')}
        danger
        busy={removeTread.isPending}
        error={removeTread.isError ? errorText(removeTread.error) : undefined}
        onConfirm={() => { if (deletingTread) removeTread.mutate(deletingTread.id) }}
        onClose={() => { setDeletingTread(null); removeTread.reset() }}
      />
    </div>
  )
}
