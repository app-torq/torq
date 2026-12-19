import { useState } from 'react'
import { Link } from 'react-router'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { api } from '../../lib/api'
import { queryKeys } from '../../lib/queryKeys'
import { useFormat } from '../../lib/useFormat'
import { useErrorText } from '../../lib/errors'
import { canOn } from '../../lib/permissions'
import type { TyreSet, TyreSwap } from '../../lib/types'
import { Button } from '../../components/Button'
import { EmptyState, ErrorBanner, Loading } from '../../components/ui'
import { useVehicleContext } from '../vehicles/VehicleDetailLayout'
import { formatPair } from './dot'
import { SpareWheelSection } from './SpareWheelSection'
import { SwapDialog } from './SwapDialog'
import { TreadDialog } from './TreadDialog'
import { AddTyreSetLink, DotAgeDisplay, SeasonBadge, SetStatusBadge, SwapHistoryList, TreadStatusBadge } from './TyreShared'

type SwapModalState = {
  swap?: TyreSwap
  initialMountedSetId?: number | null
  initialUnmountedSetId?: number | null
}

/** Vehicle tyres tab: active/retired tyre sets, the spare wheel, quick swap/tread actions, and swap history. */
export function TyresTab() {
  const vehicle = useVehicleContext()
  const { t } = useTranslation('tyres')
  const errorText = useErrorText()
  const canWrite = canOn(vehicle, 'tyres.write')
  const canDelete = canOn(vehicle, 'tyres.delete')

  const [swapModal, setSwapModal] = useState<SwapModalState | null>(null)
  const [treadSet, setTreadSet] = useState<TyreSet | null>(null)

  const setsQuery = useQuery({
    queryKey: queryKeys.tyreSets(vehicle.id),
    queryFn: () => api.get<{ items: TyreSet[] }>(`/vehicles/${vehicle.id}/tyre-sets`).then((r) => r.items),
  })
  const swapsQuery = useQuery({
    queryKey: queryKeys.tyreSwaps(vehicle.id),
    queryFn: () => api.get<{ items: TyreSwap[] }>(`/vehicles/${vehicle.id}/tyre-swaps`).then((r) => r.items),
  })

  if (setsQuery.isPending || swapsQuery.isPending) return <Loading />
  if (setsQuery.isError) return <ErrorBanner message={errorText(setsQuery.error)} onRetry={() => void setsQuery.refetch()} />
  if (swapsQuery.isError) return <ErrorBanner message={errorText(swapsQuery.error)} onRetry={() => void swapsQuery.refetch()} />

  const sets = setsQuery.data
  const swaps = swapsQuery.data
  const active = sets.filter((s) => !s.retired).sort((a, b) => Number(b.mounted) - Number(a.mounted))
  const retired = sets.filter((s) => s.retired)
  // Several sets can be mounted, one per axle; the general swap only prefills an unambiguous one.
  const mountedSets = active.filter((s) => s.mounted)
  const onlyMounted = mountedSets.length === 1 ? mountedSets[0] : undefined
  const addLink = <AddTyreSetLink vehicleId={vehicle.id} />

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h2 className="text-base font-semibold text-zinc-100">{t('title')}</h2>
          <p className="text-sm text-zinc-400">{t('intro')}</p>
        </div>
        {canWrite && sets.length > 0 && addLink}
      </div>

      {sets.length === 0 && swaps.length === 0 ? (
        <>
          <EmptyState title={t('empty')} action={canWrite ? addLink : undefined} />
          <SpareWheelSection />
        </>
      ) : (
        <>
          {active.length > 0 && (
            <SetGroup
              title={t('status.active')}
              items={active}
              canWrite={canWrite}
              onMount={(s) => { setSwapModal({ initialMountedSetId: s.id, initialUnmountedSetId: null }) }}
              onUnmount={(s) => { setSwapModal({ initialMountedSetId: null, initialUnmountedSetId: s.id }) }}
              onLogTread={setTreadSet}
            />
          )}
          {retired.length > 0 && (
            <SetGroup
              title={t('sections.retired')}
              items={retired}
              canWrite={canWrite}
              onMount={(s) => { setSwapModal({ initialMountedSetId: s.id, initialUnmountedSetId: null }) }}
              onUnmount={(s) => { setSwapModal({ initialMountedSetId: null, initialUnmountedSetId: s.id }) }}
              onLogTread={setTreadSet}
            />
          )}

          <SpareWheelSection />

          <section aria-label={t('swaps.title')} className="space-y-3">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <h3 className="text-sm font-medium text-zinc-300">{t('swaps.title')}</h3>
              {canWrite && active.length > 0 && (
                <Button
                  size="sm"
                  onClick={() => { setSwapModal({ initialMountedSetId: null, initialUnmountedSetId: onlyMounted?.id ?? null }) }}
                >
                  {t('swaps.add')}
                </Button>
              )}
            </div>
            <SwapHistoryList
              vehicle={vehicle}
              swaps={swaps}
              canWrite={canWrite}
              canDelete={canDelete}
              onEdit={(sw) => { setSwapModal({ swap: sw }) }}
              linkSets
            />
          </section>
        </>
      )}

      {swapModal && (
        <SwapDialog
          open
          onClose={() => { setSwapModal(null) }}
          vehicle={vehicle}
          sets={sets}
          {...(swapModal.swap ? { swap: swapModal.swap } : {})}
          initialMountedSetId={swapModal.initialMountedSetId ?? null}
          initialUnmountedSetId={swapModal.initialUnmountedSetId ?? null}
        />
      )}

      {treadSet && (
        <TreadDialog
          open
          onClose={() => { setTreadSet(null) }}
          vehicle={vehicle}
          set={treadSet}
        />
      )}
    </div>
  )
}

interface SetGroupProps {
  title: string
  items: TyreSet[]
  canWrite: boolean
  onMount: (set: TyreSet) => void
  onUnmount: (set: TyreSet) => void
  onLogTread: (set: TyreSet) => void
}

function SetGroup({ title, items, canWrite, onMount, onUnmount, onLogTread }: SetGroupProps) {
  return (
    <section aria-label={title} className="space-y-2">
      <h3 className="text-sm font-medium text-zinc-300">{title}</h3>
      <ul className="space-y-2">
        {items.map((s) => (
          <TyreSetCard
            key={s.id}
            set={s}
            canWrite={canWrite}
            onMount={() => { onMount(s) }}
            onUnmount={() => { onUnmount(s) }}
            onLogTread={() => { onLogTread(s) }}
          />
        ))}
      </ul>
    </section>
  )
}

interface TyreSetCardProps {
  set: TyreSet
  canWrite: boolean
  onMount: () => void
  onUnmount: () => void
  onLogTread: () => void
}

function TyreSetCard({ set: s, canWrite, onMount, onUnmount, onLogTread }: TyreSetCardProps) {
  const vehicle = useVehicleContext()
  const { t } = useTranslation('tyres')
  const fmt = useFormat()

  const maker = [s.brand, s.model].filter(Boolean).join(' ')
  const size = formatPair(s.size_front, s.size_rear)
  const minDepth = s.latest_tread?.min_depth_mm ?? null
  const staggeredDot = Boolean(s.dot_front && s.dot_rear && s.dot_front !== s.dot_rear)

  return (
    <li className="flex flex-wrap items-start justify-between gap-3 rounded-lg border border-zinc-800 bg-zinc-900 px-4 py-3">
      <div className="min-w-0 flex-1 space-y-1.5">
        <div className="flex flex-wrap items-center gap-2">
          <Link
            to={`/vehicles/${vehicle.id}/tyres/${s.id}`}
            className="focus-ring rounded font-medium text-zinc-100 hover:text-sky-300 hover:underline"
          >
            {s.name}
          </Link>
          <SeasonBadge season={s.season} />
          <SetStatusBadge set={s} />
        </div>

        {(maker || size) && (
          <div className="flex flex-wrap gap-x-3 gap-y-1 text-sm text-zinc-300">
            {maker && <span>{maker}</span>}
            {size && <span className="font-mono text-xs text-zinc-300">{size}</span>}
          </div>
        )}

        <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-xs text-zinc-400">
          {staggeredDot ? (
            <>
              <DotAgeDisplay dot={s.dot_front} prefix={t('fields.dotFront')} />
              <DotAgeDisplay dot={s.dot_rear} prefix={t('fields.dotRear')} />
            </>
          ) : (
            (s.dot_front || s.dot_rear) && <DotAgeDisplay dot={s.dot_front || s.dot_rear} />
          )}

          {!s.mounted && s.storage_location && (
            <span>{t('fields.storageLocation')}: {s.storage_location}</span>
          )}

          {vehicle.has_odometer && s.distance_km !== null && (
            <span className="tabular-nums">{t('distance', { distance: fmt.distance(s.distance_km, vehicle.odometer_unit) })}</span>
          )}

          {minDepth !== null && (
            <span className="inline-flex items-center gap-1.5 tabular-nums">
              <span>{t('tread.minDepth', { depth: fmt.lengthRange(minDepth, null, 'tread') })}</span>
              <TreadStatusBadge minDepthMM={minDepth} season={s.season} />
            </span>
          )}
        </div>
      </div>

      {canWrite && (
        <div className="flex flex-wrap items-center gap-2">
          {!s.mounted && !s.retired && (
            <Button size="sm" onClick={onMount}>{t('swaps.mount')}</Button>
          )}
          {s.mounted && (
            <Button size="sm" onClick={onUnmount}>{t('swaps.unmount')}</Button>
          )}
          <Button size="sm" onClick={onLogTread}>{t('tread.add')}</Button>
        </div>
      )}
    </li>
  )
}
