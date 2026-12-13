import { useEffect, useMemo, useRef, useState, type KeyboardEvent } from 'react'
import { useNavigate } from 'react-router'
import { useTranslation } from 'react-i18next'
import { ChevronRight, Search, type LucideIcon } from 'lucide-react'
import { useFormat } from '../lib/useFormat'
import { useDebouncedValue } from '../lib/useDebouncedValue'
import { vehicleName, type SearchHit, type SearchKind, type Vehicle } from '../lib/types'
import { Dialog } from '../components/Dialog'
import { inputClass } from '../components/Field'
import { useVehicles } from '../features/vehicles/hooks'
import { VehicleReadingUpdate } from '../features/vehicles/VehicleReadingUpdate'
import { currentReading } from '../features/vehicles/readings'
import { DEFAULT_SEARCH_KINDS, unfilteredSearchKinds, useGarageSearch } from '../features/search/hooks'
import { HighlightExcerpt, searchHitPath } from '../features/search/highlight'
import { quickActions, type QuickActionDef } from './paletteActions'
import { useSession } from './session'
import { canOn, garagePermissions, useIsAdmin, userCan } from '../lib/permissions'

const SEARCH_KINDS: SearchKind[] = [...DEFAULT_SEARCH_KINDS, 'library']

/** Opens the palette on Ctrl/⌘+K. */
export function useQuickActionsHotkey(open: () => void) {
  useEffect(() => {
    const onKey = (e: globalThis.KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'k') {
        e.preventDefault()
        open()
      }
    }
    window.addEventListener('keydown', onKey)
    return () => { window.removeEventListener('keydown', onKey) }
  }, [open])
}

/** Which actions the user may run, and for which vehicles; shared by the palette and the "New" button. */
export function useAllowedQuickActions() {
  const allVehicles = useVehicles('false')
  const isAdmin = useIsAdmin()
  const user = useSession().user
  const granted = user.permissions
  // Per-vehicle actions are offered for the vehicles that allow them.
  const allowedFor = (a: QuickActionDef) => (allVehicles.data?.items ?? []).filter((v) => canOn(v, a.permission))
  const allowed = (a: QuickActionDef) =>
    (a.sees === undefined || userCan(user, a.sees)) &&
    (garagePermissions.includes(a.permission) ? isAdmin || (granted?.includes(a.permission) ?? false) : allowedFor(a).length > 0)
  return { allVehicles, allowed, allowedFor }
}

/** "all" is the Ctrl/⌘+K palette with garage search; "new" lists only the actions that start a new record. */
export type QuickActionsMode = 'all' | 'new'

export function QuickActions({ open, onClose, mode = 'all' }: { open: boolean; onClose: () => void; mode?: QuickActionsMode }) {
  const { t } = useTranslation()
  return (
    <Dialog open={open} onClose={onClose} title={mode === 'new' ? t('actions.new') : t('actions.quickActions')} wide>
      {open && <Palette key={mode} onClose={onClose} mode={mode} />}
    </Dialog>
  )
}

type Step = { kind: 'actions' } | { kind: 'vehicle'; action: QuickActionDef } | { kind: 'odometer'; vehicle: Vehicle }

type PaletteItem =
  | { kind: 'action'; key: string; label: string; icon: LucideIcon | undefined; run: () => void }
  | { kind: 'hit'; key: string; hit: SearchHit; run: () => void }
  | { kind: 'showAll'; key: string; label: string; run: () => void }

function Palette({ onClose, mode }: { onClose: () => void; mode: QuickActionsMode }) {
  const { t } = useTranslation(['common', 'search', 'library'])
  const { user } = useSession()
  const fmt = useFormat()
  const navigate = useNavigate()
  const { allVehicles, allowed, allowedFor } = useAllowedQuickActions()
  const [step, setStep] = useState<Step>({ kind: 'actions' })
  const [query, setQuery] = useState('')
  const [active, setActive] = useState(0)
  const inputRef = useRef<HTMLInputElement>(null)

  // Focus after Dialog's useLayoutEffect calls showModal(); React's autoFocus runs while <dialog> is still closed.
  // The "New" menu is mostly tapped: it shows the input only for picking a vehicle, so the on-screen keyboard stays down.
  const showInput = mode === 'all' || step.kind === 'vehicle'
  useEffect(() => {
    if (showInput) inputRef.current?.focus()
  }, [showInput])

  const trimmedQuery = query.trim()
  const debouncedQuery = useDebouncedValue(query, 200)
  const searching = mode === 'all' && step.kind === 'actions'
  const search = useGarageSearch(debouncedQuery, { kinds: unfilteredSearchKinds(user), limit: 5, enabled: searching })
  const showSearch = searching && trimmedQuery.length >= 2
  const hits = useMemo(() => (showSearch ? (search.data?.items ?? []) : []), [showSearch, search.data])

  function choose(action: QuickActionDef) {
    if (!action.needsVehicle) {
      if (action.to) void navigate(action.to(null))
      onClose()
      return
    }
    const list = allowedFor(action)
    const only = list.length === 1 ? list[0] : undefined
    if (only) {
      pickVehicle(action, only)
      return
    }
    setStep({ kind: 'vehicle', action })
    setQuery('')
    setActive(0)
    inputRef.current?.focus()
  }

  function pickVehicle(action: QuickActionDef, v: Vehicle) {
    if (action.kind === 'odometer') {
      setStep({ kind: 'odometer', vehicle: v })
      return
    }
    if (action.to) void navigate(action.to(v.id))
    onClose()
  }

  const actionItems = useMemo(() => {
    const q = trimmedQuery.toLowerCase()
    if (step.kind === 'actions') {
      return quickActions
        .filter((a) => (mode === 'new' ? a.creates === true : true) && allowed(a))
        .map((a) => ({ kind: 'action' as const, key: `action:${a.id}`, label: t(a.labelKey), icon: a.icon, run: () => { choose(a) } }))
        .filter((i) => i.label.toLowerCase().includes(q))
    }
    if (step.kind === 'vehicle') {
      return allowedFor(step.action)
        .map((v) => ({ kind: 'action' as const, key: `vehicle:${v.id}`, label: `${vehicleName(v)} · ${currentReading(v, fmt, t)}`, icon: undefined, run: () => { pickVehicle(step.action, v) } }))
        .filter((i) => i.label.toLowerCase().includes(q))
    }
    return []
    // eslint-disable-next-line react-hooks/exhaustive-deps -- choose/pickVehicle are stable for this render
  }, [step, trimmedQuery, allVehicles.data, t, fmt, mode])

  const groupedHits = useMemo(() => {
    if (!showSearch || hits.length === 0) return []
    const byKind = new Map<SearchKind, { key: string; hit: SearchHit }[]>()
    hits.forEach((hit, i) => {
      const entry = { key: `hit:${hit.kind}:${hit.id}:${i}`, hit }
      const list = byKind.get(hit.kind)
      if (list) list.push(entry)
      else byKind.set(hit.kind, [entry])
    })
    return SEARCH_KINDS
      .map((kind) => ({ kind, items: byKind.get(kind) ?? [] }))
      .filter((g) => g.items.length > 0)
  }, [showSearch, hits])

  const flatItems = useMemo<PaletteItem[]>(() => {
    const list: PaletteItem[] = [...actionItems]
    if (showSearch) {
      for (const group of groupedHits) {
        for (const { key, hit } of group.items) {
          list.push({
            kind: 'hit',
            key,
            hit,
            run: () => {
              void navigate(searchHitPath(hit, debouncedQuery))
              onClose()
            },
          })
        }
      }
      list.push({
        kind: 'showAll',
        key: 'show-all',
        label: t('search:showAll', { query: trimmedQuery }),
        run: () => {
          void navigate(`/search?q=${encodeURIComponent(trimmedQuery)}`)
          onClose()
        },
      })
    }
    return list
  }, [actionItems, showSearch, groupedHits, navigate, onClose, t, trimmedQuery, debouncedQuery])

  const clampedActive = flatItems.length === 0 ? 0 : Math.min(active, flatItems.length - 1)
  const indexByKey = new Map(flatItems.map((it, idx) => [it.key, idx]))

  const onKeyDown = (e: KeyboardEvent<HTMLInputElement>) => {
    if (e.key === 'ArrowDown') {
      e.preventDefault()
      setActive((a) => {
        const cur = flatItems.length === 0 ? 0 : Math.min(a, flatItems.length - 1)
        return Math.min(cur + 1, Math.max(flatItems.length - 1, 0))
      })
    } else if (e.key === 'ArrowUp') {
      e.preventDefault()
      setActive((a) => {
        const cur = flatItems.length === 0 ? 0 : Math.min(a, flatItems.length - 1)
        return Math.max(cur - 1, 0)
      })
    } else if (e.key === 'Enter') {
      e.preventDefault()
      flatItems[clampedActive]?.run()
    }
  }

  if (step.kind === 'odometer') {
    return (
      <div className="space-y-3">
        <p className="text-sm text-zinc-400">{vehicleName(step.vehicle)}</p>
        <VehicleReadingUpdate vehicle={step.vehicle} onDone={onClose} autoFocus />
      </div>
    )
  }

  const showEmptyActions =
    (step.kind === 'vehicle' && actionItems.length === 0) ||
    (step.kind === 'actions' && !showSearch && actionItems.length === 0 && hits.length === 0 && !search.isFetching)
  const showAllItem = flatItems.find((it) => it.kind === 'showAll')

  return (
    <div className="space-y-2">
      {showInput && <input
        ref={inputRef}
        autoFocus
        className={inputClass}
        placeholder={step.kind === 'vehicle' ? t('quick.pickVehicle') : t('quick.placeholder')}
        aria-label={step.kind === 'vehicle' ? t('quick.pickVehicle') : t('quick.placeholder')}
        value={query}
        onChange={(e) => { setQuery(e.target.value); setActive(0) }}
        onKeyDown={onKeyDown}
      />}
      <ul role="listbox" className="max-h-96 overflow-y-auto">
        {showEmptyActions && <li className="px-3 py-2 text-sm text-zinc-400">{t('quick.noResults')}</li>}
        {actionItems.map((it) => {
          const idx = indexByKey.get(it.key) ?? -1
          return (
            <li key={it.key} role="option" aria-selected={idx === clampedActive}>
              <button
                type="button"
                onMouseEnter={() => { setActive(idx) }}
                onClick={it.run}
                className={`flex w-full items-center gap-3 rounded-md px-3 py-2 text-left text-sm ${idx === clampedActive ? 'bg-zinc-800 text-zinc-100' : 'text-zinc-300'}`}
              >
                {it.icon && <it.icon size={16} className="shrink-0 text-zinc-400" />}
                <span className="flex-1">{it.label}</span>
                <ChevronRight size={14} className="shrink-0 text-zinc-600" />
              </button>
            </li>
          )
        })}
        {showSearch && search.isFetching && hits.length === 0 && (
          <li className="px-3 py-2 text-sm text-zinc-400" role="status">{t('state.loading')}</li>
        )}
        {showSearch && !search.isFetching && search.isSuccess && hits.length === 0 && (
          <li className="px-3 py-2 text-sm text-zinc-400">{t('search:noResults')}</li>
        )}
        {showSearch && groupedHits.map((group) => (
          <li key={`group:${group.kind}`} role="presentation">
            <div className="px-3 pt-2.5 pb-1 text-xs font-medium uppercase tracking-wide text-zinc-400">
              {t(`search:kinds.${group.kind}`)}
            </div>
            <ul role="group" aria-label={t(`search:kinds.${group.kind}`)}>
              {group.items.map(({ key, hit }) => {
                const idx = indexByKey.get(key) ?? -1
                const item = flatItems[idx]
                return (
                  <li key={key} role="option" aria-selected={idx === clampedActive}>
                    <button
                      type="button"
                      onMouseEnter={() => { setActive(idx) }}
                      onClick={() => { item?.run() }}
                      className={`flex w-full items-center gap-3 rounded-md px-3 py-2 text-left text-sm ${idx === clampedActive ? 'bg-zinc-800 text-zinc-100' : 'text-zinc-300'}`}
                    >
                      <div className="min-w-0 flex-1 space-y-0.5">
                        <div className="flex items-baseline justify-between gap-2">
                          <span className="truncate font-medium text-zinc-100">{hit.title}</span>
                          <span className="shrink-0 text-xs text-zinc-400">
                            {hit.vehicle ? hit.vehicle.name : t('library:allVehicles')}
                            {hit.date ? ` · ${fmt.date(hit.date)}` : ''}
                            {hit.page !== undefined ? ` · ${t('library:search.page', { page: hit.page })}` : ''}
                          </span>
                        </div>
                        <div className="truncate text-xs text-zinc-400">
                          <span>{t(`search:fields.${hit.matched_field}`, { defaultValue: hit.matched_field })}</span>
                          {' · '}
                          <HighlightExcerpt text={hit.excerpt} query={debouncedQuery} />
                        </div>
                      </div>
                      <ChevronRight size={14} className="shrink-0 text-zinc-600" />
                    </button>
                  </li>
                )
              })}
            </ul>
          </li>
        ))}
        {showSearch && showAllItem && (() => {
          const idx = indexByKey.get(showAllItem.key) ?? -1
          return (
            <li key={showAllItem.key} role="option" aria-selected={idx === clampedActive} className="mt-1 border-t border-zinc-800 pt-1">
              <button
                type="button"
                onMouseEnter={() => { setActive(idx) }}
                onClick={showAllItem.run}
                className={`flex w-full items-center gap-3 rounded-md px-3 py-2 text-left text-sm ${idx === clampedActive ? 'bg-zinc-800 text-zinc-100' : 'text-zinc-300'}`}
              >
                <Search size={16} className="shrink-0 text-zinc-400" />
                <span className="flex-1 truncate">{showAllItem.label}</span>
                <ChevronRight size={14} className="shrink-0 text-zinc-600" />
              </button>
            </li>
          )
        })()}
      </ul>
      <p className="text-xs text-zinc-400">{t('quick.hint')}</p>
    </div>
  )
}
