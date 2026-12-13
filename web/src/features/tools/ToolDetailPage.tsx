import { useState } from 'react'
import { Link, useNavigate, useParams } from 'react-router'
import { useTranslation } from 'react-i18next'
import { useMutation } from '@tanstack/react-query'
import { Pencil, Trash2 } from 'lucide-react'
import { api } from '../../lib/api'
import { useErrorText } from '../../lib/errors'
import { useCan } from '../../lib/permissions'
import { useFormat } from '../../lib/useFormat'
import type { Tool } from '../../lib/types'
import { Button } from '../../components/Button'
import { ConfirmDialog } from '../../components/Dialog'
import { RichText } from '../../components/RichText'
import { Badge, Card, DefinitionList, ErrorBanner, Loading, PageHeader } from '../../components/ui'
import { statusTone } from '../repairs/hooks'
import { isGone, useInvalidateTools, useTool, useToolSize } from './hooks'
import { Breadcrumb, GonePanel, PlaceLinks, ToolStatusBadge, toolPaths, type Crumb } from './parts'
import { ToolFormDialog } from './ToolFormDialog'

/** The breadcrumb of a tool: its storage levels, or "Not stored". */
function placeCrumbs(tool: Tool, notStored: string): Crumb[] {
  const p = tool.place
  const out: Crumb[] = []
  if (p.location) out.push({ label: p.location.name, to: toolPaths.location(p.location.id) })
  if (p.unit) out.push({ label: p.unit.name, to: toolPaths.unit(p.unit.id) })
  if (p.compartment) out.push({ label: p.compartment.name, to: toolPaths.compartment(p.compartment.id) })
  if (out.length === 0) out.push({ label: notStored, to: '/tools?stored=false' })
  return [...out, { label: tool.name }]
}

/** Where to go after deleting a tool: the level it was stored in. */
function placePath(tool: Tool): string {
  const p = tool.place
  if (p.compartment) return toolPaths.compartment(p.compartment.id)
  if (p.unit) return toolPaths.unit(p.unit.id)
  return '/tools'
}

/** A tool: its details, place, status and the repair projects that need it. */
export function ToolDetailPage() {
  const { t } = useTranslation(['tools', 'common', 'repairs'])
  const id = Number(useParams().id)
  const navigate = useNavigate()
  const errorText = useErrorText()
  const fmt = useFormat()
  const size = useToolSize()
  const canWrite = useCan('tools.write')
  const canDelete = useCan('tools.delete')
  const refresh = useInvalidateTools()
  const query = useTool(id)
  const [editing, setEditing] = useState(false)
  const [deleting, setDeleting] = useState(false)
  const remove = useMutation({
    mutationFn: (toolId: number) => api.del(`/tools/${String(toolId)}`),
  })

  if (query.isPending) return <Loading />
  if (query.isError) return isGone(query.error) ? <GonePanel tool /> : <ErrorBanner message={errorText(query.error)} onRetry={() => void query.refetch()} />
  const { tool, repairs } = query.data
  const none = t('common:state.none')

  const confirmDelete = () => {
    remove.mutate(tool.id, {
      onSuccess: () => {
        void navigate(placePath(tool), { replace: true })
        void refresh()
      },
    })
  }

  return (
    <div className="space-y-6">
      <div>
        <Breadcrumb items={placeCrumbs(tool, t('notStored'))} />
        <PageHeader
          title={<span className="[overflow-wrap:anywhere]">{tool.name}</span>}
          subtitle={tool.category || undefined}
          actions={
            <>
              {canWrite && (
                <Button onClick={() => { setEditing(true) }}>
                  <Pencil size={15} aria-hidden />
                  {t('common:actions.edit')}
                </Button>
              )}
              {canDelete && (
                <Button variant="danger" onClick={() => { remove.reset(); setDeleting(true) }}>
                  <Trash2 size={15} aria-hidden />
                  {t('common:actions.delete')}
                </Button>
              )}
            </>
          }
        />
      </div>

      <Card title={t('sections.details')}>
        <DefinitionList
          items={[
            { label: t('fields.status'), value: <ToolStatusBadge status={tool.status} person={tool.status_person} date={tool.status_date} showAvailable /> },
            { label: t('fields.place'), value: <PlaceLinks place={tool.place} /> },
            { label: t('fields.size'), value: tool.size_mm !== null ? <span className="tabular-nums">{size(tool.size_mm, tool.standard)}</span> : none },
            { label: t('fields.standard'), value: tool.standard ? t(`standards.${tool.standard}`) : none },
            { label: t('fields.powerSource'), value: tool.power_source ? t(`powerSources.${tool.power_source}`) : none },
            { label: t('fields.voltage'), value: tool.voltage_v !== null ? <span className="tabular-nums">{`${fmt.number(tool.voltage_v, { maxDecimals: 2 })} ${t('units.volt')}`}</span> : none },
            { label: t('fields.category'), value: tool.category || none },
            { label: t('fields.brand'), value: tool.brand || none },
            { label: t('fields.modelNumber'), value: tool.model_number || none },
            { label: t('fields.material'), value: tool.material || none },
          ]}
        />
        {tool.notes && (
          <div className="mt-4">
            <div className="text-xs uppercase tracking-wide text-zinc-400">{t('fields.notes')}</div>
            <RichText text={tool.notes} className="mt-1 text-sm text-zinc-100" />
          </div>
        )}
      </Card>

      {repairs.length > 0 && (
        <Card title={t('sections.repairs')}>
          <p className="mb-3 text-sm text-zinc-400">{t('repairsIntro')}</p>
          <ul className="space-y-2">
            {repairs.map((r) => (
              <li key={r.id} className="flex flex-wrap items-center gap-2">
                <Link to={`/repairs/${String(r.id)}`} className="focus-ring rounded text-sky-300 hover:underline [overflow-wrap:anywhere]">{r.title}</Link>
                <Badge tone={statusTone[r.status]}>{t(`repairs:statuses.${r.status}`)}</Badge>
              </li>
            ))}
          </ul>
        </Card>
      )}

      <ToolFormDialog open={editing} onClose={() => { setEditing(false) }} tool={tool} />
      <ConfirmDialog
        open={deleting}
        title={t('delete.tool')}
        body={t('delete.toolBody', { name: tool.name })}
        confirmLabel={t('common:actions.delete')}
        danger
        busy={remove.isPending}
        error={remove.isError ? errorText(remove.error) : undefined}
        onConfirm={confirmDelete}
        onClose={() => { setDeleting(false) }}
      />
    </div>
  )
}
