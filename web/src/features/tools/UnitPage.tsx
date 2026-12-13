import { useState } from 'react'
import { useNavigate, useParams } from 'react-router'
import { useTranslation } from 'react-i18next'
import { Pencil, Plus, Trash2 } from 'lucide-react'
import { useErrorText } from '../../lib/errors'
import { useCan } from '../../lib/permissions'
import { Button } from '../../components/Button'
import { Card, ErrorBanner, Loading, PageHeader } from '../../components/ui'
import { isGone, useToolUnit } from './hooks'
import { Breadcrumb, GonePanel, PrintLabelLinks, ToolList, toolPaths, unitKindIcon } from './parts'
import { CompartmentDialog, DeleteStorageDialog, UnitDialog, type Cell } from './StorageDialogs'
import { ToolFormDialog } from './ToolFormDialog'
import { emptyCells, UnitGrid } from './UnitGrid'

/** A storage unit laid out as its grid, with the tools stored on it directly; also the target of its QR label. */
export function UnitPage() {
  const { t } = useTranslation(['tools', 'common'])
  const id = Number(useParams().id)
  const navigate = useNavigate()
  const errorText = useErrorText()
  const canWrite = useCan('tools.write')
  const canDelete = useCan('tools.delete')
  const query = useToolUnit(id)
  const [editing, setEditing] = useState(false)
  const [deleting, setDeleting] = useState(false)
  // The cell a new compartment starts at; null while the dialog is closed.
  const [addingAt, setAddingAt] = useState<Cell | null>(null)
  const [addingTool, setAddingTool] = useState(false)

  if (query.isPending) return <Loading />
  if (query.isError) return isGone(query.error) ? <GonePanel /> : <ErrorBanner message={errorText(query.error)} onRetry={() => void query.refetch()} />
  const { unit, location, compartments, tools } = query.data
  const Icon = unitKindIcon[unit.kind]

  return (
    <div className="space-y-6">
      <div>
        <Breadcrumb items={[{ label: location.name, to: toolPaths.location(location.id) }, { label: unit.name }]} />
        <PageHeader
          title={
            <span className="inline-flex items-center gap-2">
              <Icon size={22} aria-hidden className="shrink-0 text-sky-300" />
              <span className="[overflow-wrap:anywhere]">{unit.name}</span>
            </span>
          }
          subtitle={`${t(`unitKinds.${unit.kind}`)} · ${t('layout', { columns: unit.columns, rows: unit.rows })} · ${t('toolCount', { count: unit.tool_count })}`}
          actions={
            <>
              <PrintLabelLinks level="unit" id={unit.id} />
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
        {unit.notes && <p className="-mt-3 whitespace-pre-line text-sm text-zinc-300">{unit.notes}</p>}
      </div>

      <Card
        title={t('sections.grid')}
        actions={canWrite && (
          <Button size="sm" onClick={() => { setAddingAt(emptyCells(unit.columns, unit.rows, compartments)[0] ?? { col: 0, row: 0 }) }}>
            <Plus size={15} aria-hidden />
            {t('actions.addCompartment')}
          </Button>
        )}
      >
        <UnitGrid unit={unit} compartments={compartments} onAddAt={canWrite ? setAddingAt : undefined} />
      </Card>

      <section className="space-y-3">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <h2 className="text-sm font-semibold text-zinc-200">{t('sections.onUnit')}</h2>
          {canWrite && (
            <Button size="sm" onClick={() => { setAddingTool(true) }}>
              <Plus size={15} aria-hidden />
              {t('actions.addToolHere')}
            </Button>
          )}
        </div>
        {tools.length === 0 ? <p className="text-sm text-zinc-400">{t('noTools')}</p> : <ToolList tools={tools} label={t('sections.onUnit')} />}
      </section>

      <UnitDialog open={editing} onClose={() => { setEditing(false) }} unit={unit} locationId={unit.location_id} />
      <CompartmentDialog open={addingAt !== null} onClose={() => { setAddingAt(null) }} unitId={unit.id} cell={addingAt ?? undefined} />
      <ToolFormDialog open={addingTool} onClose={() => { setAddingTool(false) }} place={{ locationId: location.id, unitId: unit.id }} />
      <DeleteStorageDialog
        open={deleting}
        onClose={() => { setDeleting(false) }}
        kind="unit"
        name={unit.name}
        toolCount={unit.tool_count}
        path={`/tool-units/${String(unit.id)}`}
        onDeleted={() => void navigate(toolPaths.location(location.id), { replace: true })}
      />
    </div>
  )
}
