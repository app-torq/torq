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
import type { Accessory } from '../../lib/types'
import { Badge, Card, DefinitionList, ErrorBanner, Loading, PageHeader } from '../../components/ui'
import { Button } from '../../components/Button'
import { ConfirmDialog } from '../../components/Dialog'
import { AttachmentGallery } from '../../components/AttachmentGallery'
import { FileDrop } from '../../components/FileDrop'
import { FailedUploads, type FailedUpload } from '../../components/PendingAttachments'
import { BackLink } from '../../components/BackLink'
import { useVehicleContext } from '../vehicles/VehicleDetailLayout'
import { accessoryReading, accessoryRemovalReading } from './reading'
import { RichText } from '../../components/RichText'

export function AccessoryDetailPage() {
  const { accessoryId } = useParams()
  const id = Number(accessoryId)
  const vehicle = useVehicleContext()
  const { t } = useTranslation('accessories')
  const fmt = useFormat()
  const qc = useQueryClient()
  const navigate = useNavigate()
  const errorText = useErrorText()
  const seesCosts = useCan('costs.view')
  const seesAttachments = useCan('attachments.view')
  const [deleting, setDeleting] = useState(false)
  const failedUploads = (useLocation().state as { failedUploads?: FailedUpload[] } | null)?.failedUploads ?? []
  const back = `/vehicles/${vehicle.id}/accessories`

  const accessory = useQuery({
    queryKey: queryKeys.accessory(id),
    queryFn: () => api.get<{ accessory: Accessory }>(`/accessories/${id}`).then((r) => r.accessory),
  })
  const remove = useMutation({
    mutationFn: () => api.del(`/accessories/${id}`),
    onSuccess: async () => {
      qc.removeQueries({ queryKey: queryKeys.accessory(id) })
      await Promise.all([
        qc.invalidateQueries({ queryKey: queryKeys.accessories(vehicle.id) }),
        qc.invalidateQueries({ queryKey: ['accessories', 'all'] }),
      ])
      void navigate(back)
    },
  })

  if (accessory.isPending) return <Loading />
  if (accessory.isError) return <ErrorBanner message={errorText(accessory.error)} />
  const a = accessory.data
  const none = t('common:state.none')
  const canEdit = canOn(vehicle, 'accessories.write')
  const refresh = () => {
    void qc.invalidateQueries({ queryKey: queryKeys.accessory(id) })
  }
  const date = (d: string | null) => (d ? fmt.date(d) : none)
  const money = (c: number | null) => (c === null ? none : <span className="tabular-nums">{fmt.money(c)}</span>)

  return (
    <div className="space-y-6">
      <BackLink fallback={back} />
      <PageHeader
        title={a.name}
        subtitle={[a.manufacturer, a.model].filter(Boolean).join(' ') || undefined}
        actions={
          <>
            {canEdit && (
              <Link to={`${back}/${a.id}/edit`} className="focus-ring inline-flex h-10 items-center gap-2 rounded-md border border-zinc-700 bg-zinc-900 px-4 text-sm hover:bg-zinc-800">
                <Pencil size={15} />
                {t('common:actions.edit')}
              </Link>
            )}
            {canOn(vehicle, 'accessories.delete') && (
              <Button variant="danger" onClick={() => { setDeleting(true) }}>
                <Trash2 size={15} />
                {t('common:actions.delete')}
              </Button>
            )}
          </>
        }
      />
      <Card>
        <DefinitionList
          items={[
            { label: t('fields.partNumber'), value: a.part_number ? <span className="font-mono text-xs">{a.part_number}</span> : none },
            { label: t('fields.supplier'), value: a.supplier || none },
            { label: t('fields.purchasedOn'), value: date(a.purchased_on) },
            { label: t('fields.installedOn'), value: date(a.installed_on) },
            { label: t('fields.reading'), value: <span className="tabular-nums">{accessoryReading(fmt, vehicle, a) || none}</span> },
            ...(a.removed_on ? [
              { label: t('fields.removedOn'), value: date(a.removed_on) },
              ...(accessoryRemovalReading(fmt, vehicle, a) ? [{ label: t('fields.removedReading'), value: <span className="tabular-nums">{accessoryRemovalReading(fmt, vehicle, a)}</span> }] : []),
            ] : []),
            {
              label: t('fields.warrantyUntil'),
              value: a.warranty_until
                ? <span className="inline-flex items-center gap-2">{fmt.date(a.warranty_until)}{a.warranty_expired && <Badge tone="amber">{t('expired')}</Badge>}</span>
                : none,
            },
            ...(seesCosts
              ? [
                  { label: t('fields.partCost'), value: money(a.part_cost_cents) },
                  { label: t('fields.installationCost'), value: money(a.installation_cost_cents) },
                  { label: t('fields.totalCost'), value: <span className="tabular-nums">{fmt.money(a.total_cents)}</span> },
                  ...(a.refund_cents !== null ? [{ label: t('fields.refund'), value: <span className="tabular-nums">{fmt.money(a.refund_cents)}</span> }] : []),
                ]
              : []),
          ]}
        />
        {a.notes && <RichText text={a.notes} className="mt-4 border-t border-zinc-800 pt-4 text-sm text-zinc-300" />}
      </Card>
      <FailedUploads failed={failedUploads} />
      {seesAttachments && (
        <Card title={t('attachments')}>
          <div className="space-y-4">
            <p className="text-sm text-zinc-400">{t('attachmentsHint')}</p>
            <AttachmentGallery items={a.attachments ?? []} onChanged={refresh} readOnly={!canEdit} />
            {canEdit && <FileDrop path={`/accessories/${a.id}/attachments`} onUploaded={refresh} />}
          </div>
        </Card>
      )}
      <ConfirmDialog
        open={deleting}
        title={t('deleteTitle', { name: a.name })}
        body={t('deleteBody')}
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
