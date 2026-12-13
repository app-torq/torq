import { useState } from 'react'
import { useNavigate, useParams } from 'react-router'
import { useTranslation } from 'react-i18next'
import { Pencil, Plus, Trash2 } from 'lucide-react'
import { useErrorText } from '../../lib/errors'
import { useCan } from '../../lib/permissions'
import { Button } from '../../components/Button'
import { EmptyState, ErrorBanner, Loading, PageHeader } from '../../components/ui'
import { isGone, useToolLocation } from './hooks'
import { Breadcrumb, GonePanel, PrintLabelLinks } from './parts'
import { DeleteStorageDialog, LocationDialog, UnitDialog } from './StorageDialogs'
import { UnitCards } from './UnitCards'

/** A storage location with its units; also the target of the location's QR label. */
export function LocationPage() {
  const { t } = useTranslation(['tools', 'common'])
  const id = Number(useParams().id)
  const navigate = useNavigate()
  const errorText = useErrorText()
  const canWrite = useCan('tools.write')
  const canDelete = useCan('tools.delete')
  const query = useToolLocation(id)
  const [editing, setEditing] = useState(false)
  const [adding, setAdding] = useState(false)
  const [deleting, setDeleting] = useState(false)

  if (query.isPending) return <Loading />
  if (query.isError) return isGone(query.error) ? <GonePanel /> : <ErrorBanner message={errorText(query.error)} onRetry={() => void query.refetch()} />
  const { location, units } = query.data

  return (
    <div className="space-y-6">
      <div>
        <Breadcrumb items={[{ label: location.name }]} />
        <PageHeader
          title={location.name}
          subtitle={`${t('unitCount', { count: location.unit_count })} · ${t('toolCount', { count: location.tool_count })}`}
          actions={
            <>
              {canWrite && (
                <Button variant="primary" onClick={() => { setAdding(true) }}>
                  <Plus size={15} aria-hidden />
                  {t('actions.addUnit')}
                </Button>
              )}
              <PrintLabelLinks level="location" id={location.id} />
              {canWrite && (
                <Button onClick={() => { setEditing(true) }}>
                  <Pencil size={15} aria-hidden />
                  {t('common:actions.edit')}
                </Button>
              )}
              {canDelete && (
                <Button variant="danger" onClick={() => { setDeleting(true) }}>
                  <Trash2 size={15} aria-hidden />
                  {t('common:actions.delete')}
                </Button>
              )}
            </>
          }
        />
        {location.notes && <p className="-mt-3 whitespace-pre-line text-sm text-zinc-300">{location.notes}</p>}
      </div>

      {units.length === 0 ? <EmptyState title={t('noUnits')} /> : <UnitCards locationId={location.id} units={units} />}

      <LocationDialog open={editing} onClose={() => { setEditing(false) }} location={location} />
      <UnitDialog open={adding} onClose={() => { setAdding(false) }} locationId={location.id} />
      <DeleteStorageDialog
        open={deleting}
        onClose={() => { setDeleting(false) }}
        kind="location"
        name={location.name}
        toolCount={location.tool_count}
        path={`/tool-locations/${String(location.id)}`}
        onDeleted={() => void navigate('/tools', { replace: true })}
      />
    </div>
  )
}
