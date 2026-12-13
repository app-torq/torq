import { useSearchParams } from 'react-router'
import { useQueries } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { ArrowDown, ArrowUp, Minus } from 'lucide-react'
import { getConditionReport } from '../../lib/api'
import { queryKeys } from '../../lib/queryKeys'
import { useFormat } from '../../lib/useFormat'
import { useErrorText } from '../../lib/errors'
import { useCan } from '../../lib/permissions'
import type { ConditionArea, ConditionReport, Vehicle } from '../../lib/types'
import { AttachmentGallery } from '../../components/AttachmentGallery'
import { BackLink } from '../../components/BackLink'
import { Badge, Card, ErrorBanner, Loading, PageHeader, type Tone } from '../../components/ui'
import { useVehicleContext } from '../vehicles/VehicleDetailLayout'
import { compareReports, type AreaComparison, type MeasurementComparison, type RatingTrend } from './compare'
import { groupKind } from './measurements'
import { RatingBadge } from './shared'

const trendTone: Record<RatingTrend, Tone> = { better: 'emerald', worse: 'red', unchanged: 'zinc', not_comparable: 'zinc' }

function TrendBadge({ trend }: { trend: RatingTrend }) {
  const { t } = useTranslation('condition')
  const Icon = trend === 'better' ? ArrowUp : trend === 'worse' ? ArrowDown : Minus
  return (
    <Badge tone={trendTone[trend]}>
      <Icon size={12} aria-hidden />
      {t(`compare.trend.${trend}`)}
    </Badge>
  )
}

/** Two condition reports side by side (#186), older left, newer right; stacked on phones. */
export function ComparePage() {
  const vehicle = useVehicleContext()
  const { t } = useTranslation('condition')
  const fmt = useFormat()
  const errorText = useErrorText()
  const [params] = useSearchParams()
  const ids = [Number(params.get('a')), Number(params.get('b'))]
  const valid = ids.every((id) => Number.isInteger(id) && id > 0) && ids[0] !== ids[1]
  const back = `/vehicles/${String(vehicle.id)}/condition`

  const queries = useQueries({
    queries: ids.map((id) => ({ queryKey: queryKeys.conditionReport(id), queryFn: () => getConditionReport(id), enabled: valid })),
  })

  if (!valid) {
    return (
      <div className="space-y-6">
        <BackLink fallback={back} />
        <ErrorBanner message={t('compare.invalid')} />
      </div>
    )
  }
  const failed = queries.find((q) => q.isError)
  if (failed) return <ErrorBanner message={errorText(failed.error)} onRetry={() => { for (const q of queries) void q.refetch() }} />
  const [qa, qb] = queries
  if (!qa?.data || !qb?.data) return <Loading />

  const c = compareReports(qa.data, qb.data)
  const showDistance = vehicle.has_odometer && c.distanceKm !== null

  return (
    <div className="space-y-6">
      <BackLink fallback={back} />
      <PageHeader
        title={t('compare.title')}
        {...(showDistance && c.distanceKm !== null ? { subtitle: t('compare.distance', { distance: fmt.distance(c.distanceKm, vehicle.odometer_unit) }) } : {})}
      />

      <div className="grid gap-3 sm:grid-cols-2">
        <ReportHead vehicle={vehicle} report={c.older} side="older" />
        <ReportHead vehicle={vehicle} report={c.newer} side="newer" />
      </div>

      {c.measurements.length > 0 && <MeasurementTable rows={c.measurements} older={c.older} newer={c.newer} />}

      {c.areas.map((a) => <AreaCompare key={a.area} cmp={a} newFindings={c.newFindings} olderDate={c.older.report_date} newerDate={c.newer.report_date} />)}
    </div>
  )
}

function ReportHead({ vehicle, report: r, side }: { vehicle: Vehicle; report: ConditionReport; side: 'older' | 'newer' }) {
  const { t } = useTranslation('condition')
  const fmt = useFormat()
  return (
    <div data-side={side} className="rounded-lg border border-zinc-800 bg-zinc-900 px-4 py-3 text-sm">
      <div className="text-xs uppercase tracking-wide text-zinc-400">{t(`compare.${side}`)}</div>
      <div className="flex flex-wrap items-baseline gap-x-3">
        <span className="font-medium tabular-nums text-zinc-100">{fmt.date(r.report_date)}</span>
        {vehicle.has_odometer && r.odometer_km !== null && <span className="tabular-nums text-zinc-400">{fmt.distance(r.odometer_km, vehicle.odometer_unit)}</span>}
      </div>
      {r.title && <div className="truncate text-zinc-200">{r.title}</div>}
    </div>
  )
}

function MeasurementTable({ rows, older, newer }: { rows: MeasurementComparison[]; older: ConditionReport; newer: ConditionReport }) {
  const { t } = useTranslation('condition')
  const fmt = useFormat()
  const value = (mm: number | null, row: MeasurementComparison) => (mm === null ? t('compare.notMeasured') : fmt.lengthRange(mm, null, groupKind[row.group]))
  const diff = (row: MeasurementComparison) => {
    if (row.diff === null) return t('compare.notMeasured')
    if (row.diff === 0) return fmt.lengthRange(0, null, groupKind[row.group])
    return t(row.diff > 0 ? 'compare.increase' : 'compare.decrease', { value: fmt.lengthRange(Math.abs(row.diff), null, groupKind[row.group]) })
  }
  return (
    <Card title={t('measurements.title')}>
      <div className="overflow-x-auto">
        <table className="w-full text-sm">
          <thead>
            <tr className="text-left text-xs text-zinc-400">
              <th scope="col" className="py-1 pr-3 font-medium">{t('compare.measurement')}</th>
              <th scope="col" className="py-1 pr-3 text-right font-medium">{fmt.date(older.report_date)}</th>
              <th scope="col" className="py-1 pr-3 text-right font-medium">{fmt.date(newer.report_date)}</th>
              <th scope="col" className="py-1 text-right font-medium">{t('compare.difference')}</th>
            </tr>
          </thead>
          <tbody>
            {rows.map((row) => (
              <tr key={row.key} className="border-t border-zinc-800">
                <th scope="row" className="py-1.5 pr-3 text-left font-normal text-zinc-300">
                  {t('measurements.fieldLabel', { measurement: t(`measurements.groups.${row.group}`), position: t(`measurements.positions.${row.position}`) })}
                </th>
                <td className="py-1.5 pr-3 text-right tabular-nums text-zinc-200">{value(row.older, row)}</td>
                <td className="py-1.5 pr-3 text-right tabular-nums text-zinc-200">{value(row.newer, row)}</td>
                <td className="py-1.5 text-right tabular-nums text-zinc-100">{diff(row)}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </Card>
  )
}

function AreaCompare({ cmp, newFindings, olderDate, newerDate }: { cmp: AreaComparison; newFindings: Set<number>; olderDate: string; newerDate: string }) {
  const { t } = useTranslation('condition')
  const name = t(`areas.${cmp.area}`)
  return (
    <Card title={<span className="flex flex-wrap items-center gap-2">{name}<TrendBadge trend={cmp.trend} /></span>}>
      <section aria-label={name} className="grid gap-4 sm:grid-cols-2">
        <AreaSide area={cmp.older} side="older" date={olderDate} newFindings={undefined} />
        <AreaSide area={cmp.newer} side="newer" date={newerDate} newFindings={newFindings} />
      </section>
    </Card>
  )
}

function AreaSide({ area, side, date, newFindings }: { area: ConditionArea | undefined; side: 'older' | 'newer'; date: string; newFindings: Set<number> | undefined }) {
  const { t } = useTranslation('condition')
  const fmt = useFormat()
  const seesAttachments = useCan('attachments.view')
  const label = t('compare.sideLabel', { side: t(`compare.${side}`), date: fmt.date(date) })
  return (
    <div role="group" aria-label={label} data-side={side} className="min-w-0 space-y-3 rounded-md border border-zinc-800 p-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <span className="text-xs uppercase tracking-wide text-zinc-400">{label}</span>
        <RatingBadge rating={area?.rating ?? 'not_checked'} />
      </div>
      {area?.note ? <p className="whitespace-pre-wrap break-words text-sm text-zinc-200">{area.note}</p> : null}
      {seesAttachments && area && area.attachments.length > 0 && (
        <AttachmentGallery items={area.attachments} onChanged={() => undefined} readOnly />
      )}
      {!area || area.findings.length === 0 ? (
        <p className="text-sm text-zinc-400">{t('findings.none')}</p>
      ) : (
        <ul aria-label={t('findings.title')} className="space-y-1.5">
          {area.findings.map((f) => (
            <li key={f.id} className="flex flex-wrap items-center gap-2 text-sm text-zinc-200">
              <span className="min-w-0 break-words">{f.description}</span>
              {newFindings?.has(f.id) && <Badge tone="sky">{t('compare.new')}</Badge>}
              <Badge tone={f.fixed ? 'emerald' : 'amber'}>{f.fixed ? t('findings.fixed') : t('findings.open')}</Badge>
            </li>
          ))}
        </ul>
      )}
    </div>
  )
}
