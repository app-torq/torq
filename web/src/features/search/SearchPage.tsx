import { useEffect, useMemo, useRef, useState } from 'react'
import { Link, useSearchParams } from 'react-router'
import { useTranslation } from 'react-i18next'
import { Search, X } from 'lucide-react'
import { useSession } from '../../app/session'
import { IconButton } from '../../components/Button'
import { inputClass } from '../../components/Field'
import { Badge, EmptyState, ErrorBanner, Loading, PageHeader, type Tone } from '../../components/ui'
import { useErrorText } from '../../lib/errors'
import { userCan } from '../../lib/permissions'
import { vehicleName, type SearchKind } from '../../lib/types'
import { useFormat } from '../../lib/useFormat'
import { useVehicles } from '../vehicles/hooks'
import { HighlightExcerpt, searchHitPath } from './highlight'
import { DEFAULT_SEARCH_KINDS, unfilteredSearchKinds, useGarageSearch } from './hooks'

const ALL_KINDS: SearchKind[] = [...DEFAULT_SEARCH_KINDS, 'library']

const kindTone: Record<SearchKind, Tone> = {
  vehicle: 'sky',
  service: 'emerald',
  project: 'amber',
  accessory: 'zinc',
  spec: 'zinc',
  library: 'zinc',
}

function parseVehicleId(raw: string | null): number | undefined {
  if (!raw || !/^\d+$/.test(raw)) return undefined
  const n = Number(raw)
  return n > 0 ? n : undefined
}

export function SearchPage() {
  const { t } = useTranslation(['search', 'common', 'library'])
  const { user } = useSession()
  const fmt = useFormat()
  const errorText = useErrorText()
  const [params, setParams] = useSearchParams()
  const vehicles = useVehicles('all')

  const urlQ = params.get('q') ?? ''
  const [prevUrlQ, setPrevUrlQ] = useState(urlQ)
  const [inputQ, setInputQ] = useState(urlQ)
  const [committedQ, setCommittedQ] = useState(urlQ)
  if (urlQ !== prevUrlQ) {
    setPrevUrlQ(urlQ)
    if (urlQ !== inputQ.trim()) {
      setInputQ(urlQ)
    }
    if (urlQ !== committedQ.trim()) {
      setCommittedQ(urlQ)
    }
  }

  const [autoFocusSearch] = useState(() => urlQ.trim().length === 0)
  const inputRef = useRef<HTMLInputElement>(null)

  const syncQueryParam = (trimmed: string) => {
    setParams(
      (prev) => {
        const next = new URLSearchParams(prev)
        if (trimmed) next.set('q', trimmed)
        else next.delete('q')
        return next
      },
      { replace: true },
    )
  }

  useEffect(() => {
    const id = setTimeout(() => { setCommittedQ(inputQ) }, 200)
    return () => { clearTimeout(id) }
  }, [inputQ])

  useEffect(() => {
    if (committedQ !== inputQ) return
    const nextQ = committedQ.trim()
    if (nextQ === urlQ) return
    setParams(
      (prev) => {
        const next = new URLSearchParams(prev)
        if (nextQ) next.set('q', nextQ)
        else next.delete('q')
        return next
      },
      { replace: true },
    )
  }, [committedQ, inputQ, urlQ, setParams])

  const allowedKinds = useMemo(
    () =>
      ALL_KINDS.filter((kind) => {
        if (kind === 'service') return userCan(user, 'service_logs.view')
        if (kind === 'project') return userCan(user, 'repairs.view')
        if (kind === 'accessory') return userCan(user, 'accessories.view')
        if (kind === 'library') return userCan(user, 'library.view')
        return true
      }),
    [user],
  )

  const vehicleId = parseVehicleId(params.get('vehicle_id'))
  const selectedKinds = useMemo(() => {
    const raw = params.get('kinds')
    if (!raw) return []
    const requested = new Set(raw.split(',').map((s) => s.trim()).filter(Boolean))
    return allowedKinds.filter((k) => requested.has(k))
  }, [params, allowedKinds])

  const setVehicleParam = (value: string) => {
    setParams(
      (prev) => {
        const next = new URLSearchParams(prev)
        if (value) next.set('vehicle_id', value)
        else next.delete('vehicle_id')
        return next
      },
      { replace: true },
    )
  }

  const setKindsParam = (nextKinds: SearchKind[]) => {
    setParams(
      (prev) => {
        const next = new URLSearchParams(prev)
        if (nextKinds.length > 0) next.set('kinds', nextKinds.join(','))
        else next.delete('kinds')
        return next
      },
      { replace: true },
    )
  }

  const toggleKind = (kind: SearchKind) => {
    const next = selectedKinds.includes(kind)
      ? selectedKinds.filter((k) => k !== kind)
      : allowedKinds.filter((k) => k === kind || selectedKinds.includes(k))
    setKindsParam(next)
  }

  const handleInputChange = (value: string) => {
    setInputQ(value)
    if (value.trim().length < 2) {
      setCommittedQ('')
    }
  }

  const clearQuery = () => {
    setInputQ('')
    setCommittedQ('')
    setPrevUrlQ('')
    syncQueryParam('')
    inputRef.current?.focus()
  }

  const submitQuery = () => {
    const trimmed = inputQ.trim()
    setCommittedQ(inputQ)
    if (trimmed !== urlQ) {
      setPrevUrlQ(trimmed)
      syncQueryParam(trimmed)
    }
  }

  const hasMinChars = inputQ.trim().length >= 2
  const effectiveQ = hasMinChars ? committedQ : ''
  const search = useGarageSearch(effectiveQ, {
    vehicleId,
    kinds: selectedKinds.length > 0 ? selectedKinds : unfilteredSearchKinds(user),
    limit: 50,
  })

  const items = search.data?.items ?? []

  return (
    <div>
      <PageHeader title={t('search:title')} />

      <div className="mb-6 space-y-3">
        <form onSubmit={(e) => { e.preventDefault(); submitQuery() }} className="relative">
          <Search size={16} className="pointer-events-none absolute top-1/2 left-3 -translate-y-1/2 text-zinc-400" />
          <input
            ref={inputRef}
            type="text"
            autoFocus={autoFocusSearch}
            value={inputQ}
            onChange={(e) => { handleInputChange(e.target.value) }}
            placeholder={t('search:placeholder')}
            aria-label={t('search:placeholder')}
            className={`${inputClass} pr-10 pl-9`}
          />
          {inputQ.length > 0 && (
            <div className="absolute top-1/2 right-1 -translate-y-1/2">
              <IconButton aria-label={t('common:actions.clear')} title={t('common:actions.clear')} onClick={clearQuery}>
                <X size={16} />
              </IconButton>
            </div>
          )}
        </form>

        <div className="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
          <div className="flex flex-wrap items-center gap-1.5" role="group" aria-label={t('search:filters.kinds')}>
            <button
              type="button"
              aria-pressed={selectedKinds.length === 0}
              onClick={() => { setKindsParam([]) }}
              className={`focus-ring rounded-md border px-2.5 py-1 text-xs font-medium transition-colors ${
                selectedKinds.length === 0
                  ? 'border-sky-500/40 bg-sky-500/15 text-sky-300'
                  : 'border-zinc-800 bg-zinc-900 text-zinc-400 hover:border-zinc-700 hover:text-zinc-200'
              }`}
            >
              {t('search:filters.allKinds')}
            </button>
            {allowedKinds.map((kind) => {
              const active = selectedKinds.includes(kind)
              return (
                <button
                  key={kind}
                  type="button"
                  aria-pressed={active}
                  onClick={() => { toggleKind(kind) }}
                  className={`focus-ring rounded-md border px-2.5 py-1 text-xs font-medium transition-colors ${
                    active
                      ? 'border-sky-500/40 bg-sky-500/15 text-sky-300'
                      : 'border-zinc-800 bg-zinc-900 text-zinc-400 hover:border-zinc-700 hover:text-zinc-200'
                  }`}
                >
                  {t(`search:kinds.${kind}`)}
                </button>
              )
            })}
          </div>

          <div className="w-full sm:w-64">
            <select
              aria-label={t('search:filters.vehicle')}
              className={inputClass}
              value={vehicleId !== undefined ? String(vehicleId) : ''}
              onChange={(e) => { setVehicleParam(e.target.value) }}
            >
              <option value="">{t('search:filters.allVehicles')}</option>
              {vehicles.data?.items.map((v) => (
                <option key={v.id} value={v.id}>
                  {vehicleName(v)}
                </option>
              ))}
            </select>
          </div>
        </div>
      </div>

      {!hasMinChars && (
        <p className="rounded-lg border border-dashed border-zinc-800 px-6 py-10 text-center text-sm text-zinc-400">
          {t('search:minChars')}
        </p>
      )}
      {hasMinChars && search.isPending && <Loading />}
      {hasMinChars && search.isError && (
        <ErrorBanner message={errorText(search.error)} onRetry={() => void search.refetch()} />
      )}
      {hasMinChars && search.isSuccess && items.length === 0 && (
        <EmptyState title={t('search:noResults')} />
      )}
      {hasMinChars && search.isSuccess && items.length > 0 && (
        <div className="space-y-3">
          <div className="flex flex-wrap items-center justify-between gap-2 text-sm text-zinc-400">
            <span>{t('search:resultCount', { count: items.length })}</span>
            {search.data.truncated && (
              <span className="text-xs text-amber-300">{t('search:truncatedHint')}</span>
            )}
          </div>

          <ul className="space-y-2">
            {items.map((hit, idx) => (
              <li key={`${hit.kind}:${hit.id}:${hit.matched_field}:${idx}`}>
                <Link
                  to={searchHitPath(hit, effectiveQ)}
                  className="focus-ring block rounded-lg border border-zinc-800 bg-zinc-900 p-4 transition-colors hover:border-zinc-700"
                >
                  <div className="flex flex-wrap items-start justify-between gap-2">
                    <div className="flex min-w-0 items-center gap-2">
                      <Badge tone={kindTone[hit.kind]}>{t(`search:kinds.${hit.kind}`)}</Badge>
                      <span className="truncate font-medium text-zinc-100">{hit.title}</span>
                      {hit.kind === 'library' && hit.page !== undefined && (
                        <Badge tone="sky">{t('library:search.page', { page: hit.page })}</Badge>
                      )}
                      {hit.kind === 'library' && hit.matched_field === 'caption' && (
                        <Badge tone="amber">{t('library:search.inCaption')}</Badge>
                      )}
                    </div>
                    <div className="flex shrink-0 items-center gap-2 text-xs text-zinc-400">
                      <span>{hit.vehicle ? hit.vehicle.name : t('library:allVehicles')}</span>
                      {hit.date && <span className="tabular-nums">{fmt.date(hit.date)}</span>}
                    </div>
                  </div>
                  <div className="mt-1.5 text-sm text-zinc-300 [overflow-wrap:anywhere]">
                    {hit.kind !== 'library' && (
                      <>
                        <span className="text-xs text-zinc-400">
                          {t(`search:fields.${hit.matched_field}`, { defaultValue: hit.matched_field })}
                        </span>
                        {' · '}
                      </>
                    )}
                    <HighlightExcerpt text={hit.excerpt} query={effectiveQ} />
                  </div>
                </Link>
              </li>
            ))}
          </ul>
        </div>
      )}
    </div>
  )
}
