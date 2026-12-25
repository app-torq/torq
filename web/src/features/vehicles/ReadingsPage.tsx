import { useParams, useSearchParams } from 'react-router'
import { useInfiniteQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { api } from '../../lib/api'
import { useErrorText } from '../../lib/errors'
import { canOn } from '../../lib/permissions'
import { queryKeys } from '../../lib/queryKeys'
import type { HourMeter, HourMeterReading, ListResponse, OdometerReading, Vehicle } from '../../lib/types'
import { useFormat } from '../../lib/useFormat'
import { NotFoundPage } from '../../app/NotFoundPage'
import { BackLink } from '../../components/BackLink'
import { Button } from '../../components/Button'
import { DateField, isFilterDate } from '../../components/DateField'
import { EmptyState, ErrorBanner, Loading, PageHeader } from '../../components/ui'
import { ReadingHistory, type HistoryRow, type ReadingKind } from './ReadingHistory'
import { hoursRow, odometerRow, useHoursKind, useOdometerKind } from './readingKinds'
import { useVehicleContext } from './VehicleDetailLayout'

const PAGE = 50

interface Filter {
  from: string | undefined
  to: string | undefined
}

/** Every odometer reading of a vehicle (#262). */
export function OdometerReadingsPage() {
  const vehicle = useVehicleContext()
  if (!vehicle.has_odometer) return <NotFoundPage />
  return <OdometerReadings vehicle={vehicle} />
}

/** Every reading of one of the vehicle's hour meters. */
export function HourReadingsPage() {
  const vehicle = useVehicleContext()
  const { meterId } = useParams()
  const meter = vehicle.hour_meters.find((m) => m.id === Number(meterId))
  if (!meter) return <NotFoundPage />
  return <HourReadings vehicle={vehicle} meter={meter} />
}

function OdometerReadings({ vehicle }: { vehicle: Vehicle }) {
  const { t } = useTranslation('vehicles')
  const kind = useOdometerKind(vehicle)
  return (
    <ReadingList
      vehicle={vehicle}
      title={t('readings.odometerTitle')}
      kind={kind}
      queryKey={(filter) => queryKeys.odometerReadingPages(vehicle.id, filter)}
      load={async (query) => {
        const res = await api.get<ListResponse<OdometerReading>>(kind.path, { ...query })
        return { items: res.items.map(odometerRow), total: res.total }
      }}
    />
  )
}

function HourReadings({ vehicle, meter }: { vehicle: Vehicle; meter: HourMeter }) {
  const { t } = useTranslation('vehicles')
  const kind = useHoursKind(meter)
  return (
    <ReadingList
      vehicle={vehicle}
      title={t('readings.hoursTitle', { name: meter.name })}
      kind={kind}
      queryKey={(filter) => queryKeys.hourReadingPages(meter.id, filter)}
      load={async (query) => {
        const res = await api.get<ListResponse<HourMeterReading>>(kind.path, { ...query })
        return { items: res.items.map(hoursRow), total: res.total }
      }}
    />
  )
}

function ReadingList({ vehicle, title, kind, queryKey, load }: {
  vehicle: Vehicle
  title: string
  kind: ReadingKind
  queryKey: (filter: Filter) => readonly unknown[]
  load: (query: Filter & { limit: number; offset: number }) => Promise<ListResponse<HistoryRow>>
}) {
  const { t } = useTranslation('vehicles')
  const fmt = useFormat()
  const errorText = useErrorText()
  const [params, setParams] = useSearchParams()
  const filter: Filter = { from: params.get('from') ?? undefined, to: params.get('to') ?? undefined }
  const readings = useInfiniteQuery({
    queryKey: queryKey(filter),
    queryFn: ({ pageParam }) => load({ ...filter, limit: PAGE, offset: pageParam }),
    initialPageParam: 0,
    getNextPageParam: (last, all) => {
      const loaded = all.reduce((n, p) => n + p.items.length, 0)
      return loaded < last.total ? loaded : undefined
    },
  })
  const setDate = (key: 'from' | 'to', value: string) => {
    if (!isFilterDate(value)) return
    const next = new URLSearchParams(params)
    if (value) next.set(key, value)
    else next.delete(key)
    setParams(next, { replace: true })
  }
  const rows = readings.data?.pages.flatMap((p) => p.items) ?? []
  const total = readings.data?.pages[0]?.total ?? 0
  const filtered = filter.from !== undefined || filter.to !== undefined
  return (
    <div className="space-y-4">
      <BackLink fallback={`/vehicles/${vehicle.id}`} />
      <PageHeader title={title} subtitle={readings.isSuccess ? t('readings.count', { count: total, total: fmt.number(total) }) : undefined} />
      <div className="grid max-w-md grid-cols-1 gap-3 sm:grid-cols-2">
        <DateField label={t('service:filters.from')} value={filter.from ?? ''} onChange={(v) => { setDate('from', v) }} />
        <DateField label={t('service:filters.to')} value={filter.to ?? ''} onChange={(v) => { setDate('to', v) }} />
      </div>
      {readings.isPending && <Loading />}
      {readings.isError && <ErrorBanner message={errorText(readings.error)} onRetry={() => void readings.refetch()} />}
      {readings.isSuccess && rows.length === 0 && <EmptyState title={filtered ? t('readings.emptyFiltered') : t('readings.empty')} />}
      {rows.length > 0 && <ReadingHistory rows={rows} kind={kind} editable={!vehicle.archived && canOn(vehicle, 'vehicles.edit')} full />}
      {readings.hasNextPage && (
        <Button onClick={() => void readings.fetchNextPage()} disabled={readings.isFetchingNextPage}>{t('common:actions.loadMore')}</Button>
      )}
    </div>
  )
}
