import { useId, useState, type SubmitEvent } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Link, useNavigate } from 'react-router'
import { ChevronRight, GitCompare, MapPin, Plus } from 'lucide-react'
import { listConditionReports, listDamageMarks } from '../../lib/api'
import { queryKeys } from '../../lib/queryKeys'
import { useFormat } from '../../lib/useFormat'
import { useErrorText } from '../../lib/errors'
import { canOn } from '../../lib/permissions'
import type { ConditionReportSummary, Vehicle } from '../../lib/types'
import { Button } from '../../components/Button'
import { Dialog } from '../../components/Dialog'
import { SelectField } from '../../components/Field'
import { Badge, EmptyState, ErrorBanner, Loading } from '../../components/ui'
import { useVehicleContext } from '../vehicles/VehicleDetailLayout'
import { ReportFormDialog } from './ReportFormDialog'
import { ratingTone } from './shared'
import { WearChart } from './WearChart'

/** Vehicle Condition tab (#186): the condition reports, newest first. */
export function ConditionPage() {
  const vehicle = useVehicleContext()
  const { t } = useTranslation('condition')
  const errorText = useErrorText()
  const navigate = useNavigate()
  const canWrite = canOn(vehicle, 'condition_reports.write')
  const [adding, setAdding] = useState(false)
  const [comparing, setComparing] = useState(false)

  const query = useQuery({ queryKey: queryKeys.conditionReports(vehicle.id), queryFn: () => listConditionReports(vehicle.id) })
  const marks = useQuery({ queryKey: queryKeys.damageMarks(vehicle.id), queryFn: () => listDamageMarks(vehicle.id) })
  const openMarks = marks.data?.filter((m) => !m.fixed).length

  if (query.isPending) return <Loading />
  if (query.isError) return <ErrorBanner message={errorText(query.error)} onRetry={() => void query.refetch()} />

  const items = query.data
  const addButton = canWrite ? (
    <Button variant="primary" onClick={() => { setAdding(true) }}>
      <Plus size={15} />
      {t('add')}
    </Button>
  ) : undefined

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h2 className="text-base font-semibold text-zinc-100">{t('title')}</h2>
          <p className="text-sm text-zinc-400">{t('intro')}</p>
        </div>
        {items.length > 0 && (
          <div className="flex flex-wrap gap-2">
            {items.length >= 2 && (
              <Button onClick={() => { setComparing(true) }}>
                <GitCompare size={15} />
                {t('compare.action')}
              </Button>
            )}
            {addButton}
          </div>
        )}
      </div>

      <Link
        to={`/vehicles/${String(vehicle.id)}/condition/damage-map`}
        className="focus-ring flex items-center justify-between gap-3 rounded-lg border border-zinc-800 bg-zinc-900 px-4 py-3 hover:border-zinc-700"
      >
        <span className="flex min-w-0 items-center gap-3">
          <MapPin size={18} className="shrink-0 text-sky-300" aria-hidden />
          <span className="min-w-0 text-sm">
            <span className="block font-medium text-zinc-100">{t('damageMap.title')}</span>
            <span className="block text-zinc-400">{t('damageMap.entry')}</span>
          </span>
        </span>
        <span className="flex shrink-0 items-center gap-2">
          {openMarks !== undefined && openMarks > 0 && <Badge tone="amber">{t('damageMap.openCount', { count: openMarks })}</Badge>}
          <ChevronRight size={16} className="text-zinc-500" aria-hidden />
        </span>
      </Link>

      {items.length === 0 ? (
        <EmptyState title={t('empty')} action={addButton} />
      ) : (
        <ul aria-label={t('list.label')} className="space-y-2">
          {items.map((r) => <ReportRow key={r.id} vehicle={vehicle} report={r} />)}
        </ul>
      )}

      {items.length > 0 && <WearChart reports={items} />}

      {comparing && <CompareDialog vehicle={vehicle} reports={items} onClose={() => { setComparing(false) }} />}

      {adding && (
        <ReportFormDialog
          open
          onClose={() => { setAdding(false) }}
          vehicle={vehicle}
          onSaved={(r) => void navigate(`/vehicles/${String(vehicle.id)}/condition/${String(r.id)}`)}
        />
      )}
    </div>
  )
}

function ReportRow({ vehicle, report: r }: { vehicle: Vehicle; report: ConditionReportSummary }) {
  const { t } = useTranslation('condition')
  const fmt = useFormat()
  return (
    <li>
      <Link
        to={`/vehicles/${String(vehicle.id)}/condition/${String(r.id)}`}
        className="focus-ring flex items-center justify-between gap-3 rounded-lg border border-zinc-800 bg-zinc-900 px-4 py-3 hover:border-zinc-700"
      >
        <div className="min-w-0 space-y-1.5 text-sm">
          <div className="flex flex-wrap items-baseline gap-x-3 gap-y-1">
            <span className="font-medium tabular-nums text-zinc-100">{fmt.date(r.report_date)}</span>
            {vehicle.has_odometer && r.odometer_km !== null && (
              <span className="tabular-nums text-zinc-400">{fmt.distance(r.odometer_km, vehicle.odometer_unit)}</span>
            )}
            {r.title && <span className="truncate text-zinc-200">{r.title}</span>}
          </div>
          <div className="flex flex-wrap items-center gap-1.5">
            {(['good', 'fair', 'poor'] as const).map((k) => r.ratings[k] > 0 && (
              <Badge key={k} tone={ratingTone[k]}>{t(`summary.${k}`, { count: r.ratings[k] })}</Badge>
            ))}
            {r.ratings.good + r.ratings.fair + r.ratings.poor === 0 && <Badge>{t('summary.nothingChecked')}</Badge>}
            {r.open_findings > 0 && <Badge tone="sky">{t('summary.openFindings', { count: r.open_findings })}</Badge>}
          </div>
        </div>
        <ChevronRight size={16} className="shrink-0 text-zinc-500" aria-hidden />
      </Link>
    </li>
  )
}

/** Picks two reports and opens their comparison; preselects the two newest. */
function CompareDialog({ vehicle, reports, onClose }: { vehicle: Vehicle; reports: ConditionReportSummary[]; onClose: () => void }) {
  const { t } = useTranslation('condition')
  const fmt = useFormat()
  const navigate = useNavigate()
  const formId = useId()
  const [a, setA] = useState(() => String(reports[1]?.id ?? ''))
  const [b, setB] = useState(() => String(reports[0]?.id ?? ''))
  const options = reports.map((r) => ({ value: String(r.id), label: r.title ? `${fmt.date(r.report_date)} · ${r.title}` : fmt.date(r.report_date) }))
  const same = a === b

  const submit = (e: SubmitEvent) => {
    e.preventDefault()
    if (same) return
    void navigate(`/vehicles/${String(vehicle.id)}/condition/compare?a=${a}&b=${b}`)
  }

  return (
    <Dialog
      open
      onClose={onClose}
      title={t('compare.title')}
      footer={
        <>
          <Button onClick={onClose}>{t('common:actions.cancel')}</Button>
          <Button type="submit" form={formId} variant="primary" disabled={same}>{t('compare.action')}</Button>
        </>
      }
    >
      <form id={formId} onSubmit={submit} className="space-y-4" noValidate>
        <SelectField label={t('compare.first')} value={a} onChange={setA} options={options} />
        <SelectField label={t('compare.second')} value={b} onChange={setB} options={options} error={same ? t('compare.same') : undefined} />
      </form>
    </Dialog>
  )
}
