import { useCallback, useEffect, useRef, useState } from 'react'
import { useParams, useSearchParams } from 'react-router'
import { useTranslation } from 'react-i18next'
import { ChevronLeft, ChevronRight, Download, ListTree, Minus, Plus, RefreshCw, X } from 'lucide-react'
import { useSession } from '../../app/session'
import { BackLink } from '../../components/BackLink'
import { Button, IconButton } from '../../components/Button'
import { inputBaseClass } from '../../components/Field'
import { ErrorBanner, Loading, Notice } from '../../components/ui'
import { libraryFileUrl } from '../../lib/api'
import { useErrorText } from '../../lib/errors'
import { vehicleName } from '../../lib/types'
import { useVehicles } from '../vehicles/hooks'
import { useLibraryBookmarks, useLibraryDocument, useLibraryPages, useReindex } from './hooks'
import { PagePanel } from './PagePanel'
import { openPdf, outlinePage, type PdfHandle, type PdfOutlineEntry } from './pdf'
import { PdfPages } from './PdfPages'
import { StatusBadge } from './StatusBadge'

const linkButtonClass = 'focus-ring inline-flex h-8 items-center justify-center gap-2 rounded-md border border-zinc-700 bg-zinc-900 px-2.5 text-sm font-medium text-zinc-100 hover:bg-zinc-800'
const zoomLevels = [50, 75, 100, 125, 150, 200, 250, 300]
const fitWidth = zoomLevels.indexOf(100)
const outlineSideBySide = '(min-width: 80rem)'

function readPage(raw: string | null): number {
  const n = raw && /^\d+$/.test(raw) ? Number(raw) : 1
  return n >= 1 ? n : 1
}

function isTyping(target: EventTarget | null): boolean {
  return target instanceof HTMLElement && (target.isContentEditable || ['INPUT', 'TEXTAREA', 'SELECT'].includes(target.tagName))
}

/**
 * Shows a library document (#170); /library/:id?page=N opens page N,
 * and &q= highlights the search matches on the page (#191).
 */
export function DocumentViewer() {
  const id = Number(useParams().id)
  return <PdfReader key={id} id={id} />
}

function PdfReader({ id }: { id: number }) {
  const { t } = useTranslation(['library', 'common'])
  const errorText = useErrorText()
  const { instance } = useSession()
  const [params, setParams] = useSearchParams()
  const requested = readPage(params.get('page'))
  const q = params.get('q')?.trim() ?? ''

  const docQuery = useLibraryDocument(id)
  const doc = docQuery.data
  const pages = useLibraryPages(id, doc?.status)
  const bookmarks = useLibraryBookmarks(id)
  const vehicles = useVehicles('all')
  const reindex = useReindex()

  const [pdf, setPdf] = useState<PdfHandle | null>(null)
  const [pdfError, setPdfError] = useState(false)
  const [outline, setOutline] = useState<PdfOutlineEntry[]>([])
  const [showOutline, setShowOutline] = useState(() => window.matchMedia(outlineSideBySide).matches)
  const [zoom, setZoom] = useState(fitWidth)
  const [jump, setJump] = useState(0)
  const [matchCount, setMatchCount] = useState<number | null>(null)
  const areaRef = useRef<HTMLDivElement>(null)
  const zoomPercent = zoomLevels[zoom] ?? 100
  const outlineRequest = useRef({ sequence: 0 })

  // The PDF loads once per document; status polling doesn't reload it.
  const ready = doc !== undefined
  useEffect(() => {
    if (!ready) return
    // A cancelled job (StrictMode, switching documents) must not touch the state.
    let active = true
    const request = outlineRequest.current
    const job = openPdf(libraryFileUrl(id))
    job.promise.then((h) => { if (active) setPdf(h) }, (err: unknown) => {
      if (!active) return
      console.warn('torq: PDF failed to load', err)
      setPdfError(true)
    })
    return () => {
      active = false
      request.sequence++
      job.cancel()
      setPdf(null)
      setPdfError(false)
    }
  }, [id, ready])

  useEffect(() => {
    if (!pdf) return
    let active = true
    pdf.doc.getOutline().then((items: PdfOutlineEntry[] | null) => {
      if (active) setOutline(items ?? [])
    }, (err: unknown) => {
      if (active) console.warn('torq: PDF outline failed to load', err)
    })
    return () => { active = false }
  }, [pdf])

  const total = pdf?.numPages ?? doc?.page_count ?? 0
  const page = total > 0 ? Math.min(requested, total) : requested

  const setPage = useCallback((n: number) => {
    outlineRequest.current.sequence++
    setParams((prev) => {
      const next = new URLSearchParams(prev)
      next.set('page', String(n))
      return next
    }, { replace: true })
  }, [setParams])

  const goTo = useCallback((n: number) => {
    setJump((value) => value + 1)
    setPage(n)
  }, [setPage])

  const jumpToChapter = async (dest: NonNullable<PdfOutlineEntry['dest']>) => {
    if (!pdf) return
    const request = ++outlineRequest.current.sequence
    try {
      const target = await outlinePage(pdf, dest)
      if (request !== outlineRequest.current.sequence || target === null) return
      goTo(target)
      if (!window.matchMedia(outlineSideBySide).matches) setShowOutline(false)
    } catch (err) {
      if (request === outlineRequest.current.sequence) console.warn('torq: PDF outline destination failed to load', err)
    }
  }

  const clearHighlight = () => {
    setParams((prev) => {
      const next = new URLSearchParams(prev)
      next.delete('q')
      return next
    }, { replace: true })
  }

  // Keep the URL on a page that exists.
  useEffect(() => {
    if (total > 0 && requested > total) setPage(total)
  }, [requested, total, setPage])

  // ← and → flip pages unless the user is typing.
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.altKey || e.ctrlKey || e.metaKey || e.shiftKey || isTyping(e.target)) return
      const area = areaRef.current
      if (area && e.target === area && area.scrollWidth > area.clientWidth) return
      if (e.key === 'ArrowLeft' && page > 1) goTo(page - 1)
      else if (e.key === 'ArrowRight' && page < total) goTo(page + 1)
      else return
      e.preventDefault()
    }
    window.addEventListener('keydown', onKey)
    return () => { window.removeEventListener('keydown', onKey) }
  }, [page, total, goTo])

  const [typed, setTyped] = useState<string | null>(null)
  const commitPage = () => {
    const n = Number(typed)
    if (typed !== null && Number.isInteger(n) && n >= 1 && total > 0) goTo(Math.min(n, total))
    setTyped(null)
  }

  if (docQuery.isPending) return <Loading />
  if (docQuery.isError) return <ErrorBanner message={errorText(docQuery.error)} onRetry={() => void docQuery.refetch()} />
  if (!doc) return null

  const vehicle = doc.vehicle_id === null ? null : vehicles.data?.items.find((v) => v.id === doc.vehicle_id)
  const current = pages.data?.find((p) => p.page === page)
  const canReindex = doc.can_edit && (doc.status === 'ready' || doc.status === 'failed')
  const bookmarkList = bookmarks.data ?? []

  return (
    <div className="space-y-3">
      <div className="flex flex-wrap items-center justify-between gap-x-4 gap-y-2">
        <div className="min-w-0">
          <BackLink fallback="/library" />
          <h1 className="break-words text-xl font-semibold tracking-tight text-zinc-100">{doc.title}</h1>
          <p className="flex flex-wrap items-center gap-2 text-sm text-zinc-400">
            <span>{doc.vehicle_id === null ? t('allVehicles') : vehicle ? vehicleName(vehicle) : null}</span>
            {doc.status !== 'ready' && <StatusBadge doc={doc} />}
          </p>
        </div>
        <div className="flex flex-wrap gap-2">
          {canReindex && (
            <Button size="sm" onClick={() => { reindex.mutate(doc.id) }} disabled={reindex.isPending}>
              <RefreshCw size={16} aria-hidden />
              {t('actions.reindex')}
            </Button>
          )}
          <a href={libraryFileUrl(doc.id, true)} className={linkButtonClass}>
            <Download size={16} aria-hidden />
            {t('actions.download')}
          </a>
        </div>
      </div>
      {reindex.isError && <ErrorBanner message={errorText(reindex.error)} />}

      <PagePanel
        doc={doc}
        page={page}
        pageInfo={current}
        bookmarks={bookmarkList}
        bookmarksError={bookmarks.isError ? errorText(bookmarks.error) : null}
        canWrite={doc.can_edit && !instance.demo_mode}
        onJump={(n) => {
          goTo(n)
          areaRef.current?.scrollIntoView({ block: 'start' })
        }}
      />

      <div className="flex flex-wrap items-center gap-x-3 gap-y-1 rounded-lg border border-zinc-800 bg-zinc-900 p-1">
        {outline.length > 0 && (
          <IconButton
            aria-label={t('viewer.outline')}
            title={t('viewer.outline')}
            aria-expanded={showOutline}
            className={showOutline ? 'bg-zinc-800 text-zinc-100' : ''}
            onClick={() => { setShowOutline((shown) => !shown) }}
          >
            <ListTree size={18} />
          </IconButton>
        )}
        <div className="flex items-center gap-1">
          <IconButton aria-label={t('viewer.prev')} disabled={page <= 1} onClick={() => { goTo(page - 1) }}>
            <ChevronLeft size={18} />
          </IconButton>
          <form onSubmit={(e) => { e.preventDefault(); commitPage() }} className="flex shrink-0 items-center gap-2 text-sm text-zinc-400">
            <div className="w-16">
              <input
                aria-label={t('viewer.pageNumber')}
                inputMode="numeric"
                className={`${inputBaseClass} h-8 text-center`}
                value={typed ?? String(page)}
                onChange={(e) => { setTyped(e.target.value) }}
                onBlur={commitPage}
              />
            </div>
            {total > 0 && <span className="whitespace-nowrap">{t('viewer.of', { total })}</span>}
          </form>
          <IconButton aria-label={t('viewer.next')} disabled={total === 0 || page >= total} onClick={() => { goTo(page + 1) }}>
            <ChevronRight size={18} />
          </IconButton>
        </div>
        <div className="flex items-center rounded-md border border-zinc-700">
          <IconButton aria-label={t('viewer.zoomOut')} title={t('viewer.zoomOut')} disabled={!pdf || zoom === 0} onClick={() => { setZoom((level) => Math.max(0, level - 1)) }}>
            <Minus size={16} />
          </IconButton>
          <Button size="sm" variant="ghost" className="tabular-nums" aria-label={t('viewer.fitWidthAtZoom', { zoom: zoomPercent })} title={t('viewer.fitWidth')} disabled={!pdf} onClick={() => { setZoom(fitWidth) }}>
            {t('viewer.zoomPercent', { zoom: zoomPercent })}
          </Button>
          <IconButton aria-label={t('viewer.zoomIn')} title={t('viewer.zoomIn')} disabled={!pdf || zoom === zoomLevels.length - 1} onClick={() => { setZoom((level) => Math.min(zoomLevels.length - 1, level + 1)) }}>
            <Plus size={16} />
          </IconButton>
        </div>
        {q && (
          <span className="flex min-w-0 items-center gap-2 rounded-md border border-amber-500/40 bg-amber-500/10 py-1 pl-3 pr-1 text-sm text-amber-200" data-testid="library-highlight">
            <span className="min-w-0 [overflow-wrap:anywhere]">{t('viewer.highlighting', { term: q })}</span>
            {matchCount === 0 && <span className="text-amber-300/80">{t('viewer.noMatchesOnPage')}</span>}
            <IconButton aria-label={t('viewer.clearHighlight')} onClick={clearHighlight}>
              <X size={16} />
            </IconButton>
          </span>
        )}
      </div>

      <div className="flex flex-col gap-3 xl:flex-row xl:items-start">
        {showOutline && outline.length > 0 && (
          <nav
            aria-label={t('viewer.outline')}
            className="max-h-[35dvh] overflow-y-auto rounded-lg border border-zinc-800 bg-zinc-900 p-2 xl:max-h-[76dvh] xl:w-56 xl:shrink-0"
          >
            <OutlineList entries={outline} onJump={(dest) => { void jumpToChapter(dest) }} />
          </nav>
        )}
        <div
          ref={areaRef}
          role="region"
          aria-label={t('viewer.readingArea')}
          tabIndex={0}
          className="focus-ring max-h-[76dvh] min-w-0 flex-1 scroll-mt-16 overflow-auto rounded-lg bg-zinc-950 [overflow-anchor:none] [scrollbar-gutter:stable] md:scroll-mt-4"
        >
          {pdfError && <ErrorBanner message={t('viewer.loadFailed')} />}
          {!pdf && !pdfError && (
            <div className="flex items-center gap-2 py-8 text-sm text-zinc-400" role="status">{t('viewer.loading')}</div>
          )}
          {pdf && (
            <PdfPages
              areaRef={areaRef}
              pdf={pdf}
              page={page}
              jump={jump}
              zoom={zoomPercent}
              query={q}
              onScrollPage={setPage}
              onMatchCount={setMatchCount}
            />
          )}
        </div>
      </div>
      {current && !current.has_text && (
        <Notice tone="amber">
          {t('viewer.noTextHint')} {instance.ocr ? t('ocr.available') : t('ocr.unavailable')}
        </Notice>
      )}
    </div>
  )
}

function OutlineList({ entries, onJump }: { entries: PdfOutlineEntry[]; onJump: (dest: NonNullable<PdfOutlineEntry['dest']>) => void }) {
  return (
    <ul className="space-y-0.5">
      {entries.map(({ title, dest, items }, index) => (
        <li key={index} className="text-sm [overflow-wrap:anywhere]">
          {dest !== null ? (
            <button type="button" className="focus-ring w-full rounded px-2 py-1.5 text-left text-zinc-200 hover:bg-zinc-800" onClick={() => { onJump(dest) }}>
              {title}
            </button>
          ) : <span className="block px-2 py-1.5 text-zinc-400">{title}</span>}
          {items.length > 0 && (
            <div className="ml-2 border-l border-zinc-700 pl-2">
              <OutlineList entries={items} onJump={onJump} />
            </div>
          )}
        </li>
      ))}
    </ul>
  )
}
