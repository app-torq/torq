import { useEffect, useRef, useState } from 'react'
import { Link, useSearchParams } from 'react-router'
import { useTranslation } from 'react-i18next'
import { useMutation } from '@tanstack/react-query'
import { ArrowDown, ArrowUp, Inbox, MapPin, Plus, Search, X } from 'lucide-react'
import { api } from '../../lib/api'
import { useErrorText } from '../../lib/errors'
import { useCan } from '../../lib/permissions'
import { useDebouncedValue } from '../../lib/useDebouncedValue'
import type { ToolLocationTree, ToolStatus } from '../../lib/types'
import { Button, IconButton } from '../../components/Button'
import { inputClass } from '../../components/Field'
import { EmptyState, ErrorBanner, Loading, PageHeader } from '../../components/ui'
import { useInvalidateTools, useToolSearch, useToolStorage } from './hooks'
import { moved, ToolList, toolPaths } from './parts'
import { LocationDialog } from './StorageDialogs'
import { ToolFormDialog } from './ToolFormDialog'
import { UnitCards } from './UnitCards'

type StatusFilter = Exclude<ToolStatus, 'available'>
const statusFilters: readonly StatusFilter[] = ['lent', 'borrowed', 'missing']

function readStatus(raw: string | null): StatusFilter | undefined {
  return statusFilters.find((s) => s === raw)
}

/**
 * The tool inventory: a search with a status filter, and without one the
 * storage tree, each location with its units as cards.
 */
export function ToolsPage() {
  const { t } = useTranslation(['tools', 'common'])
  const errorText = useErrorText()
  const canWrite = useCan('tools.write')
  const [params, setParams] = useSearchParams()
  const [addingLocation, setAddingLocation] = useState(false)
  const [addingTool, setAddingTool] = useState(false)

  const status = readStatus(params.get('status'))
  const unstored = params.get('stored') === 'false'
  const urlQ = params.get('q') ?? ''
  const [input, setInput] = useState(urlQ)
  const q = useDebouncedValue(input.trim(), 250)

  // The query last synced between box and URL; tells our own writes from outside changes.
  const syncedQ = useRef(urlQ)
  useEffect(() => {
    if (urlQ === syncedQ.current) return
    syncedQ.current = urlQ
    setInput(urlQ)
  }, [urlQ])
  // Keep the query in the URL, so going back from a tool shows the same results.
  useEffect(() => {
    if (q === syncedQ.current) return
    syncedQ.current = q
    setParams((prev) => {
      const next = new URLSearchParams(prev)
      if (q) next.set('q', q)
      else next.delete('q')
      return next
    }, { replace: true })
  }, [q, setParams])

  const setParam = (key: string, value: string | undefined) => {
    setParams((prev) => {
      const next = new URLSearchParams(prev)
      if (value) next.set(key, value)
      else next.delete(key)
      return next
    }, { replace: true })
  }

  const searching = q !== '' || status !== undefined || unstored
  const search = useToolSearch({ q: q || undefined, status, stored: unstored ? 'false' : undefined }, searching)
  const storage = useToolStorage()

  const actions = canWrite && (
    <>
      <Button onClick={() => { setAddingLocation(true) }}>
        <MapPin size={16} aria-hidden />
        {t('actions.addLocation')}
      </Button>
      <Button variant="primary" onClick={() => { setAddingTool(true) }}>
        <Plus size={16} aria-hidden />
        {t('actions.addTool')}
      </Button>
    </>
  )

  return (
    <div>
      <PageHeader title={t('title')} subtitle={t('intro')} actions={actions} />
      <div className="mb-4 flex flex-col gap-2 sm:flex-row sm:items-center">
        <div className="relative min-w-0 flex-1">
          <Search size={16} className="pointer-events-none absolute left-3 top-1/2 -translate-y-1/2 text-zinc-500" aria-hidden />
          <input
            type="search"
            aria-label={t('search.label')}
            placeholder={t('search.placeholder')}
            className={`${inputClass} pl-9 pr-10`}
            value={input}
            maxLength={200}
            onChange={(e) => { setInput(e.target.value) }}
          />
          {input && (
            <IconButton aria-label={t('search.clear')} className="absolute right-1 top-1/2 -translate-y-1/2" onClick={() => { setInput('') }}>
              <X size={16} />
            </IconButton>
          )}
        </div>
        <div role="group" aria-label={t('filter.label')} className="flex flex-wrap gap-1.5">
          {([undefined, ...statusFilters] as const).map((s) => {
            const active = s === status
            return (
              <button
                key={s ?? 'all'}
                type="button"
                aria-pressed={active}
                onClick={() => { setParam('status', s) }}
                className={`focus-ring h-8 rounded-full border px-3 text-sm ${active ? 'border-sky-500 bg-sky-500/15 text-sky-200' : 'border-zinc-700 bg-zinc-900 text-zinc-300 hover:bg-zinc-800'}`}
              >
                {t(`filter.${s ?? 'all'}`)}
              </button>
            )
          })}
        </div>
      </div>

      {unstored && (
        <div className="mb-4 flex flex-wrap items-center justify-between gap-2 rounded-lg border border-zinc-800 bg-zinc-900 px-4 py-3">
          <div>
            <h2 className="text-sm font-semibold text-zinc-100">{t('notStored')}</h2>
            <p className="text-sm text-zinc-400">{t('notStoredIntro')}</p>
          </div>
          <Button size="sm" onClick={() => { setParam('stored', undefined) }}>
            <X size={15} aria-hidden />
            {t('common:actions.clear')}
          </Button>
        </div>
      )}

      {searching ? (
        <>
          {search.isPending && <Loading />}
          {search.isError && <ErrorBanner message={errorText(search.error)} onRetry={() => void search.refetch()} />}
          {search.isSuccess && search.data.length === 0 && <EmptyState title={t('search.none')} />}
          {search.isSuccess && search.data.length > 0 && (
            <div className="space-y-2">
              <p className="text-sm text-zinc-400" role="status">{t('search.results', { count: search.data.length })}</p>
              <ToolList tools={search.data} showPlace label={t('search.label')} />
            </div>
          )}
        </>
      ) : (
        <>
          {storage.isPending && <Loading />}
          {storage.isError && <ErrorBanner message={errorText(storage.error)} onRetry={() => void storage.refetch()} />}
          {storage.isSuccess && (
            <StorageTree
              locations={storage.data.locations}
              unstoredCount={storage.data.unstored_count}
              onAddLocation={() => { setAddingLocation(true) }}
              onAddTool={() => { setAddingTool(true) }}
            />
          )}
        </>
      )}

      <LocationDialog open={addingLocation} onClose={() => { setAddingLocation(false) }} />
      <ToolFormDialog open={addingTool} onClose={() => { setAddingTool(false) }} />
    </div>
  )
}

interface StorageTreeProps {
  locations: ToolLocationTree[]
  unstoredCount: number
  onAddLocation: () => void
  onAddTool: () => void
}

/** Every location as a section with its units, in their order, and the tools not stored. */
function StorageTree({ locations, unstoredCount, onAddLocation, onAddTool }: StorageTreeProps) {
  const { t } = useTranslation('tools')
  const errorText = useErrorText()
  const canWrite = useCan('tools.write')
  const refresh = useInvalidateTools()
  const reorder = useMutation({
    mutationFn: (ids: number[]) => api.put('/tool-locations/order', { ids }),
    onSettled: refresh,
  })
  const move = (i: number, d: number) => {
    const ids = moved(locations.map((l) => l.id), i, d)
    if (ids) reorder.mutate(ids)
  }

  if (locations.length === 0 && unstoredCount === 0) {
    return (
      <EmptyState
        title={canWrite ? t('empty') : t('emptyReadOnly')}
        action={canWrite && (
          <div className="flex flex-wrap justify-center gap-2">
            <Button variant="primary" onClick={onAddLocation}>
              <MapPin size={16} aria-hidden />
              {t('actions.addLocation')}
            </Button>
            <Button onClick={onAddTool}>
              <Plus size={16} aria-hidden />
              {t('actions.addTool')}
            </Button>
          </div>
        )}
      />
    )
  }

  return (
    <div className="space-y-8">
      {reorder.isError && <ErrorBanner message={errorText(reorder.error)} />}
      {locations.map((l, i) => (
        <section key={l.id} aria-labelledby={`tool-location-${String(l.id)}`} className="space-y-3">
          <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
            <h2 id={`tool-location-${String(l.id)}`} className="text-lg font-semibold text-zinc-100">
              <Link to={toolPaths.location(l.id)} className="focus-ring rounded hover:underline [overflow-wrap:anywhere]">{l.name}</Link>
            </h2>
            <span className="text-sm text-zinc-400">{t('unitCount', { count: l.units.length })} · {t('toolCount', { count: l.tool_count })}</span>
            {canWrite && locations.length > 1 && (
              <span className="ml-auto flex gap-1">
                <IconButton aria-label={t('actions.moveUp', { name: l.name })} disabled={i === 0 || reorder.isPending} onClick={() => { move(i, -1) }}>
                  <ArrowUp size={14} />
                </IconButton>
                <IconButton aria-label={t('actions.moveDown', { name: l.name })} disabled={i === locations.length - 1 || reorder.isPending} onClick={() => { move(i, 1) }}>
                  <ArrowDown size={14} />
                </IconButton>
              </span>
            )}
          </div>
          {l.units.length === 0 ? <p className="text-sm text-zinc-400">{t('noUnits')}</p> : <UnitCards locationId={l.id} units={l.units} />}
        </section>
      ))}
      {unstoredCount > 0 && (
        <section className="space-y-3">
          <h2 className="text-lg font-semibold text-zinc-100">{t('notStored')}</h2>
          <Link
            to="/tools?stored=false"
            className="focus-ring flex max-w-sm items-center gap-3 rounded-lg border border-dashed border-zinc-700 bg-zinc-900 p-4 hover:border-zinc-600"
          >
            <Inbox size={22} aria-hidden className="shrink-0 text-zinc-400" />
            <span className="text-sky-300">{t('notStoredCount', { count: unstoredCount })}</span>
          </Link>
        </section>
      )}
    </div>
  )
}
