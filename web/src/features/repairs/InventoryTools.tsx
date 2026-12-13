import { useState } from 'react'
import { Link } from 'react-router'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Plus, Trash2 } from 'lucide-react'
import { api } from '../../lib/api'
import { queryKeys } from '../../lib/queryKeys'
import { useCan } from '../../lib/permissions'
import { useErrorText } from '../../lib/errors'
import { useDebouncedValue } from '../../lib/useDebouncedValue'
import type { Repair, ToolSummary } from '../../lib/types'
import { IconButton } from '../../components/Button'
import { TextField } from '../../components/Field'
import { ErrorBanner } from '../../components/ui'
import { useToolSearch, useToolSize, invalidateTools } from '../tools/hooks'
import { PlaceLinks, ToolStatusBadge, toolPaths } from '../tools/parts'

function hasPlace(t: ToolSummary): boolean {
  return t.place.location !== null || t.place.unit !== null || t.place.compartment !== null
}

/** The inventory tools linked to a repair project, with a search to add more when editable. */
export function InventoryTools({ repair, canEdit }: { repair: Repair; canEdit: boolean }) {
  const { t } = useTranslation('repairs')
  const errorText = useErrorText()
  const size = useToolSize()
  const qc = useQueryClient()
  const seesTools = useCan('tools.view')
  const [input, setInput] = useState('')
  const q = useDebouncedValue(input.trim(), 250)
  const editable = canEdit && seesTools
  const search = useToolSearch({ q }, editable && q !== '')
  const save = useMutation({
    mutationFn: (ids: number[]) => api.put<{ tools: ToolSummary[] }>(`/repairs/${String(repair.id)}/tools`, { tool_ids: ids }),
    onSuccess: async (res) => {
      qc.setQueryData<Repair>(queryKeys.repair(repair.id), (old) => (old ? { ...old, tools: res.tools } : old))
      await Promise.all([qc.invalidateQueries({ queryKey: queryKeys.repair(repair.id) }), invalidateTools(qc)])
    },
  })

  if (!seesTools) return null
  if (repair.tools.length === 0 && !editable) return null
  const ids = repair.tools.map((tool) => tool.id)
  const matches = (search.data ?? []).filter((tool) => !ids.includes(tool.id))

  return (
    <div>
      <div className="text-xs uppercase tracking-wide text-zinc-400">{t('inventoryTools.title')}</div>
      {save.isError && <ErrorBanner message={errorText(save.error)} />}
      {repair.tools.length > 0 && (
        <ul className="mt-1 space-y-2">
          {repair.tools.map((tool) => (
            <li key={tool.id} className="flex items-start justify-between gap-2 text-sm">
              <div className="min-w-0 space-y-0.5">
                <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
                  <Link to={toolPaths.tool(tool.id)} className="focus-ring rounded font-medium text-zinc-100 hover:underline [overflow-wrap:anywhere]">{tool.name}</Link>
                  {tool.size_mm !== null && <span className="tabular-nums text-zinc-300">{size(tool.size_mm, tool.standard)}</span>}
                  <ToolStatusBadge status={tool.status} person={tool.status_person} />
                </div>
                <div className="text-zinc-400">
                  {tool.status === 'available' && hasPlace(tool) && <>{t('inventoryTools.owned')} — </>}
                  <PlaceLinks place={tool.place} />
                </div>
              </div>
              {editable && (
                <IconButton
                  aria-label={t('inventoryTools.remove', { name: tool.name })}
                  disabled={save.isPending}
                  onClick={() => { save.mutate(ids.filter((x) => x !== tool.id)) }}
                >
                  <Trash2 size={14} />
                </IconButton>
              )}
            </li>
          ))}
        </ul>
      )}
      {editable && (
        <div className="mt-2 space-y-1">
          <TextField label={t('inventoryTools.add')} value={input} onChange={setInput} placeholder={t('inventoryTools.searchPlaceholder')} />
          {q !== '' && search.isSuccess && matches.length === 0 && <p className="text-sm text-zinc-400">{t('inventoryTools.noMatches')}</p>}
          {matches.length > 0 && (
            <ul className="divide-y divide-zinc-800 rounded border border-zinc-800">
              {matches.map((tool) => (
                <li key={tool.id} className="flex items-center justify-between gap-2 px-2 py-1 text-sm">
                  <div className="min-w-0">
                    <span className="text-zinc-100">{tool.name}</span>
                    {tool.size_mm !== null && <span className="ml-2 tabular-nums text-zinc-300">{size(tool.size_mm, tool.standard)}</span>}
                    <div className="text-zinc-400"><PlaceLinks place={tool.place} /></div>
                  </div>
                  <IconButton
                    aria-label={t('inventoryTools.addTool', { name: tool.name })}
                    disabled={save.isPending}
                    onClick={() => { save.mutate([...ids, tool.id]); setInput('') }}
                  >
                    <Plus size={14} />
                  </IconButton>
                </li>
              ))}
            </ul>
          )}
        </div>
      )}
    </div>
  )
}
