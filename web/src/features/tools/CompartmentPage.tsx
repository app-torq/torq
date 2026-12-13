import { useState } from 'react'
import { useNavigate, useParams } from 'react-router'
import { useTranslation } from 'react-i18next'
import { Pencil, Plus, Trash2 } from 'lucide-react'
import { useErrorText } from '../../lib/errors'
import { useCan } from '../../lib/permissions'
import { Button } from '../../components/Button'
import { ErrorBanner, Loading, PageHeader } from '../../components/ui'
import { isGone, useToolCompartment } from './hooks'
import { Breadcrumb, GonePanel, PrintLabelLinks, ToolList, toolPaths } from './parts'
import { CompartmentDialog, DeleteStorageDialog } from './StorageDialogs'
import { ToolFormDialog } from './ToolFormDialog'

/** A compartment and the tools in it; also the target of its QR label. */
export function CompartmentPage() {
  const { t } = useTranslation(['tools', 'common'])
  const id = Number(useParams().id)
  const navigate = useNavigate()
  const errorText = useErrorText()
  const canWrite = useCan('tools.write')
  const canDelete = useCan('tools.delete')
  const query = useToolCompartment(id)
  const [editing, setEditing] = useState(false)
  const [deleting, setDeleting] = useState(false)
  const [addingTool, setAddingTool] = useState(false)

  if (query.isPending) return <Loading />
  if (query.isError) return isGone(query.error) ? <GonePanel /> : <ErrorBanner message={errorText(query.error)} onRetry={() => void query.refetch()} />
  const { compartment, location, unit, tools } = query.data

  return (
    <div className="space-y-6">
      <div>
        <Breadcrumb
          items={[
            { label: location.name, to: toolPaths.location(location.id) },
            { label: unit.name, to: toolPaths.unit(unit.id) },
            { label: compartment.name },
          ]}
        />
        <PageHeader
          title={<span className="[overflow-wrap:anywhere]">{compartment.name}</span>}
          subtitle={`${t(`compartmentKinds.${compartment.kind}`)} · ${t('toolCount', { count: compartment.tool_count })}`}
          actions={
            <>
              {canWrite && (
                <Button variant="primary" onClick={() => { setAddingTool(true) }}>
                  <Plus size={15} aria-hidden />
                  {t('actions.addToolHere')}
                </Button>
              )}
              <PrintLabelLinks level="compartment" id={compartment.id} />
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
        {compartment.notes && <p className="-mt-3 whitespace-pre-line text-sm text-zinc-300">{compartment.notes}</p>}
      </div>

      {tools.length === 0 ? <p className="text-sm text-zinc-400">{t('noTools')}</p> : <ToolList tools={tools} label={t('sections.tools')} />}

      <CompartmentDialog open={editing} onClose={() => { setEditing(false) }} compartment={compartment} unitId={compartment.unit_id} />
      <ToolFormDialog
        open={addingTool}
        onClose={() => { setAddingTool(false) }}
        place={{ locationId: location.id, unitId: unit.id, compartmentId: compartment.id }}
      />
      <DeleteStorageDialog
        open={deleting}
        onClose={() => { setDeleting(false) }}
        kind="compartment"
        name={compartment.name}
        toolCount={compartment.tool_count}
        path={`/tool-compartments/${String(compartment.id)}`}
        onDeleted={() => void navigate(toolPaths.unit(unit.id), { replace: true })}
      />
    </div>
  )
}
