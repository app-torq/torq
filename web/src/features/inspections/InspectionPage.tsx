import { useState } from 'react'
import { Link, useNavigate, useParams } from 'react-router'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Pencil, Trash2, Wrench } from 'lucide-react'
import { createRepairFromDefect, deleteInspection, getInspection, inspectionFilesPath, listInspectionTypes } from '../../lib/api'
import { queryKeys } from '../../lib/queryKeys'
import { useFormat } from '../../lib/useFormat'
import { useErrorText } from '../../lib/errors'
import { canOn, useCan } from '../../lib/permissions'
import type { Inspection, InspectionDefect, Vehicle } from '../../lib/types'
import { NotFoundPage } from '../../app/NotFoundPage'
import { BackLink } from '../../components/BackLink'
import { Button } from '../../components/Button'
import { ConfirmDialog } from '../../components/Dialog'
import { AttachmentGallery } from '../../components/AttachmentGallery'
import { FileDrop } from '../../components/FileDrop'
import { RichText } from '../../components/RichText'
import { Badge, Card, ErrorBanner, Loading, PageHeader } from '../../components/ui'
import { useVehicleContext } from '../vehicles/VehicleDetailLayout'
import { invalidateRepairs, statusTone } from '../repairs/hooks'
import { InspectionFormDialog } from './InspectionFormDialog'
import { ResultBadge, invalidateInspections } from './shared'

/** One inspection (#186): result, defects with their repair projects, files and notes. */
export function InspectionPage() {
  const vehicle = useVehicleContext()
  if (vehicle.inspection_tracking !== true) return <NotFoundPage />
  return <InspectionDetail vehicle={vehicle} />
}

function InspectionDetail({ vehicle }: { vehicle: Vehicle }) {
  const { inspectionId } = useParams()
  const id = Number(inspectionId)
  const { t } = useTranslation('inspections')
  const fmt = useFormat()
  const qc = useQueryClient()
  const navigate = useNavigate()
  const errorText = useErrorText()
  const seesNotes = useCan('notes.view')
  const seesAttachments = useCan('attachments.view')
  const canWrite = canOn(vehicle, 'inspections.write')
  const canDelete = canOn(vehicle, 'inspections.delete')
  const [editing, setEditing] = useState(false)
  const [deleting, setDeleting] = useState(false)
  const back = `/vehicles/${String(vehicle.id)}/inspections`

  const query = useQuery({ queryKey: queryKeys.inspection(id), queryFn: () => getInspection(id) })
  const types = useQuery({ queryKey: queryKeys.inspectionTypes(vehicle.id), queryFn: () => listInspectionTypes(vehicle.id), enabled: editing })
  const refresh = () => void invalidateInspections(qc)
  const remove = useMutation({
    mutationFn: () => deleteInspection(id),
    onSuccess: async () => {
      qc.removeQueries({ queryKey: queryKeys.inspection(id) })
      // Its odometer reading goes with it, and the type's reminder moves.
      await invalidateInspections(qc)
      void navigate(back)
    },
  })

  if (query.isPending) return <Loading />
  if (query.isError) return <ErrorBanner message={errorText(query.error)} onRetry={() => void query.refetch()} />
  const ins = query.data

  return (
    <div className="space-y-6">
      <BackLink fallback={back} />
      <PageHeader
        title={t('detailTitle', { type: ins.inspection_type_name, date: fmt.date(ins.inspection_date) })}
        subtitle={
          <span className="flex flex-wrap items-center gap-2 tabular-nums">
            <ResultBadge result={ins.result} />
            {vehicle.has_odometer && ins.odometer_km !== null && <span>{fmt.distance(ins.odometer_km, vehicle.odometer_unit)}</span>}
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

      <Card>
        <dl className="space-y-1 text-sm">
          <div className="flex flex-wrap gap-2">
            <dt className="text-zinc-400">{t('nextDue')}</dt>
            <dd className="tabular-nums text-zinc-100">{ins.next_due_date !== null ? fmt.date(ins.next_due_date) : '—'}</dd>
          </div>
        </dl>
      </Card>

      <Card title={t('defects.title')}>
        {ins.defects.length === 0 ? (
          <p className="text-sm text-zinc-400">{t('defects.none')}</p>
        ) : (
          <ul aria-label={t('defects.title')} className="space-y-2">
            {ins.defects.map((d) => <DefectItem key={d.id} vehicle={vehicle} inspection={ins} defect={d} />)}
          </ul>
        )}
      </Card>

      {seesNotes && ins.notes && (
        <Card title={t('form.notes')}>
          <RichText text={ins.notes} className="text-sm text-zinc-200" />
        </Card>
      )}

      {seesAttachments && (
        <Card title={t('files')}>
          <div className="space-y-2">
            <AttachmentGallery items={ins.attachments} onChanged={refresh} readOnly={!canWrite} />
            {canWrite && <FileDrop path={inspectionFilesPath(ins.id)} compact onUploaded={refresh} />}
          </div>
        </Card>
      )}

      {editing && types.isSuccess && (
        <InspectionFormDialog onClose={() => { setEditing(false) }} vehicle={vehicle} types={types.data} inspection={ins} />
      )}
      {editing && types.isError && <ErrorBanner message={errorText(types.error)} onRetry={() => void types.refetch()} />}
      <ConfirmDialog
        open={deleting}
        title={t('deleteTitle')}
        body={t('deleteBody', { type: ins.inspection_type_name, date: fmt.date(ins.inspection_date) })}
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

/** A defect with its repair project, or the button that makes one. */
export function DefectItem({ vehicle, inspection, defect: d }: { vehicle: Vehicle; inspection: Inspection; defect: InspectionDefect }) {
  const { t } = useTranslation('inspections')
  const qc = useQueryClient()
  const errorText = useErrorText()
  const canMakeRepair = canOn(vehicle, 'inspections.write') && canOn(vehicle, 'repairs.write')
  const makeRepair = useMutation({
    mutationFn: () => createRepairFromDefect(d.id),
    onSuccess: async ({ inspection: updated }) => {
      qc.setQueryData(queryKeys.inspection(inspection.id), updated)
      await Promise.all([invalidateInspections(qc), invalidateRepairs(qc)])
    },
  })
  return (
    <li className="space-y-2 rounded-lg border border-zinc-800 bg-zinc-950/40 p-3">
      <p className="whitespace-pre-wrap break-words text-sm text-zinc-100">{d.description}</p>
      {d.repair && (
        <Link to={`/repairs/${String(d.repair.id)}`} className="inline-flex items-center gap-1.5 text-xs text-sky-300 hover:underline">
          <Wrench size={12} aria-hidden />
          <span>{d.repair.title}</span>
          <Badge tone={statusTone[d.repair.status]}>{t(`repairs:statuses.${d.repair.status}`)}</Badge>
        </Link>
      )}
      {d.repair_id === null && canMakeRepair && (
        <Button onClick={() => { makeRepair.mutate() }} disabled={makeRepair.isPending}>
          <Wrench size={15} />
          {t('defects.createRepair')}
        </Button>
      )}
      {makeRepair.isError && <ErrorBanner message={errorText(makeRepair.error)} />}
    </li>
  )
}
