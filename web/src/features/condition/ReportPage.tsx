import { useState } from 'react'
import { useNavigate, useParams } from 'react-router'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Pencil, Plus, Trash2 } from 'lucide-react'
import { conditionAreaPhotosPath, deleteConditionReport, getConditionReport, listDamageMarks } from '../../lib/api'
import { queryKeys } from '../../lib/queryKeys'
import { useFormat } from '../../lib/useFormat'
import { useErrorText } from '../../lib/errors'
import { canOn, useCan } from '../../lib/permissions'
import type { ConditionArea, ConditionReport, Vehicle } from '../../lib/types'
import { BackLink } from '../../components/BackLink'
import { Button } from '../../components/Button'
import { ConfirmDialog } from '../../components/Dialog'
import { AttachmentGallery } from '../../components/AttachmentGallery'
import { FileDrop } from '../../components/FileDrop'
import { RichText } from '../../components/RichText'
import { Badge, Card, ErrorBanner, Loading, PageHeader } from '../../components/ui'
import { useVehicleContext } from '../vehicles/VehicleDetailLayout'
import { invalidateOdometerDependents } from '../vehicles/hooks'
import { FindingDialog, FindingItem } from './FindingItem'
import { ReportFormDialog } from './ReportFormDialog'
import { MeasurementList, RatingBadge, invalidateCondition } from './shared'

/** A condition report (#186): header, the six areas with their photos and findings. */
export function ReportPage() {
  const { reportId } = useParams()
  const id = Number(reportId)
  const vehicle = useVehicleContext()
  const { t } = useTranslation('condition')
  const fmt = useFormat()
  const qc = useQueryClient()
  const navigate = useNavigate()
  const errorText = useErrorText()
  const seesNotes = useCan('notes.view')
  const canWrite = canOn(vehicle, 'condition_reports.write')
  const canDelete = canOn(vehicle, 'condition_reports.delete')
  const [editing, setEditing] = useState(false)
  const [deleting, setDeleting] = useState(false)
  const back = `/vehicles/${String(vehicle.id)}/condition`

  const query = useQuery({ queryKey: queryKeys.conditionReport(id), queryFn: () => getConditionReport(id) })
  // Once for the whole report: which findings are on the damage map.
  const marks = useQuery({ queryKey: queryKeys.damageMarks(vehicle.id), queryFn: () => listDamageMarks(vehicle.id) })
  const remove = useMutation({
    mutationFn: () => deleteConditionReport(id),
    onSuccess: async () => {
      qc.removeQueries({ queryKey: queryKeys.conditionReport(id) })
      // Its odometer reading goes with it.
      await invalidateOdometerDependents(qc)
      void navigate(back)
    },
  })

  if (query.isPending) return <Loading />
  if (query.isError) return <ErrorBanner message={errorText(query.error)} onRetry={() => void query.refetch()} />
  const r = query.data
  // Marks come newest first; the oldest mark of a finding is where the map opens.
  const markOf = new Map<number, number>()
  for (const m of marks.data ?? []) if (m.finding_id !== null) markOf.set(m.finding_id, m.id)

  return (
    <div className="space-y-6">
      <BackLink fallback={back} />
      <PageHeader
        title={r.title || t('untitled', { date: fmt.date(r.report_date) })}
        subtitle={
          <span className="tabular-nums">
            {fmt.date(r.report_date)}
            {vehicle.has_odometer && r.odometer_km !== null && ` · ${fmt.distance(r.odometer_km, vehicle.odometer_unit)}`}
          </span>
        }
        actions={
          <>
            {canWrite && (
              <Button onClick={() => { setEditing(true) }}>
                <Pencil size={15} />
                {t('common:actions.edit')}
              </Button>
            )}
            {canDelete && (
              <Button variant="danger" onClick={() => { setDeleting(true) }}>
                <Trash2 size={15} />
                {t('common:actions.delete')}
              </Button>
            )}
          </>
        }
      />

      {r.findings > 0 && (
        <p className="text-sm text-zinc-400">{t('summary.findingsState', { count: r.findings, open: r.open_findings })}</p>
      )}
      {seesNotes && r.notes && (
        <Card title={t('fields.notes')}>
          <RichText text={r.notes} className="text-sm text-zinc-200" />
        </Card>
      )}

      {r.areas.map((a) => <AreaSection key={a.id} vehicle={vehicle} report={r} area={a} markOf={markOf} />)}

      {editing && <ReportFormDialog open onClose={() => { setEditing(false) }} vehicle={vehicle} report={r} />}
      <ConfirmDialog
        open={deleting}
        title={t('deleteTitle')}
        body={t('deleteBody', { date: fmt.date(r.report_date) })}
        confirmLabel={t('common:actions.delete')}
        danger
        busy={remove.isPending}
        error={remove.isError ? errorText(remove.error) : undefined}
        onConfirm={() => { remove.mutate() }}
        onClose={() => { setDeleting(false); remove.reset() }}
      />
    </div>
  )
}

function AreaSection({ vehicle, report, area: a, markOf }: { vehicle: Vehicle; report: ConditionReport; area: ConditionArea; markOf: Map<number, number> }) {
  const { t } = useTranslation('condition')
  const qc = useQueryClient()
  const seesAttachments = useCan('attachments.view')
  const canWrite = canOn(vehicle, 'condition_reports.write')
  const [adding, setAdding] = useState(false)
  const refresh = () => void invalidateCondition(qc, vehicle.id, report.id)
  const name = t(`areas.${a.area}`)
  const open = a.findings.filter((f) => !f.fixed).length

  return (
    <Card
      title={
        <span className="flex flex-wrap items-center gap-2">
          {name}
          <RatingBadge rating={a.rating} />
          {open > 0 && <Badge tone="sky">{t('summary.openFindings', { count: open })}</Badge>}
        </span>
      }
    >
      <section aria-label={name} className="space-y-4">
        {a.note ? <p className="whitespace-pre-wrap break-words text-sm text-zinc-200">{a.note}</p> : null}
        {a.area === 'tyres' && <MeasurementList measurements={report.measurements} groups={['tread']} />}
        {a.area === 'brakes' && <MeasurementList measurements={report.measurements} groups={['pad', 'disc']} />}

        {seesAttachments && (
          <div className="space-y-2">
            <h3 className="text-xs uppercase tracking-wide text-zinc-400">{t('photos')}</h3>
            <AttachmentGallery items={a.attachments} onChanged={refresh} readOnly={!canWrite} />
            {canWrite && <FileDrop path={conditionAreaPhotosPath(report.id, a.area)} imagesOnly compact onUploaded={refresh} />}
          </div>
        )}

        <div className="space-y-2">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <h3 className="text-xs uppercase tracking-wide text-zinc-400">{t('findings.title')}</h3>
            {canWrite && (
              <Button onClick={() => { setAdding(true) }}>
                <Plus size={15} />
                {t('findings.add')}
              </Button>
            )}
          </div>
          {a.findings.length === 0 ? (
            <p className="text-sm text-zinc-400">{t('findings.none')}</p>
          ) : (
            <ul className="space-y-2">
              {a.findings.map((f) => <FindingItem key={f.id} vehicle={vehicle} reportId={report.id} finding={f} damageMarkId={markOf.get(f.id)} />)}
            </ul>
          )}
        </div>
      </section>
      {adding && <FindingDialog vehicle={vehicle} reportId={report.id} area={a.area} onClose={() => { setAdding(false) }} />}
    </Card>
  )
}
