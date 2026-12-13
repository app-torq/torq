import { useCallback, useEffect, useRef, useState } from 'react'
import { useParams, useSearchParams } from 'react-router'
import { useTranslation } from 'react-i18next'
import { Bookmark, ChevronLeft, ChevronRight, Download, FileX, ListOrdered, MessageSquareText, RefreshCw, X } from 'lucide-react'
import { useSession } from '../../app/session'
import { BackLink } from '../../components/BackLink'
import { Button, IconButton } from '../../components/Button'
import { inputClass } from '../../components/Field'
import { ErrorBanner, Loading, Notice } from '../../components/ui'
import { libraryFileUrl } from '../../lib/api'
import { useErrorText } from '../../lib/errors'
import { vehicleName, type LibraryPage } from '../../lib/types'
import { useVehicles } from '../vehicles/hooks'
import { useLibraryBookmarks, useLibraryDocument, useLibraryPages, useReindex } from './hooks'
import { PagePanel } from './PagePanel'
import { openPdf, renderPage, renderTextLayer, type PdfHandle } from './pdf'
import { StatusBadge } from './StatusBadge'
import { markMatches, matchRuns } from './textMatches'

const linkButtonClass = 'focus-ring inline-flex h-10 items-center justify-center gap-2 rounded-md border border-zinc-700 bg-zinc-900 px-4 text-sm font-medium text-zinc-100 hover:bg-zinc-800'

function readPage(raw: string | null): number {
  const n = raw && /^\d+$/.test(raw) ? Number(raw) : 1
  return n >= 1 ? n : 1
}

function isTyping(target: EventTarget | null): boolean {
  return target instanceof HTMLElement && (target.isContentEditable || ['INPUT', 'TEXTAREA', 'SELECT'].includes(target.tagName))
}

/**
 * Shows a library document page by page (#170); /library/:id?page=N opens page N,
 * and &q= highlights the search matches on the page (#191).
 */
export function DocumentViewer() {
  const { t } = useTranslation(['library', 'common'])
  const errorText = useErrorText()
  const { instance } = useSession()
  const id = Number(useParams().id)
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
  const [renderError, setRenderError] = useState(false)
  const [showPages, setShowPages] = useState(false)

  // The PDF loads once per document; status polling doesn't reload it.
  const ready = doc !== undefined
  useEffect(() => {
    if (!ready) return
    // A cancelled job (StrictMode, switching documents) must not touch the state.
    let active = true
    const job = openPdf(libraryFileUrl(id))
    job.promise.then((h) => { if (active) setPdf(h) }, (err: unknown) => {
      if (!active) return
      console.warn('torq: PDF failed to load', err)
      setPdfError(true)
    })
    return () => {
      active = false
      job.cancel()
      setPdf(null)
      setPdfError(false)
    }
  }, [id, ready])

  const total = pdf?.numPages ?? doc?.page_count ?? 0
  const page = total > 0 ? Math.min(requested, total) : requested

  const goTo = useCallback((n: number) => {
    setParams((prev) => {
      const next = new URLSearchParams(prev)
      next.set('page', String(n))
      return next
    }, { replace: true })
  }, [setParams])

  const clearHighlight = () => {
    setParams((prev) => {
      const next = new URLSearchParams(prev)
      next.delete('q')
      return next
    }, { replace: true })
  }

  // Keep the URL on a page that exists.
  useEffect(() => {
    if (total > 0 && requested > total) goTo(total)
  }, [requested, total, goTo])

  // Fit width: follow the width of the page area.
  const areaRef = useRef<HTMLDivElement>(null)
  const canvasRef = useRef<HTMLCanvasElement>(null)
  const textRef = useRef<HTMLDivElement>(null)
  const [width, setWidth] = useState(0)
  useEffect(() => {
    const el = areaRef.current
    if (!el) return
    const measure = () => { setWidth(el.clientWidth) }
    measure()
    if (typeof ResizeObserver === 'undefined') {
      window.addEventListener('resize', measure)
      return () => { window.removeEventListener('resize', measure) }
    }
    const ro = new ResizeObserver(measure)
    ro.observe(el)
    return () => { ro.disconnect() }
  }, [pdf])

  useEffect(() => {
    const canvas = canvasRef.current
    if (!pdf || !canvas || width <= 0) return
    setRenderError(false)
    let active = true
    const job = renderPage(pdf, page, canvas, width)
    job.promise.catch((err: unknown) => {
      if (!active) return
      console.warn(`torq: page ${String(page)} failed to render`, err)
      setRenderError(true)
    })
    return () => { active = false; job.cancel() }
  }, [pdf, page, width])

  // The selectable text layer over the canvas, with the matches of q marked.
  // null while it renders; the first match scrolls into view once per page and query.
  const [matchCount, setMatchCount] = useState<number | null>(null)
  const scrolledTo = useRef('')
  useEffect(() => {
    const layer = textRef.current
    if (!pdf || !layer || width <= 0) return
    setMatchCount(null)
    let active = true
    const job = renderTextLayer(pdf, page, layer, width)
    job.promise.then((result) => {
      if (!active || !result || !q) return
      const matches = matchRuns(result.runs, q)
      const first = markMatches(result.spans, matches)
      setMatchCount(matches.length)
      const key = `${String(page)}|${q}`
      if (first && scrolledTo.current !== key) {
        scrolledTo.current = key
        first.scrollIntoView({ block: 'center' })
      }
    }, (err: unknown) => {
      if (active) console.warn(`torq: text layer of page ${String(page)} failed to render`, err)
    })
    return () => { active = false; job.cancel() }
  }, [pdf, page, width, q])

  // ← and → flip pages unless the user is typing.
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.altKey || e.ctrlKey || e.metaKey || e.shiftKey || isTyping(e.target)) return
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
  const pageList: LibraryPage[] = (pages.data?.length ?? 0) > 0
    ? (pages.data ?? [])
    : Array.from({ length: total }, (_, i) => ({ page: i + 1, has_text: true, text_source: '', caption: '' }))
  const current = pages.data?.find((p) => p.page === page)
  const canReindex = doc.can_edit && (doc.status === 'ready' || doc.status === 'failed')
  const bookmarkList = bookmarks.data ?? []
  const bookmarkedPages = new Set(bookmarkList.map((b) => b.page))

  return (
    <div className="space-y-4">
      <BackLink fallback="/library" />
      <div className="flex flex-wrap items-end justify-between gap-3">
        <div className="min-w-0">
          <h1 className="break-words text-2xl font-semibold tracking-tight text-zinc-100">{doc.title}</h1>
          <p className="mt-1 flex flex-wrap items-center gap-2 text-sm text-zinc-400">
            <span>{doc.vehicle_id === null ? t('allVehicles') : vehicle ? vehicleName(vehicle) : null}</span>
            {doc.status !== 'ready' && <StatusBadge doc={doc} />}
          </p>
        </div>
        <div className="flex flex-wrap gap-2">
          {canReindex && (
            <Button onClick={() => { reindex.mutate(doc.id) }} disabled={reindex.isPending}>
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

      <div className="flex flex-wrap items-center gap-2">
        <IconButton aria-label={t('viewer.togglePages')} aria-expanded={showPages} className="lg:hidden" onClick={() => { setShowPages((s) => !s) }}>
          <ListOrdered size={18} />
        </IconButton>
        <IconButton aria-label={t('viewer.prev')} disabled={page <= 1} onClick={() => { goTo(page - 1) }}>
          <ChevronLeft size={18} />
        </IconButton>
        <form onSubmit={(e) => { e.preventDefault(); commitPage() }} className="flex shrink-0 items-center gap-2 text-sm text-zinc-400">
          {/* inputClass is w-full, so the wrapper sets the width. */}
          <div className="w-20">
            <input
              aria-label={t('viewer.pageNumber')}
              inputMode="numeric"
              className={`${inputClass} text-center`}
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

      {current && !current.has_text && (
        <Notice tone="amber">
          {t('viewer.noTextHint')} {instance.ocr ? t('ocr.available') : t('ocr.unavailable')}
        </Notice>
      )}

      <div className="flex flex-col gap-4 lg:flex-row">
        <div className="flex min-w-0 flex-1 gap-4">
          <nav
            aria-label={t('viewer.pages')}
            className={`${showPages ? 'block' : 'hidden'} max-h-[75dvh] w-40 shrink-0 overflow-y-auto rounded-lg border border-zinc-800 bg-zinc-900 p-1 lg:block`}
          >
            <ul>
              {pageList.map((p) => (
                <li key={p.page}>
                  <button
                    type="button"
                    aria-current={p.page === page ? 'page' : undefined}
                    onClick={() => { goTo(p.page); setShowPages(false) }}
                    className={`focus-ring flex w-full items-center justify-between gap-2 rounded px-2 py-1 text-left text-sm ${p.page === page ? 'bg-sky-500/15 text-sky-200' : 'text-zinc-300 hover:bg-zinc-800'}`}
                  >
                    <span>{t('viewer.pageLabel', { page: p.page })}</span>
                    <span className="flex items-center gap-1">
                      {bookmarkedPages.has(p.page) && <Bookmark size={14} className="text-sky-400" aria-label={t('viewer.bookmarked')} />}
                      {p.caption !== '' && <MessageSquareText size={14} className="text-zinc-400" aria-label={t('viewer.hasCaption')} />}
                      {!p.has_text && <FileX size={14} className="text-amber-400" aria-label={t('viewer.noText')} />}
                    </span>
                  </button>
                </li>
              ))}
            </ul>
          </nav>
          <div ref={areaRef} className="min-w-0 flex-1">
            {pdfError && <ErrorBanner message={t('viewer.loadFailed')} />}
            {!pdf && !pdfError && (
              <div className="flex items-center gap-2 py-8 text-sm text-zinc-400" role="status">{t('viewer.loading')}</div>
            )}
            {renderError && <ErrorBanner message={t('viewer.loadFailed')} />}
            <div className={`${pdf ? 'block' : 'hidden'} relative w-fit max-w-full`}>
              <canvas ref={canvasRef} className="block max-w-full rounded bg-white shadow" />
              <div ref={textRef} className="textLayer" />
            </div>
          </div>
        </div>
        <PagePanel
          doc={doc}
          page={page}
          pageInfo={current}
          bookmarks={bookmarkList}
          bookmarksError={bookmarks.isError ? errorText(bookmarks.error) : null}
          canWrite={doc.can_edit && !instance.demo_mode}
          onJump={goTo}
        />
      </div>
    </div>
  )
}
