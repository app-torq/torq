import { canOn, useCan } from '../../lib/permissions'
import { Link } from 'react-router'
import { useInfiniteQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { CircleDot, FileText, Hammer, Package, PackageMinus, Wrench } from 'lucide-react'
import { api } from '../../lib/api'
import { queryKeys } from '../../lib/queryKeys'
import { useFormat } from '../../lib/useFormat'
import { useErrorText } from '../../lib/errors'
import type { ListResponse, TimelineItem } from '../../lib/types'
import { Button } from '../../components/Button'
import { EmptyState, ErrorBanner, Loading } from '../../components/ui'
import { useVehicleContext } from '../vehicles/VehicleDetailLayout'
import { categoryLabel, useCategories } from '../service-log/hooks'
import { entryReading } from '../vehicles/readings'
import { tyreSwapAxleLabel } from './tyreLines'

const PAGE = 50

/** Icon, colour and target of each kind of entry. */
const kinds: Record<TimelineItem['kind'], { icon: typeof Wrench; tone: string; to: (vehicleId: number, id: number, entityId?: number) => string }> = {
  service: { icon: Wrench, tone: 'border-sky-500/40 bg-sky-500/15 text-sky-300', to: (_, id) => `/service/${String(id)}` },
  repair: { icon: Hammer, tone: 'border-emerald-500/40 bg-emerald-500/15 text-emerald-300', to: (_, id) => `/repairs/${String(id)}` },
  accessory_installed: { icon: Package, tone: 'border-violet-500/40 bg-violet-500/15 text-violet-300', to: (v, id) => `/vehicles/${String(v)}/accessories/${String(id)}` },
  accessory_removed: { icon: PackageMinus, tone: 'border-zinc-500/40 bg-zinc-500/15 text-zinc-300', to: (v, id) => `/vehicles/${String(v)}/accessories/${String(id)}` },
  tyre_swap: {
    icon: CircleDot,
    tone: 'border-amber-500/40 bg-amber-500/15 text-amber-300',
    to: (v, _, entityId) => (entityId != null ? `/vehicles/${String(v)}/tyres/${String(entityId)}` : `/vehicles/${String(v)}/tyres`),
  },
}

/** Read-only chronological history of services, completed repairs and accessories fitted or removed (FR-046, #79). */
export function TimelinePage() {
  const v = useVehicleContext()
  const { t } = useTranslation('reports')
  const fmt = useFormat()
  const errorText = useErrorText()
  const seesCosts = useCan('costs.view')
  const categories = useCategories(true)
  const catById = new Map(categories.data?.items.map((c) => [c.id, c]))
  const timeline = useInfiniteQuery({
    queryKey: queryKeys.timeline(v.id),
    queryFn: ({ pageParam }) => api.get<ListResponse<TimelineItem>>(`/vehicles/${v.id}/timeline`, { limit: PAGE, offset: pageParam }),
    initialPageParam: 0,
    getNextPageParam: (last, all) => {
      const n = all.reduce((s, p) => s + p.items.length, 0)
      return n < last.total ? n : undefined
    },
  })
  const items = timeline.data?.pages.flatMap((p) => p.items) ?? []
  return (
    <div className="space-y-4">
      {canOn(v, 'history.export') && <div className="flex justify-end">
        <Link to={`/vehicles/${v.id}/history/print`} className="focus-ring inline-flex h-9 items-center gap-2 rounded-md border border-zinc-700 bg-zinc-900 px-3 text-sm hover:bg-zinc-800">
          <FileText size={15} />
          {t('timeline.export')}
        </Link>
      </div>}
      {timeline.isPending && <Loading />}
      {timeline.isError && <ErrorBanner message={errorText(timeline.error)} />}
      {timeline.isSuccess && items.length === 0 && <EmptyState title={t('timeline.empty')} />}
      <ol className="relative space-y-3 border-l border-zinc-800 pl-6">
        {items.map((it) => {
          const look = kinds[it.kind]
          const Icon = look.icon
          const label = it.kind === 'service' ? (it.category_ids ?? []).map((id) => categoryLabel(catById.get(id), t)).join(', ') : it.title ?? ''
          // A swap on one axle names it, as the swap history does; both axles look as before (#237).
          const axleLabel = it.kind === 'tyre_swap' && it.axle ? tyreSwapAxleLabel(it.axle, t) : null
          // A removal without money back or a tyre swap shows no amount (#79, #104).
          const amount = (it.kind === 'accessory_removed' || it.kind === 'tyre_swap') && it.total_cents === 0 ? null : it.total_cents
          return (
            <li key={`${it.kind}-${String(it.id)}`} className="relative">
              <span className={`absolute -left-[35px] top-1 flex h-6 w-6 items-center justify-center rounded-full border ${look.tone}`}>
                <Icon size={13} />
              </span>
              <Link to={look.to(v.id, it.id, it.entity_id)} className="focus-ring block rounded-lg border border-zinc-800 bg-zinc-900 p-3 hover:border-zinc-700">
                <div className="flex flex-wrap items-center justify-between gap-2 text-xs text-zinc-400">
                  <span className="tabular-nums">{[fmt.date(it.date), entryReading(fmt, v.odometer_unit, it.odometer_km, it.odometer_recorded, it.meter_readings)].filter(Boolean).join(' · ')}</span>
                  <span>{t(`timeline.${it.kind}`)}</span>
                </div>
                <div className="mt-1 flex items-center justify-between gap-2">
                  <div className="min-w-0">
                    <span className="text-sm text-zinc-100">{label}</span>
                    {axleLabel && <span className="text-sm text-zinc-400"> · {axleLabel}</span>}
                    {it.subtitle && (
                      <p className="text-xs text-zinc-400">
                        {it.kind === 'tyre_swap' ? t('tyres:swaps.unmountedLabel', { name: it.subtitle }) : it.subtitle}
                      </p>
                    )}
                  </div>
                  {seesCosts && amount !== null && (it.kind === 'accessory_removed'
                    // The API counts a refund as a negative cost; "received back" says that already (#79).
                    ? <span className="text-sm tabular-nums text-emerald-400">{t('accessories:refundBack', { amount: fmt.money(-amount) })}</span>
                    : <span className="text-sm tabular-nums text-zinc-300">{fmt.money(amount)}</span>)}
                </div>
              </Link>
            </li>
          )
        })}
      </ol>
      {timeline.hasNextPage && (
        <Button onClick={() => void timeline.fetchNextPage()} disabled={timeline.isFetchingNextPage}>{t('common:actions.loadMore')}</Button>
      )}
    </div>
  )
}
