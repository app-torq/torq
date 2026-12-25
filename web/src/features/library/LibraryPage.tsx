import { useEffect, useRef, useState } from 'react'
import { Link, useSearchParams } from 'react-router'
import { useTranslation } from 'react-i18next'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { CloudDownload, Download, FileText, Files, Pencil, RefreshCw, Search, Trash2, Upload, X } from 'lucide-react'
import { useSession } from '../../app/session'
import { Button, IconButton } from '../../components/Button'
import { ConfirmDialog, Dialog } from '../../components/Dialog'
import { Checkbox, inputClass } from '../../components/Field'
import { Badge, EmptyState, ErrorBanner, Loading, Notice, PageHeader } from '../../components/ui'
import { api, libraryFileUrl } from '../../lib/api'
import { useErrorText } from '../../lib/errors'
import { sizeLabel } from '../../lib/files'
import { queryKeys } from '../../lib/queryKeys'
import { useDebouncedValue } from '../../lib/useDebouncedValue'
import { useFormat } from '../../lib/useFormat'
import { vehicleName, type LibraryDocument, type LibrarySearchHit, type Vehicle } from '../../lib/types'
import { HighlightExcerpt, libraryHitPath } from '../search/highlight'
import { useVehicles } from '../vehicles/hooks'
import { EditDocumentDialog, UploadDialog, useLibraryTargets } from './DocumentDialogs'
import { useLibraryDocuments, useLibrarySearch, useReindex } from './hooks'
import { LibraryTabs } from './LibraryTabs'
import { StatusBadge } from './StatusBadge'
import { WebdavImportDialog } from './WebdavImportDialog'

const actionLinkClass = 'focus-ring inline-flex h-8 w-8 items-center justify-center rounded-md text-zinc-400 hover:bg-zinc-800 hover:text-zinc-100'

/** The URL's filter: 'all', 'general' or a vehicle ID. */
function readFilter(raw: string | null): string {
  if (raw === 'general') return raw
  if (raw && /^\d+$/.test(raw) && Number(raw) > 0) return raw
  return 'all'
}

/** Most documents one search can be limited to (the API's limit). */
const maxSearchDocs = 50

/** The URL's chosen documents (repeated ?doc=): positive IDs, each once. */
function readDocIds(raw: string[]): number[] {
  const ids = raw.filter((v) => /^\d+$/.test(v)).map(Number).filter((n) => n > 0)
  return [...new Set(ids)].slice(0, maxSearchDocs)
}

/** The reference library (#170): manuals and diagrams, searchable by page. */
export function LibraryPage() {
  const { t } = useTranslation(['library', 'common'])
  const errorText = useErrorText()
  const { instance } = useSession()
  const [params, setParams] = useSearchParams()
  const vehicles = useVehicles('all')
  const targets = useLibraryTargets()
  const [uploading, setUploading] = useState(false)
  const [importing, setImporting] = useState(false)
  const [editing, setEditing] = useState<LibraryDocument | null>(null)
  const [deleting, setDeleting] = useState<LibraryDocument | null>(null)
  const [choosingDocs, setChoosingDocs] = useState(false)

  const filter = readFilter(params.get('vehicle'))
  const list = useLibraryDocuments(filter)
  const docs = list.data?.items ?? []
  const docById = new Map(docs.map((d) => [d.id, d]))

  // Chosen documents that are gone (deleted, or not in the list) are not sent once the list is known.
  const urlDocIds = readDocIds(params.getAll('doc'))
  const chosenDocIds = list.data ? urlDocIds.filter((id) => docById.has(id)) : urlDocIds

  const urlQ = params.get('q') ?? ''
  const [input, setInput] = useState(urlQ)
  const q = useDebouncedValue(input.trim(), 250)
  const searchVehicle = filter === 'all' || filter === 'general' ? undefined : Number(filter)
  const search = useLibrarySearch(q, searchVehicle, chosenDocIds, filter === 'general')

  // The query last synced between box and URL; tells our own writes from outside changes.
  const syncedQ = useRef(urlQ)

  // A change from outside (the nav link to /library) replaces the box's text.
  useEffect(() => {
    if (urlQ === syncedQ.current) return
    syncedQ.current = urlQ
    setInput(urlQ)
  }, [urlQ])

  // Keep the query in the URL, so going back from the viewer shows the same hits.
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

  const setFilter = (value: string) => {
    setParams((prev) => {
      const next = new URLSearchParams(prev)
      if (value === 'all') next.delete('vehicle')
      else next.set('vehicle', value)
      // The chosen documents belonged to the previous selection.
      next.delete('doc')
      return next
    }, { replace: true })
  }

  const setDocIds = (ids: number[]) => {
    setParams((prev) => {
      const next = new URLSearchParams(prev)
      next.delete('doc')
      for (const id of ids.slice(0, maxSearchDocs)) next.append('doc', String(id))
      return next
    }, { replace: true })
  }

  const vehicleById = new Map((vehicles.data?.items ?? []).map((v) => [v.id, v]))
  const canUpload = instance.library_max_upload_mb > 0 && targets.options.length > 0
  // An import is an upload from elsewhere: it needs uploads on and a place to put the file.
  const webdav = canUpload ? instance.webdav : null

  const qc = useQueryClient()
  const remove = useMutation({
    mutationFn: (id: number) => api.del(`/library/documents/${String(id)}`),
    onSuccess: async () => {
      setDeleting(null)
      await qc.invalidateQueries({ queryKey: queryKeys.library })
    },
  })

  const actions = (
    <>
      {webdav && (
        <Button onClick={() => { setImporting(true) }}>
          <CloudDownload size={16} aria-hidden />
          {t('webdav.open', { name: webdav.label })}
        </Button>
      )}
      {canUpload && (
        <Button variant="primary" onClick={() => { setUploading(true) }}>
          <Upload size={16} aria-hidden />
          {t('actions.upload')}
        </Button>
      )}
    </>
  )

  const searching = q.length >= 2
  const chosenDocs = chosenDocIds.map((id) => docById.get(id)).filter((d): d is LibraryDocument => d !== undefined)

  return (
    <div>
      <PageHeader title={t('title')} subtitle={t('intro')} actions={actions} />
      <LibraryTabs />
      <div className="mb-4 grid grid-cols-1 gap-2 sm:grid-cols-[minmax(0,16rem)_auto_minmax(0,1fr)]">
        <select aria-label={t('filter.label')} className={inputClass} value={filter} onChange={(e) => { setFilter(e.target.value) }}>
          <option value="all">{t('filter.all')}</option>
          <option value="general">{t('filter.general')}</option>
          {vehicles.data?.items.map((v) => <option key={v.id} value={v.id}>{vehicleName(v)}</option>)}
        </select>
        <Button aria-haspopup="dialog" className="justify-start sm:justify-center" onClick={() => { setChoosingDocs(true) }}>
          <Files size={16} aria-hidden />
          {chosenDocIds.length === 0 ? t('docFilter.all') : t('docFilter.some', { count: chosenDocIds.length })}
        </Button>
        <div className="relative">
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
      </div>

      {chosenDocs.length > 0 && (
        <ul className="mb-4 flex flex-wrap gap-2" aria-label={t('docFilter.chosen')}>
          {chosenDocs.map((d) => (
            <li key={d.id} className="inline-flex max-w-full items-center gap-1 rounded-full border border-zinc-700 bg-zinc-900 py-0.5 pl-3 pr-1 text-sm text-zinc-200">
              <span className="min-w-0 truncate">{d.title}</span>
              <IconButton
                aria-label={t('docFilter.remove', { title: d.title })}
                className="h-6 w-6 shrink-0 rounded-full"
                onClick={() => { setDocIds(chosenDocIds.filter((id) => id !== d.id)) }}
              >
                <X size={14} />
              </IconButton>
            </li>
          ))}
        </ul>
      )}

      {input.trim().length === 1 && <p className="mb-4 text-sm text-zinc-400">{t('search.minChars')}</p>}

      {searching ? (
        <SearchResults
          hits={search.data?.items ?? []}
          query={q}
          truncated={search.data?.truncated ?? false}
          pending={search.isPending}
          error={search.isError ? errorText(search.error) : null}
          onRetry={() => void search.refetch()}
          vehicleById={vehicleById}
        />
      ) : (
        <>
          {list.isPending && <Loading />}
          {list.isError && <ErrorBanner message={errorText(list.error)} onRetry={() => void list.refetch()} />}
          {list.isSuccess && docs.length === 0 && <EmptyState title={filter === 'all' ? t('empty') : t('emptyFiltered')} />}
          {docs.length > 0 && (
            <ul className="divide-y divide-zinc-800 rounded-lg border border-zinc-800 bg-zinc-900">
              {docs.map((d) => (
                <DocumentRow
                  key={d.id}
                  doc={d}
                  vehicle={d.vehicle_id === null ? null : vehicleById.get(d.vehicle_id)}
                  onEdit={() => { setEditing(d) }}
                  onDelete={() => { remove.reset(); setDeleting(d) }}
                />
              ))}
            </ul>
          )}
        </>
      )}

      <DocumentFilterDialog
        open={choosingDocs}
        onClose={() => { setChoosingDocs(false) }}
        docs={docs}
        chosen={chosenDocIds}
        onChange={setDocIds}
      />
      <UploadDialog open={uploading} onClose={() => { setUploading(false) }} initialTarget={filter === 'general' ? '' : filter} />
      {webdav && <WebdavImportDialog open={importing} onClose={() => { setImporting(false) }} initialTarget={filter === 'general' ? '' : filter} />}
      <EditDocumentDialog doc={editing} onClose={() => { setEditing(null) }} />
      <ConfirmDialog
        open={deleting !== null}
        title={t('delete.title')}
        body={t('delete.body', { title: deleting?.title ?? '' })}
        confirmLabel={t('delete.confirm')}
        danger
        busy={remove.isPending}
        error={remove.isError ? errorText(remove.error) : undefined}
        onConfirm={() => { if (deleting) remove.mutate(deleting.id) }}
        onClose={() => { setDeleting(null) }}
      />
    </div>
  )
}

/** Lists from this many documents on get a text filter. */
const docFilterSearchFrom = 8

interface DocumentFilterDialogProps {
  open: boolean
  onClose: () => void
  docs: LibraryDocument[]
  chosen: number[]
  onChange: (ids: number[]) => void
}

/** Picks the documents the search is limited to; changes apply right away. */
function DocumentFilterDialog({ open, onClose, docs, chosen, onChange }: DocumentFilterDialogProps) {
  const { t } = useTranslation(['library', 'common'])
  const [text, setText] = useState('')
  // The URL update runs in a transition, so a box bound to the URL alone would
  // flip back until it lands; the dialog keeps its own copy, synced from the URL.
  const [ticked, setTicked] = useState(chosen)
  const chosenKey = chosen.join(',')
  const [syncedKey, setSyncedKey] = useState(chosenKey)
  if (syncedKey !== chosenKey) {
    setSyncedKey(chosenKey)
    setTicked(chosen)
  }
  const needle = text.trim().toLowerCase()
  const shown = needle ? docs.filter((d) => d.title.toLowerCase().includes(needle)) : docs
  const full = ticked.length >= maxSearchDocs
  const update = (ids: number[]) => {
    setTicked(ids)
    onChange(ids)
  }
  const toggle = (id: number, on: boolean) => {
    update(on ? [...ticked, id] : ticked.filter((c) => c !== id))
  }
  const close = () => { setText(''); onClose() }
  return (
    <Dialog
      open={open}
      onClose={close}
      title={t('docFilter.title')}
      footer={
        <>
          <Button disabled={ticked.length === 0} onClick={() => { update([]) }}>{t('docFilter.clear')}</Button>
          <Button variant="primary" onClick={close}>{t('docFilter.done')}</Button>
        </>
      }
    >
      <div className="space-y-3">
        <p className="text-sm text-zinc-400">{t('docFilter.hint')}</p>
        {docs.length >= docFilterSearchFrom && (
          <input
            type="search"
            aria-label={t('docFilter.find')}
            placeholder={t('docFilter.find')}
            className={inputClass}
            value={text}
            onChange={(e) => { setText(e.target.value) }}
          />
        )}
        {docs.length === 0 && <p className="text-sm text-zinc-400">{t('emptyFiltered')}</p>}
        {docs.length > 0 && shown.length === 0 && <p className="text-sm text-zinc-400">{t('docFilter.noMatch')}</p>}
        <ul className="space-y-2">
          {shown.map((d) => {
            const on = ticked.includes(d.id)
            return (
              <li key={d.id} className="[overflow-wrap:anywhere]">
                <Checkbox label={d.title} checked={on} disabled={!on && full} onChange={(v) => { toggle(d.id, v) }} />
              </li>
            )
          })}
        </ul>
      </div>
    </Dialog>
  )
}

function DocumentRow({ doc, vehicle, onEdit, onDelete }: { doc: LibraryDocument; vehicle: Vehicle | null | undefined; onEdit: () => void; onDelete: () => void }) {
  const { t } = useTranslation(['library', 'common'])
  const fmt = useFormat()
  const { instance } = useSession()
  const reindex = useReindex()
  const errorText = useErrorText()
  const vehicleLabel = doc.vehicle_id === null ? t('allVehicles') : vehicle ? vehicleName(vehicle) : null
  const meta = [
    vehicleLabel,
    doc.page_count > 0 ? t('document.pages', { count: doc.page_count, formatted: fmt.number(doc.page_count) }) : null,
    sizeLabel(doc.size_bytes, fmt),
    t(`source.${doc.source}`, { defaultValue: doc.source }),
  ].filter((s): s is string => !!s)
  const canReindex = doc.can_edit && (doc.status === 'ready' || doc.status === 'failed')

  return (
    <li className="flex flex-col gap-2 px-4 py-3 sm:flex-row sm:items-start sm:justify-between" data-testid="library-document">
      <div className="min-w-0 space-y-1">
        <Link to={`/library/${String(doc.id)}`} className="focus-ring inline-flex items-center gap-2 rounded font-medium text-zinc-100 hover:text-sky-300">
          <FileText size={16} className="shrink-0 text-zinc-500" aria-hidden />
          <span className="break-words">{doc.title}</span>
        </Link>
        <p className="text-xs text-zinc-400">{meta.join(' · ')}</p>
        {doc.note && <p className="whitespace-pre-line text-sm text-zinc-300">{doc.note}</p>}
        <div className="flex flex-wrap items-center gap-2">
          <StatusBadge doc={doc} />
          {doc.pages_without_text > 0 && (
            <span className="text-xs text-amber-300" title={instance.ocr ? t('ocr.available') : t('ocr.unavailable')}>
              {t('document.withoutText', { count: fmt.number(doc.pages_without_text), total: fmt.number(doc.page_count) })}
            </span>
          )}
        </div>
        {reindex.isError && <p role="alert" className="text-xs text-red-400">{errorText(reindex.error)}</p>}
      </div>
      <div className="flex shrink-0 items-center gap-1">
        <a href={libraryFileUrl(doc.id, true)} className={actionLinkClass} aria-label={t('actions.download')} title={t('actions.download')}>
          <Download size={16} />
        </a>
        {canReindex && (
          <IconButton aria-label={t('actions.reindex')} title={t('actions.reindex')} disabled={reindex.isPending} onClick={() => { reindex.mutate(doc.id) }}>
            <RefreshCw size={16} />
          </IconButton>
        )}
        {doc.can_edit && (
          <IconButton aria-label={t('actions.edit')} title={t('actions.edit')} onClick={onEdit}>
            <Pencil size={16} />
          </IconButton>
        )}
        {doc.can_delete && (
          <IconButton aria-label={t('actions.delete')} title={t('actions.delete')} onClick={onDelete}>
            <Trash2 size={16} />
          </IconButton>
        )}
      </div>
    </li>
  )
}

interface SearchResultsProps {
  hits: LibrarySearchHit[]
  query: string
  truncated: boolean
  pending: boolean
  error: string | null
  onRetry: () => void
  vehicleById: Map<number, Vehicle>
}

function SearchResults({ hits, query, truncated, pending, error, onRetry, vehicleById }: SearchResultsProps) {
  const { t } = useTranslation('library')
  if (pending) return <Loading />
  if (error) return <ErrorBanner message={error} onRetry={onRetry} />
  if (hits.length === 0) return <EmptyState title={t('search.noResults')} />
  return (
    <div className="space-y-3">
      <ul className="divide-y divide-zinc-800 rounded-lg border border-zinc-800 bg-zinc-900">
        {hits.map((h) => {
          const v = h.vehicle_id === null ? null : vehicleById.get(h.vehicle_id)
          return (
            <li key={`${String(h.document_id)}-${String(h.page)}`}>
              <Link
                to={libraryHitPath(h.document_id, h.page, query)}
                className="focus-ring block space-y-1 px-4 py-3 hover:bg-zinc-800/60"
                data-testid="library-hit"
              >
                <span className="flex flex-wrap items-center gap-2">
                  <span className="min-w-0 font-medium text-zinc-100 [overflow-wrap:anywhere]">{h.document_title}</span>
                  <Badge tone="sky">{t('search.page', { page: h.page })}</Badge>
                  {h.match === 'caption' && <Badge tone="amber">{t('search.inCaption')}</Badge>}
                  <span className="text-xs text-zinc-400">{h.vehicle_id === null ? t('allVehicles') : v ? vehicleName(v) : null}</span>
                </span>
                <span className="block text-sm text-zinc-300 [overflow-wrap:anywhere]"><HighlightExcerpt text={h.excerpt} query={query} /></span>
              </Link>
            </li>
          )
        })}
      </ul>
      {truncated && <Notice>{t('search.truncated')}</Notice>}
    </div>
  )
}
