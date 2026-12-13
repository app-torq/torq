import { useState } from 'react'
import { Link, useNavigate } from 'react-router'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { ChevronRight, ClipboardCheck, Pencil, Plus, Trash2 } from 'lucide-react'
import { deleteInspectionType, listInspectionTypes, listInspections } from '../../lib/api'
import { queryKeys } from '../../lib/queryKeys'
import { useFormat } from '../../lib/useFormat'
import { useErrorText } from '../../lib/errors'
import { canOn } from '../../lib/permissions'
import type { Inspection, InspectionType, Vehicle } from '../../lib/types'
import { NotFoundPage } from '../../app/NotFoundPage'
import { Button, IconButton } from '../../components/Button'
import { ConfirmDialog } from '../../components/Dialog'
import { Badge, EmptyState, ErrorBanner, Loading } from '../../components/ui'
import { useVehicleContext } from '../vehicles/VehicleDetailLayout'
import { todayISO } from '../repairs/WorkLogSection'
import { InspectionFormDialog } from './InspectionFormDialog'
import { TypeDialog } from './TypeDialog'
import { ResultBadge, dueState, dueTone, invalidateInspections } from './shared'

/** Vehicle Inspections tab (#186): the user's inspection types and the inspections, newest first. Shown only while inspections are on. */
export function InspectionsPage() {
  const vehicle = useVehicleContext()
  if (vehicle.inspection_tracking !== true) return <NotFoundPage />
  return <InspectionsTab vehicle={vehicle} />
}

type TypeDialogState = { type?: InspectionType } | null
type RecordState = { typeId?: number } | null

function InspectionsTab({ vehicle }: { vehicle: Vehicle }) {
  const { t } = useTranslation('inspections')
  const errorText = useErrorText()
  const navigate = useNavigate()
  const canWrite = canOn(vehicle, 'inspections.write')
  const [typeDialog, setTypeDialog] = useState<TypeDialogState>(null)
  const [recording, setRecording] = useState<RecordState>(null)
  const [deleting, setDeleting] = useState<InspectionType | null>(null)

  const types = useQuery({ queryKey: queryKeys.inspectionTypes(vehicle.id), queryFn: () => listInspectionTypes(vehicle.id) })
  const inspections = useQuery({ queryKey: queryKeys.inspections(vehicle.id), queryFn: () => listInspections(vehicle.id) })

  if (types.isPending || inspections.isPending) return <Loading />
  if (types.isError) return <ErrorBanner message={errorText(types.error)} onRetry={() => void types.refetch()} />
  if (inspections.isError) return <ErrorBanner message={errorText(inspections.error)} onRetry={() => void inspections.refetch()} />

  const typeList = types.data
  const items = inspections.data
  const byId = new Map(items.map((i) => [i.id, i]))

  const addTypeButton = canWrite ? (
    <Button onClick={() => { setTypeDialog({}) }}>
      <Plus size={15} />
      {t('types.add')}
    </Button>
  ) : undefined

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h2 className="text-base font-semibold text-zinc-100">{t('title')}</h2>
          <p className="text-sm text-zinc-400">{t('intro')}</p>
        </div>
        {typeList.length > 0 && (
          <div className="flex flex-wrap gap-2">
            {addTypeButton}
            {canWrite && (
              <Button variant="primary" onClick={() => { setRecording({}) }}>
                <ClipboardCheck size={15} />
                {t('record')}
              </Button>
            )}
          </div>
        )}
      </div>

      {typeList.length === 0 ? (
        <EmptyState title={t('types.empty')} action={addTypeButton} />
      ) : (
        <ul aria-label={t('types.label')} className="grid grid-cols-1 gap-3 md:grid-cols-2">
          {typeList.map((type) => (
            <TypeCard
              key={type.id}
              vehicle={vehicle}
              type={type}
              latest={type.latest_inspection_id !== null ? byId.get(type.latest_inspection_id) : undefined}
              onRecord={() => { setRecording({ typeId: type.id }) }}
              onEdit={() => { setTypeDialog({ type }) }}
              onDelete={() => { setDeleting(type) }}
            />
          ))}
        </ul>
      )}

      {typeList.length > 0 && (
        <section aria-label={t('list.label')} className="space-y-2">
          <h3 className="text-sm font-semibold text-zinc-200">{t('list.label')}</h3>
          {items.length === 0 ? (
            <p className="text-sm text-zinc-400">{t('list.empty')}</p>
          ) : (
            <ul className="space-y-2">
              {items.map((i) => <InspectionRow key={i.id} vehicle={vehicle} inspection={i} />)}
            </ul>
          )}
        </section>
      )}

      {typeDialog && <TypeDialog vehicle={vehicle} {...(typeDialog.type ? { type: typeDialog.type } : {})} onClose={() => { setTypeDialog(null) }} />}
      {recording && (
        <InspectionFormDialog
          onClose={() => { setRecording(null) }}
          vehicle={vehicle}
          types={typeList}
          {...(recording.typeId !== undefined ? { typeId: recording.typeId } : {})}
          onSaved={(i) => void navigate(`/vehicles/${String(vehicle.id)}/inspections/${String(i.id)}`)}
        />
      )}
      <DeleteTypeDialog type={deleting} count={deleting ? items.filter((i) => i.inspection_type_id === deleting.id).length : 0} onClose={() => { setDeleting(null) }} />
    </div>
  )
}

interface TypeCardProps {
  vehicle: Vehicle
  type: InspectionType
  latest: Inspection | undefined
  onRecord: () => void
  onEdit: () => void
  onDelete: () => void
}

function TypeCard({ vehicle, type, latest, onRecord, onEdit, onDelete }: TypeCardProps) {
  const { t } = useTranslation('inspections')
  const fmt = useFormat()
  const canWrite = canOn(vehicle, 'inspections.write')
  const canDelete = canOn(vehicle, 'inspections.delete')
  const state = dueState(type, todayISO())
  return (
    <li aria-label={type.name} className="space-y-3 rounded-lg border border-zinc-800 bg-zinc-900 p-4">
      <div className="flex flex-wrap items-start justify-between gap-2">
        <div className="min-w-0">
          <div className="font-medium text-zinc-100">{type.name}</div>
          <div className="text-xs text-zinc-400">{t('types.every', { count: type.interval_months })}</div>
        </div>
        <div className="flex items-center gap-1">
          {canWrite && (
            <IconButton aria-label={t('types.editNamed', { name: type.name })} title={t('types.edit')} onClick={onEdit}>
              <Pencil size={15} />
            </IconButton>
          )}
          {canDelete && (
            <IconButton aria-label={t('types.deleteNamed', { name: type.name })} title={t('types.delete')} onClick={onDelete}>
              <Trash2 size={15} />
            </IconButton>
          )}
        </div>
      </div>
      <dl className="space-y-1 text-sm">
        <div className="flex flex-wrap items-center gap-2">
          <dt className="text-zinc-400">{t('nextDue')}</dt>
          <dd className="flex flex-wrap items-center gap-2 tabular-nums text-zinc-100">
            {type.next_due_date !== null ? fmt.date(type.next_due_date) : '—'}
            {state && state !== 'upcoming' && <Badge tone={dueTone[state]}>{t(`due.${state}`)}</Badge>}
          </dd>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <dt className="text-zinc-400">{t('latest')}</dt>
          <dd className="flex flex-wrap items-center gap-2 tabular-nums text-zinc-100">
            {latest ? (
              <>
                <Link className="text-sky-300 hover:underline" to={`/vehicles/${String(vehicle.id)}/inspections/${String(latest.id)}`}>{fmt.date(latest.inspection_date)}</Link>
                <ResultBadge result={latest.result} />
              </>
            ) : t('never')}
          </dd>
        </div>
      </dl>
      {canWrite && (
        <Button size="sm" onClick={onRecord}>
          <ClipboardCheck size={15} />
          {t('record')}
        </Button>
      )}
    </li>
  )
}

function InspectionRow({ vehicle, inspection: i }: { vehicle: Vehicle; inspection: Inspection }) {
  const { t } = useTranslation('inspections')
  const fmt = useFormat()
  return (
    <li>
      <Link
        to={`/vehicles/${String(vehicle.id)}/inspections/${String(i.id)}`}
        className="focus-ring flex items-center justify-between gap-3 rounded-lg border border-zinc-800 bg-zinc-900 px-4 py-3 hover:border-zinc-700"
      >
        <div className="min-w-0 space-y-1.5 text-sm">
          <div className="flex flex-wrap items-baseline gap-x-3 gap-y-1">
            <span className="font-medium tabular-nums text-zinc-100">{fmt.date(i.inspection_date)}</span>
            <span className="text-zinc-200">{i.inspection_type_name}</span>
            {vehicle.has_odometer && i.odometer_km !== null && (
              <span className="tabular-nums text-zinc-400">{fmt.distance(i.odometer_km, vehicle.odometer_unit)}</span>
            )}
          </div>
          <div className="flex flex-wrap items-center gap-1.5">
            <ResultBadge result={i.result} />
            {i.defects.length > 0 && <Badge>{t('defects.count', { count: i.defects.length })}</Badge>}
          </div>
        </div>
        <ChevronRight size={16} className="shrink-0 text-zinc-500" aria-hidden />
      </Link>
    </li>
  )
}

function DeleteTypeDialog({ type, count, onClose }: { type: InspectionType | null; count: number; onClose: () => void }) {
  const { t } = useTranslation('inspections')
  const qc = useQueryClient()
  const errorText = useErrorText()
  const remove = useMutation({
    mutationFn: (id: number) => deleteInspectionType(id),
    onSuccess: async () => { onClose(); await invalidateInspections(qc) },
  })
  return (
    <ConfirmDialog
      open={type !== null}
      title={t('types.deleteTitle')}
      body={count > 0 ? t('types.deleteBodyInspections', { name: type?.name ?? '', count }) : t('types.deleteBody', { name: type?.name ?? '' })}
      confirmLabel={t('common:actions.delete')}
      danger
      busy={remove.isPending}
      error={remove.isError ? errorText(remove.error) : undefined}
      onConfirm={() => { if (type) remove.mutate(type.id) }}
      onClose={() => { onClose(); remove.reset() }}
    />
  )
}
