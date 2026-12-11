// Distance and operating hours over time on the Reports page (#167). One
// reading list request per odometer and hour meter in the selection; the
// series maths lives in readingSeries.ts, the SVG in ReadingChart.tsx. The
// section can be collapsed; collapsed, it requests no readings.

import { useId, useState } from 'react'
import { useQueries } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { ChevronDown, ChevronUp } from 'lucide-react'
import { api } from '../../lib/api'
import { queryKeys } from '../../lib/queryKeys'
import { useErrorText } from '../../lib/errors'
import { useFormat } from '../../lib/useFormat'
import { vehicleName, type DistanceUnit, type HourMeterReading, type ListResponse, type OdometerReading, type Vehicle } from '../../lib/types'
import { DISTANCE, fromMetric } from '../../lib/units'
import { Checkbox, inputClass } from '../../components/Field'
import { Card, ErrorBanner, Loading } from '../../components/ui'
import { ReadingChart, type ChartSeries, type ChartView, type ValueFormat } from './ReadingChart'
import { autoGranularity, dayNumber, isTruncated, periodSpan, toSeriesPoints, weekStart, type Granularity, type ReadingInput } from './readingSeries'

/** More buckets than this make a granularity unavailable (about three years of days). */
const MAX_BUCKETS = 1100

const GRANULARITIES: Granularity[] = ['day', 'week', 'month', 'year']

const COLLAPSED_KEY = 'torq.readingCharts.collapsed'

function readCollapsed(): boolean {
  try {
    return localStorage.getItem(COLLAPSED_KEY) === '1'
  } catch {
    return false
  }
}

function storeCollapsed(collapsed: boolean) {
  try {
    if (collapsed) localStorage.setItem(COLLAPSED_KEY, '1')
    else localStorage.removeItem(COLLAPSED_KEY)
  } catch {
    // Storage may be unavailable; the state then lasts for this page only.
  }
}

interface Source {
  kind: 'distance' | 'hours'
  key: string
  label: string
  colorIndex: number
  queryKey: readonly unknown[]
  load: () => Promise<{ readings: ReadingInput[]; count: number }>
}

function toInput(r: { id: number; reading_date: string; deleted_at?: string }, value: number): ReadingInput {
  const input: ReadingInput = { id: r.id, reading_date: r.reading_date, value }
  if (r.deleted_at) input.deleted_at = r.deleted_at
  return input
}

/** Number of calendar buckets of a granularity in the period. */
function bucketCount(from: string, to: string, g: Granularity): number {
  if (g === 'day') return dayNumber(to) - dayNumber(from) + 1
  if (g === 'week') return (weekStart(dayNumber(to)) - weekStart(dayNumber(from))) / 7 + 1
  const [fy = 0, fm = 0] = from.split('-').map(Number)
  const [ty = 0, tm = 0] = to.split('-').map(Number)
  return g === 'month' ? (ty - fy) * 12 + tm - fm + 1 : ty - fy + 1
}

interface ChartsProps {
  vehicles: Vehicle[]
  vehicleId: number
  range: { from: string; to: string }
  unit: DistanceUnit
}

/**
 * Collapsible charts of the readings of the selected vehicles (all of them
 * when vehicleId is 0) in the period. Nothing without an odometer or hour meter.
 */
export function ReadingCharts(props: ChartsProps) {
  const { t } = useTranslation('reports')
  const [collapsed, setCollapsed] = useState(readCollapsed)
  const headingId = useId()
  const bodyId = useId()
  const selected = props.vehicleId ? props.vehicles.filter((v) => v.id === props.vehicleId) : props.vehicles
  if (!selected.some((v) => v.has_odometer || v.hour_meters.length > 0)) return null
  const toggle = () => {
    setCollapsed((c) => {
      storeCollapsed(!c)
      return !c
    })
  }
  return (
    <section className="space-y-3" aria-labelledby={headingId}>
      <h2 id={headingId} className="text-base font-semibold text-zinc-100">
        <button
          type="button"
          aria-expanded={!collapsed}
          aria-controls={bodyId}
          onClick={toggle}
          className="focus-ring -mx-1 inline-flex items-center gap-2 rounded px-1 py-0.5 text-left hover:text-white"
        >
          {t('charts.title')}
          {collapsed ? <ChevronDown aria-hidden size={18} className="text-zinc-400" /> : <ChevronUp aria-hidden size={18} className="text-zinc-400" />}
        </button>
      </h2>
      {!collapsed && <ChartsBody id={bodyId} {...props} />}
    </section>
  )
}

/** Controls and charts; mounted only while the section is expanded, so it alone fetches readings. */
function ChartsBody({ id, vehicles, vehicleId, range, unit }: ChartsProps & { id: string }) {
  const { t } = useTranslation(['reports', 'common'])
  const fmt = useFormat()
  const errorText = useErrorText()
  const [view, setView] = useState<ChartView>('cumulative')
  const [choice, setChoice] = useState<Granularity | 'auto'>('auto')
  const [showTrend, setShowTrend] = useState(false)

  const selected = vehicleId ? vehicles.filter((v) => v.id === vehicleId) : vehicles
  const params = { from: range.from || undefined, to: range.to || undefined }
  const sources: Source[] = selected.flatMap((v, i) => [
    ...(v.has_odometer ? [{
      kind: 'distance' as const,
      key: `odometer-${v.id}`,
      label: vehicleName(v),
      colorIndex: i,
      queryKey: queryKeys.odometerReadingsRange(v.id, params),
      load: async () => {
        const res = await api.get<ListResponse<OdometerReading>>(`/vehicles/${v.id}/odometer-readings`, params)
        return { readings: res.items.map((r) => toInput(r, r.odometer_km)), count: res.items.length }
      },
    }] : []),
    ...v.hour_meters.map((m) => ({
      kind: 'hours' as const,
      key: `meter-${m.id}`,
      label: v.hour_meters.length > 1 ? t('charts.meterLabel', { vehicle: vehicleName(v), meter: m.name }) : vehicleName(v),
      colorIndex: i,
      queryKey: queryKeys.hourReadingsRange(m.id, params),
      load: async () => {
        const res = await api.get<ListResponse<HourMeterReading>>(`/hour-meters/${m.id}/readings`, params)
        return { readings: res.items.map((r) => toInput(r, r.hours)), count: res.items.length }
      },
    })),
  ])
  const results = useQueries({ queries: sources.map((s) => ({ queryKey: s.queryKey, queryFn: s.load })) })

  if (sources.length === 0) return null

  const all = sources.map((s, i) => {
    const data = results[i]?.data
    return { ...s, points: toSeriesPoints(data?.readings ?? [], range.from, range.to), truncated: isTruncated(data?.count ?? 0) }
  })
  const span = periodSpan(range.from, range.to, all.map((s) => s.points))
  const auto = span ? autoGranularity(span.from, span.to) : 'month'
  const tooMany = (g: Granularity) => span !== null && bucketCount(span.from, span.to, g) > MAX_BUCKETS
  const granularity = choice === 'auto' || tooMany(choice) ? auto : choice

  const distanceFormat: ValueFormat = {
    toDisplay: (km) => fromMetric(km, DISTANCE[unit]),
    text: (km) => fmt.distance(km, unit),
    unitLabel: t(`common:units.${unit}`),
  }
  const hoursFormat: ValueFormat = { toDisplay: (h) => h, text: (h) => fmt.hours(h), unitLabel: t('common:units.h') }

  const failed = results.filter((r) => r.isError)
  const pending = results.some((r) => r.isPending)
  const charts = [
    { kind: 'distance' as const, title: t('charts.distance'), aria: t('charts.distanceChart'), format: distanceFormat },
    { kind: 'hours' as const, title: t('charts.hours'), aria: t('charts.hoursChart'), format: hoursFormat },
  ].filter((c) => sources.some((s) => s.kind === c.kind))

  const viewButton = (v: ChartView) => (
    <button
      type="button"
      aria-pressed={view === v}
      onClick={() => { setView(v) }}
      className={`focus-ring rounded px-3 py-1.5 text-sm ${view === v ? 'bg-zinc-800 text-zinc-100' : 'text-zinc-400 hover:text-zinc-200'}`}
    >
      {t(`charts.views.${v}`)}
    </button>
  )

  return (
    <div id={id} className="space-y-3">
      <div className="flex flex-wrap items-center gap-3">
        <div role="group" aria-label={t('charts.view')} className="inline-flex rounded-md border border-zinc-800 bg-zinc-900 p-0.5">
          {viewButton('cumulative')}
          {viewButton('period')}
        </div>
        <select aria-label={t('charts.granularity')} className={`${inputClass} w-auto`} value={choice} onChange={(e) => { setChoice(e.target.value as Granularity | 'auto') }}>
          <option value="auto">{t('charts.auto', { granularity: t(`charts.granularities.${auto}`) })}</option>
          {GRANULARITIES.map((g) => <option key={g} value={g} disabled={tooMany(g)}>{t(`charts.granularities.${g}`)}</option>)}
        </select>
        {view === 'cumulative' && (
          <Checkbox label={t('charts.trend')} checked={showTrend} onChange={setShowTrend} />
        )}
      </div>
      {failed[0] && <ErrorBanner message={errorText(failed[0].error)} onRetry={() => { for (const r of failed) void r.refetch() }} />}
      {charts.map((c) => {
        const series: ChartSeries[] = all.filter((s) => s.kind === c.kind && s.points.length > 0)
        const truncated = all.some((s) => s.kind === c.kind && s.truncated)
        return (
          <Card key={c.kind} title={c.title}>
            {pending ? (
              <Loading />
            ) : series.length === 0 || !span ? (
              <p className="text-sm text-zinc-400">{t('charts.empty')}</p>
            ) : (
              <ReadingChart label={c.aria} series={series} span={span} granularity={granularity} view={view} showTrend={showTrend} format={c.format} />
            )}
            {truncated && <p className="mt-3 text-xs text-zinc-400">{t('charts.truncated')}</p>}
          </Card>
        )
      })}
    </div>
  )
}
