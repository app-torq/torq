import { useEffect, useState, type MouseEvent } from 'react'
import { useSearchParams } from 'react-router'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Camera, Link2 } from 'lucide-react'
import { listConditionFindings, listDamageMarks, updateDamageMark } from '../../lib/api'
import { queryKeys } from '../../lib/queryKeys'
import { useErrorText } from '../../lib/errors'
import { useFormat } from '../../lib/useFormat'
import { canOn } from '../../lib/permissions'
import type { DamageMark, DamageMarkKind } from '../../lib/types'
import { BackLink } from '../../components/BackLink'
import { Button } from '../../components/Button'
import { Checkbox } from '../../components/Field'
import { Badge, Card, ErrorBanner, Loading, Notice, PageHeader } from '../../components/ui'
import { useVehicleContext } from '../vehicles/VehicleDetailLayout'
import { DamageMarkDialog, type MarkDraft } from './DamageMarkDialog'
import { MarkSymbol, kindTone, markKinds } from './markSymbols'
import { OUTLINE_VIEWS, OutlineShapes, outlineViewBox, type OutlineView } from './outlines'
import { invalidateDamageMap } from './shared'

/** Tallest the drawing gets on wide screens, in CSS pixels. */
const MAX_DRAWING_HEIGHT = 360

type KindFilter = DamageMarkKind | 'all'

/** Position of a pointer within an element, 0–1 on each axis, rounded to 4 places. */
export function relativePosition(e: Pick<MouseEvent, 'clientX' | 'clientY'>, rect: Pick<DOMRect, 'left' | 'top' | 'width' | 'height'>): { x: number; y: number } {
  const clamp = (v: number) => Math.round(Math.min(1, Math.max(0, v)) * 10000) / 10000
  return {
    x: rect.width > 0 ? clamp((e.clientX - rect.left) / rect.width) : 0.5,
    y: rect.height > 0 ? clamp((e.clientY - rect.top) / rect.height) : 0.5,
  }
}

/**
 * The vehicle's damage map (#187): its outline in five views with damage, rust
 * and leak marks, and every mark listed below. `?mark=<id>` opens a mark,
 * `?finding=<id>` places a new mark linked to that finding.
 */
export function DamageMapPage() {
  const vehicle = useVehicleContext()
  const { t } = useTranslation('condition')
  const fmt = useFormat()
  const qc = useQueryClient()
  const errorText = useErrorText()
  const canWrite = canOn(vehicle, 'condition_reports.write')
  const [params, setParams] = useSearchParams()
  const back = `/vehicles/${String(vehicle.id)}/condition`

  const [viewChoice, setViewChoice] = useState<OutlineView | null>(null)
  const [showFixed, setShowFixed] = useState(false)
  const [kindFilter, setKindFilter] = useState<KindFilter>('all')
  const [draft, setDraft] = useState<MarkDraft | null>(null)
  const [moving, setMoving] = useState<DamageMark | null>(null)

  const marksQuery = useQuery({ queryKey: queryKeys.damageMarks(vehicle.id), queryFn: () => listDamageMarks(vehicle.id) })
  const findingParam = canWrite ? Number(params.get('finding')) : NaN
  const placingFinding = Number.isInteger(findingParam) && findingParam > 0
  const findingsQuery = useQuery({
    queryKey: queryKeys.conditionFindings(vehicle.id),
    queryFn: () => listConditionFindings(vehicle.id),
    enabled: placingFinding,
  })
  const pendingFinding = placingFinding ? findingsQuery.data?.find((f) => f.id === findingParam) : undefined

  const move = useMutation({
    mutationFn: ({ mark, x, y }: { mark: DamageMark; x: number; y: number }) =>
      updateDamageMark(mark.id, { view: mark.view, x, y, kind: mark.kind, note: mark.note, fixed: mark.fixed, finding_id: mark.finding_id }),
    onSuccess: async () => {
      setMoving(null)
      await invalidateDamageMap(qc, vehicle.id)
    },
  })

  // Escape cancels moving a mark.
  useEffect(() => {
    if (!moving) return
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') setMoving(null)
    }
    document.addEventListener('keydown', onKey)
    return () => { document.removeEventListener('keydown', onKey) }
  }, [moving])

  if (marksQuery.isPending) return <Loading />
  if (marksQuery.isError) return <ErrorBanner message={errorText(marksQuery.error)} onRetry={() => void marksQuery.refetch()} />

  const marks = marksQuery.data
  const markParam = Number(params.get('mark'))
  const openMark = marks.find((m) => m.id === markParam)
  const view: OutlineView = moving?.view ?? viewChoice ?? openMark?.view ?? 'top'
  const { width, height } = outlineViewBox(vehicle.vehicle_type, view)

  const openCount = (v: OutlineView) => marks.filter((m) => m.view === v && !m.fixed).length
  const shown = (m: DamageMark) => (showFixed || !m.fixed || m.id === openMark?.id) && (kindFilter === 'all' || m.kind === kindFilter)
  const onView = marks.filter((m) => m.view === view && shown(m))
  const listed = marks.filter(shown)

  const updateParams = (change: (p: URLSearchParams) => void) => {
    setParams((prev) => {
      const next = new URLSearchParams(prev)
      change(next)
      return next
    }, { replace: true })
  }
  const openMarkById = (m: DamageMark) => {
    setViewChoice(m.view)
    updateParams((p) => { p.set('mark', String(m.id)) })
  }
  const closeMark = () => {
    setViewChoice(view)
    updateParams((p) => { p.delete('mark') })
  }
  const cancelFinding = () => { updateParams((p) => { p.delete('finding') }) }

  const tap = (e: MouseEvent<HTMLDivElement>) => {
    // Wait for the finding being placed, so the new mark gets its link.
    if (!canWrite || move.isPending || (placingFinding && findingsQuery.isPending)) return
    const pos = relativePosition(e, e.currentTarget.getBoundingClientRect())
    if (moving) {
      move.mutate({ mark: moving, ...pos })
      return
    }
    setDraft({ view, ...pos, findingId: pendingFinding?.id ?? null, note: pendingFinding?.description ?? '' })
    if (placingFinding) cancelFinding()
  }

  const viewLabel = (v: OutlineView) => t(`damageMap.views.${v}`)
  const markLabel = (m: DamageMark) => {
    const kind = t(`damageMap.kinds.${m.kind}`)
    const label = m.note ? t('damageMap.markLabel', { kind, note: excerpt(m.note, 60) }) : kind
    return m.fixed ? t('damageMap.markLabelFixed', { label }) : label
  }

  return (
    <div className="space-y-6">
      <BackLink fallback={back} />
      <PageHeader title={t('damageMap.title')} subtitle={t('damageMap.intro')} />

      <div role="radiogroup" aria-label={t('damageMap.viewPicker')} className="flex flex-wrap gap-1 rounded-md border border-zinc-700 p-0.5 sm:inline-flex">
        {OUTLINE_VIEWS.map((v) => {
          const count = openCount(v)
          return (
            <button
              key={v}
              type="button"
              role="radio"
              aria-checked={view === v}
              aria-label={t('damageMap.viewOption', { view: viewLabel(v), count })}
              disabled={moving !== null && moving.view !== v}
              onClick={() => { setViewChoice(v) }}
              className={`focus-ring inline-flex min-h-9 items-center gap-1.5 rounded px-3 py-1.5 text-sm disabled:opacity-40 ${view === v ? 'bg-zinc-700 text-zinc-100' : 'text-zinc-400 hover:text-zinc-100'}`}
            >
              {viewLabel(v)}
              {count > 0 && <span className="rounded bg-zinc-950/60 px-1.5 text-xs tabular-nums text-amber-300">{count}</span>}
            </button>
          )
        })}
      </div>

      {moving ? (
        <Notice tone="amber">
          <span className="flex flex-wrap items-center justify-between gap-2">
            {t('damageMap.moveHint')}
            <Button onClick={() => { setMoving(null) }}>{t('common:actions.cancel')}</Button>
          </span>
        </Notice>
      ) : pendingFinding ? (
        <Notice>
          <span className="flex flex-wrap items-center justify-between gap-2">
            <span className="min-w-0 break-words">{t('damageMap.findingHint', { description: excerpt(pendingFinding.description, 120) })}</span>
            <Button onClick={cancelFinding}>{t('common:actions.cancel')}</Button>
          </span>
        </Notice>
      ) : (
        canWrite && <p className="text-sm text-zinc-400">{t('damageMap.addHint')}</p>
      )}
      {move.isError && <ErrorBanner message={errorText(move.error)} />}

      <Card>
        <div
          data-testid="damage-map-frame"
          onClick={tap}
          className={`relative mx-auto w-full select-none text-zinc-500 ${canWrite ? 'cursor-crosshair' : ''}`}
          style={{ aspectRatio: `${String(width)} / ${String(height)}`, maxWidth: `${String(Math.round((width / height) * MAX_DRAWING_HEIGHT))}px` }}
        >
          <svg viewBox={`0 0 ${String(width)} ${String(height)}`} className="absolute inset-0 h-full w-full" role="img" aria-label={t('damageMap.outline', { view: viewLabel(view) })}>
            <OutlineShapes type={vehicle.vehicle_type} view={view} />
          </svg>
          <ul aria-label={t('damageMap.marksOn', { view: viewLabel(view) })}>
            {onView.map((m) => {
              const active = m.id === openMark?.id || m.id === moving?.id
              return (
                <li key={m.id} className="absolute" style={{ left: `${String(m.x * 100)}%`, top: `${String(m.y * 100)}%` }}>
                  <button
                    type="button"
                    aria-label={markLabel(m)}
                    title={markLabel(m)}
                    onClick={(e) => {
                      e.stopPropagation()
                      if (moving) return
                      openMarkById(m)
                    }}
                    className={`focus-ring absolute flex size-8 -translate-x-1/2 -translate-y-1/2 items-center justify-center rounded-full ${
                      active ? 'bg-zinc-950/70 ring-2 ring-sky-400' : ''
                    } ${m.fixed ? 'opacity-40' : ''}`}
                  >
                    <MarkSymbol kind={m.kind} />
                  </button>
                </li>
              )
            })}
          </ul>
        </div>
      </Card>

      <section aria-labelledby="damage-map-list" className="space-y-3">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <h2 id="damage-map-list" className="text-base font-semibold text-zinc-100">{t('damageMap.list')}</h2>
          <div className="flex flex-wrap items-center gap-3">
            <div role="radiogroup" aria-label={t('damageMap.kindFilter')} className="inline-flex rounded-md border border-zinc-700 p-0.5">
              {(['all', ...markKinds] as const).map((k) => (
                <button
                  key={k}
                  type="button"
                  role="radio"
                  aria-checked={kindFilter === k}
                  onClick={() => { setKindFilter(k) }}
                  className={`focus-ring inline-flex items-center gap-1.5 rounded px-3 py-1.5 text-xs ${kindFilter === k ? 'bg-zinc-700 text-zinc-100' : 'text-zinc-400 hover:text-zinc-100'}`}
                >
                  {k !== 'all' && <MarkSymbol kind={k} size={12} />}
                  {k === 'all' ? t('damageMap.allKinds') : t(`damageMap.kinds.${k}`)}
                </button>
              ))}
            </div>
            <Checkbox label={t('damageMap.showFixed')} checked={showFixed} onChange={setShowFixed} />
          </div>
        </div>

        {marks.length === 0 ? (
          <p className="text-sm text-zinc-400">{t('damageMap.empty')}</p>
        ) : listed.length === 0 ? (
          <p className="text-sm text-zinc-400">{t('damageMap.noneMatch')}</p>
        ) : (
          <ul aria-label={t('damageMap.list')} className="space-y-2">
            {listed.map((m) => (
              <li key={m.id}>
                <button
                  type="button"
                  onClick={() => { openMarkById(m) }}
                  className={`focus-ring flex w-full items-start gap-3 rounded-lg border bg-zinc-900 px-4 py-3 text-left hover:border-zinc-700 ${
                    m.id === openMark?.id ? 'border-sky-400' : 'border-zinc-800'
                  } ${m.fixed ? 'opacity-70' : ''}`}
                >
                  <span className="mt-0.5"><MarkSymbol kind={m.kind} /></span>
                  <span className="min-w-0 flex-1 space-y-1.5 text-sm">
                    <span className="flex flex-wrap items-center gap-1.5">
                      <Badge tone={kindTone[m.kind]}>{t(`damageMap.kinds.${m.kind}`)}</Badge>
                      <span className="text-zinc-300">{viewLabel(m.view)}</span>
                      {m.fixed ? <Badge tone="emerald">{t('damageMap.fixed')}</Badge> : <Badge tone="amber">{t('damageMap.open')}</Badge>}
                      {m.attachments.length > 0 && (
                        <span className="inline-flex items-center gap-1 text-xs text-zinc-400">
                          <Camera size={12} aria-hidden />
                          {t('damageMap.photoCount', { count: m.attachments.length })}
                        </span>
                      )}
                    </span>
                    {m.note && <span className="block truncate text-zinc-100">{m.note}</span>}
                    {m.finding && (
                      <span className="flex items-center gap-1 text-xs text-zinc-400">
                        <Link2 size={12} aria-hidden />
                        <span className="truncate">
                          {t('damageMap.findingRef', { date: fmt.date(m.finding.report_date), area: t(`areas.${m.finding.area}`) })}
                          {' · '}
                          {m.finding.description}
                        </span>
                      </span>
                    )}
                  </span>
                </button>
              </li>
            ))}
          </ul>
        )}
      </section>

      {draft && (
        <DamageMarkDialog
          key={`new-${String(draft.x)}-${String(draft.y)}`}
          vehicle={vehicle}
          draft={draft}
          onClose={() => { setDraft(null) }}
          onCreated={(m) => {
            setDraft(null)
            openMarkById(m)
          }}
        />
      )}
      {!draft && openMark && (
        <DamageMarkDialog
          key={openMark.id}
          vehicle={vehicle}
          mark={openMark}
          onClose={closeMark}
          onMove={(m) => {
            closeMark()
            setViewChoice(m.view)
            setMoving(m)
          }}
        />
      )}
    </div>
  )
}

function excerpt(text: string, max: number): string {
  const line = text.replace(/\s+/g, ' ').trim()
  return line.length > max ? `${line.slice(0, max - 1)}…` : line
}
