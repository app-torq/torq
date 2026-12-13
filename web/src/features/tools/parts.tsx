import { Fragment, type ReactNode } from 'react'
import { Link } from 'react-router'
import { useTranslation } from 'react-i18next'
import { Archive, ChevronRight, LayoutGrid, Package2, Printer, QrCode, Rows3, SearchX, Toolbox, type LucideIcon } from 'lucide-react'
import { Badge } from '../../components/ui'
import { useFormat } from '../../lib/useFormat'
import type { ToolPlace, ToolStatus, ToolSummary, ToolUnitKind } from '../../lib/types'
import { useToolSize } from './hooks'

export const unitKinds: readonly ToolUnitKind[] = ['toolbox', 'cabinet', 'shelving', 'wall', 'other']

export const unitKindIcon: Record<ToolUnitKind, LucideIcon> = {
  toolbox: Toolbox,
  cabinet: Archive,
  shelving: Rows3,
  wall: LayoutGrid,
  other: Package2,
}

export const toolPaths = {
  location: (id: number) => `/tools/locations/${String(id)}`,
  unit: (id: number) => `/tools/units/${String(id)}`,
  compartment: (id: number) => `/tools/compartments/${String(id)}`,
  tool: (id: number) => `/tools/items/${String(id)}`,
}

/** A storage level that has a page and a QR label. */
export type StorageLevel = 'location' | 'unit' | 'compartment'

/**
 * The address a storage level's QR label opens: its page, at the address this
 * browser uses for torq (like vehicle labels). Renaming or moving the level
 * keeps it.
 */
export function storageQrUrl(level: StorageLevel, id: number): string {
  return window.location.origin + toolPaths[level](id)
}

/** The label print page for a storage level: its label alone with one, else the sheet with every level below. */
export function labelPath(level: StorageLevel, id: number, one?: boolean): string {
  return `/tools/labels?${level}=${String(id)}${one ? '&mode=one' : ''}`
}

const printLinkClass = 'focus-ring inline-flex h-10 items-center justify-center gap-2 rounded-md border border-zinc-700 bg-zinc-900 px-4 text-sm font-medium text-zinc-100 hover:bg-zinc-800'

/** Links to print a storage level's label and, for locations and units, the sheet with the levels below. */
export function PrintLabelLinks({ level, id }: { level: StorageLevel; id: number }) {
  const { t } = useTranslation('tools')
  return (
    <>
      {level !== 'compartment' && (
        <Link to={labelPath(level, id)} className={printLinkClass}>
          <Printer size={15} aria-hidden />
          {t('actions.printLabels')}
        </Link>
      )}
      <Link to={labelPath(level, id, true)} className={printLinkClass}>
        <QrCode size={15} aria-hidden />
        {t('actions.printLabel')}
      </Link>
    </>
  )
}

export const linkClass = 'focus-ring rounded text-sky-300 hover:underline'

const statusTone = { lent: 'amber', borrowed: 'sky', missing: 'red', available: 'emerald' } as const

/** A tool's status; available shows only when showAvailable is set. */
export function ToolStatusBadge({ status, person, date, showAvailable }: { status: ToolStatus; person: string; date?: string | null; showAvailable?: boolean }) {
  const { t } = useTranslation('tools')
  const fmt = useFormat()
  if (status === 'available' && !showAvailable) return null
  let text = t(`statuses.${status}`)
  if (status === 'lent') text = t('status.lentTo', { person })
  if (status === 'borrowed') text = t('status.borrowedFrom', { person })
  if (date && (status === 'lent' || status === 'borrowed')) text = `${text}, ${t('status.since', { date: fmt.date(date) })}`
  return <Badge tone={statusTone[status]}>{text}</Badge>
}

export interface Crumb {
  label: ReactNode
  to?: string
}

/** The path of a storage page, starting at Tools; the last crumb is the current page. */
export function Breadcrumb({ items }: { items: Crumb[] }) {
  const { t } = useTranslation('tools')
  const all: Crumb[] = [{ label: t('title'), to: '/tools' }, ...items]
  return (
    <nav aria-label={t('breadcrumb')} className="mb-3">
      <ol className="flex flex-wrap items-center gap-1 text-sm text-zinc-400">
        {all.map((c, i) => (
          <li key={i} className="flex min-w-0 items-center gap-1">
            {i > 0 && <ChevronRight size={14} aria-hidden className="shrink-0 text-zinc-600" />}
            {c.to && i < all.length - 1 ? (
              <Link to={c.to} className={`${linkClass} [overflow-wrap:anywhere]`}>{c.label}</Link>
            ) : (
              <span aria-current={i === all.length - 1 ? 'page' : undefined} className="[overflow-wrap:anywhere] text-zinc-200">{c.label}</span>
            )}
          </li>
        ))}
      </ol>
    </nav>
  )
}

/** A tool's place as links, "Garage › Red box › Drawer 3", or "Not stored". */
export function PlaceLinks({ place }: { place: ToolPlace }) {
  const { t } = useTranslation('tools')
  const parts: { key: string; name: string; to: string }[] = []
  if (place.location) parts.push({ key: 'l', name: place.location.name, to: toolPaths.location(place.location.id) })
  if (place.unit) parts.push({ key: 'u', name: place.unit.name, to: toolPaths.unit(place.unit.id) })
  if (place.compartment) parts.push({ key: 'c', name: place.compartment.name, to: toolPaths.compartment(place.compartment.id) })
  if (parts.length === 0) return <span className="text-zinc-400">{t('notStored')}</span>
  return (
    <span className="inline-flex flex-wrap items-center gap-x-1">
      {parts.map((p, i) => (
        <Fragment key={p.key}>
          {i > 0 && <span aria-hidden className="text-zinc-600">›</span>}
          <Link to={p.to} className={`${linkClass} [overflow-wrap:anywhere]`}>{p.name}</Link>
        </Fragment>
      ))}
    </span>
  )
}

/** Tools as a list: name, size, category and status, with their place when showPlace is set. */
export function ToolList({ tools, showPlace, label }: { tools: ToolSummary[]; showPlace?: boolean; label?: string }) {
  const size = useToolSize()
  return (
    <ul aria-label={label} className="divide-y divide-zinc-800 rounded-lg border border-zinc-800 bg-zinc-900">
      {tools.map((tool) => (
        <li key={tool.id} className="flex flex-col gap-1 px-4 py-3">
          <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
            <Link to={toolPaths.tool(tool.id)} className="focus-ring rounded font-medium text-zinc-100 hover:underline [overflow-wrap:anywhere]">
              {tool.name}
            </Link>
            {tool.size_mm !== null && <span className="text-sm tabular-nums text-zinc-300">{size(tool.size_mm, tool.standard)}</span>}
            {tool.category && <span className="text-sm text-zinc-400">{tool.category}</span>}
            <ToolStatusBadge status={tool.status} person={tool.status_person} />
          </div>
          {showPlace && <div className="text-sm"><PlaceLinks place={tool.place} /></div>}
        </li>
      ))}
    </ul>
  )
}

/** Shown when a storage level or tool is gone, e.g. after scanning the label of a deleted drawer. */
export function GonePanel({ tool }: { tool?: boolean }) {
  const { t } = useTranslation('tools')
  return (
    <div role="alert" className="flex flex-col items-center gap-3 rounded-lg border border-dashed border-zinc-800 px-6 py-10 text-center">
      <SearchX className="text-zinc-500" size={28} aria-hidden />
      <h1 className="text-lg font-semibold text-zinc-100">{tool ? t('notFound.toolTitle') : t('notFound.title')}</h1>
      {!tool && <p className="text-sm text-zinc-400">{t('notFound.body')}</p>}
      <Link to="/tools" className={`${linkClass} text-sm`}>{t('notFound.back')}</Link>
    </div>
  )
}

/** ids with the item at i moved by d places, or null when it can't move. */
export function moved(ids: readonly number[], i: number, d: number): number[] | null {
  const a = ids[i]
  const b = ids[i + d]
  if (a === undefined || b === undefined) return null
  const out = [...ids]
  out[i] = b
  out[i + d] = a
  return out
}
