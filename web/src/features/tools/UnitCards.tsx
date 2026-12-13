import { Link } from 'react-router'
import { useTranslation } from 'react-i18next'
import { useMutation } from '@tanstack/react-query'
import { ArrowDown, ArrowUp } from 'lucide-react'
import { api } from '../../lib/api'
import { useErrorText } from '../../lib/errors'
import { useCan } from '../../lib/permissions'
import type { ToolUnit } from '../../lib/types'
import { IconButton } from '../../components/Button'
import { ErrorBanner } from '../../components/ui'
import { useInvalidateTools } from './hooks'
import { moved, toolPaths, unitKindIcon } from './parts'

/**
 * A location's units as cards in a responsive grid, in their order; users
 * who may change the inventory move them with up/down buttons.
 */
export function UnitCards({ locationId, units }: { locationId: number; units: ToolUnit[] }) {
  const { t } = useTranslation('tools')
  const errorText = useErrorText()
  const canWrite = useCan('tools.write')
  const refresh = useInvalidateTools()
  const reorder = useMutation({
    mutationFn: (ids: number[]) => api.put(`/tool-locations/${String(locationId)}/units/order`, { ids }),
    onSettled: refresh,
  })
  const move = (i: number, d: number) => {
    const ids = moved(units.map((u) => u.id), i, d)
    if (ids) reorder.mutate(ids)
  }
  return (
    <div className="space-y-2">
      {reorder.isError && <ErrorBanner message={errorText(reorder.error)} />}
      <ul className="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-3">
        {units.map((u, i) => {
          const Icon = unitKindIcon[u.kind]
          return (
            <li key={u.id} className="flex items-stretch rounded-lg border border-zinc-800 bg-zinc-900 hover:border-zinc-700">
              <Link to={toolPaths.unit(u.id)} className="focus-ring flex min-w-0 flex-1 items-start gap-3 rounded-lg p-4">
                <Icon size={22} aria-hidden className="mt-0.5 shrink-0 text-sky-300" />
                <span className="min-w-0">
                  <span className="block font-medium text-zinc-100 [overflow-wrap:anywhere]">{u.name}</span>
                  <span className="block text-xs text-zinc-400">{t(`unitKinds.${u.kind}`)} · {t('layout', { columns: u.columns, rows: u.rows })}</span>
                  <span className="mt-1 block text-sm text-zinc-300">
                    {t('compartmentCount', { count: u.compartment_count })} · {t('toolCount', { count: u.tool_count })}
                  </span>
                </span>
              </Link>
              {canWrite && units.length > 1 && (
                <span className="flex flex-col justify-center border-l border-zinc-800 px-1">
                  <IconButton aria-label={t('actions.moveUp', { name: u.name })} disabled={i === 0 || reorder.isPending} onClick={() => { move(i, -1) }}>
                    <ArrowUp size={14} />
                  </IconButton>
                  <IconButton aria-label={t('actions.moveDown', { name: u.name })} disabled={i === units.length - 1 || reorder.isPending} onClick={() => { move(i, 1) }}>
                    <ArrowDown size={14} />
                  </IconButton>
                </span>
              )}
            </li>
          )
        })}
      </ul>
    </div>
  )
}
