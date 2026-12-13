import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState, type RefObject } from 'react'
import { useTranslation } from 'react-i18next'
import { ErrorBanner } from '../../components/ui'
import { renderPage, renderTextLayer, type PdfHandle } from './pdf'
import { markMatches, matchRuns } from './textMatches'

const pageGap = 12
const defaultAspect = 792 / 612

interface PagePosition {
  top: number
  height: number
}

function pagePositions(total: number, width: number, aspects: Record<number, number>): PagePosition[] {
  const positions: PagePosition[] = []
  let top = 0
  for (let page = 1; page <= total; page++) {
    const height = Math.max(1, Math.floor(width * (aspects[page] ?? defaultAspect)))
    positions.push({ top, height })
    top += height + pageGap
  }
  return positions
}

// Find the page at a vertical offset without scanning the entire manual on scroll.
function pageAt(positions: PagePosition[], offset: number): number {
  let first = 0
  let last = positions.length
  while (first + 1 < last) {
    const middle = Math.floor((first + last) / 2)
    if ((positions[middle]?.top ?? Infinity) <= offset) first = middle
    else last = middle
  }
  return first + 1
}

interface PdfPagesProps {
  areaRef: RefObject<HTMLDivElement | null>
  pdf: PdfHandle
  page: number
  jump: number
  zoom: number
  query: string
  onScrollPage: (page: number) => void
  onMatchCount: (count: number | null) => void
}

export function PdfPages({ areaRef, pdf, page, jump, zoom, query, onScrollPage, onMatchCount }: PdfPagesProps) {
  const { t } = useTranslation('library')
  const [size, setSize] = useState({ width: 0, height: 0 })
  const [aspects, setAspects] = useState<Record<number, number>>({})
  const [range, setRange] = useState({ first: page, last: page })
  const activeScroll = useRef({ page, top: 0, left: 0 })
  const pendingMatch = useRef<number | null>(null)
  const width = Math.round(size.width * zoom / 100)

  useLayoutEffect(() => {
    const area = areaRef.current
    if (!area) return
    const measure = () => {
      const { clientWidth: width, clientHeight: height } = area
      setSize((prev) => prev.width === width && prev.height === height ? prev : { width, height })
    }
    measure()
    if (typeof ResizeObserver === 'undefined') {
      window.addEventListener('resize', measure)
      return () => { window.removeEventListener('resize', measure) }
    }
    const observer = new ResizeObserver(measure)
    observer.observe(area)
    return () => { observer.disconnect() }
  }, [areaRef])

  const positions = useMemo(() => pagePositions(pdf.numPages, width, aspects), [aspects, pdf.numPages, width])

  const updateRange = useCallback((top: number, height: number) => {
    const first = Math.max(1, pageAt(positions, top) - 1)
    const last = Math.min(pdf.numPages, pageAt(positions, top + height) + 1)
    setRange((prev) => prev.first === first && prev.last === last ? prev : { first, last })
  }, [positions, pdf.numPages])

  const previous = useRef<{ positions: PagePosition[]; width: number; jump: number; query: string } | null>(null)
  useLayoutEffect(() => {
    const area = areaRef.current
    const position = positions[page - 1]
    if (!area || !position || width <= 0) return
    const prior = previous.current
    const current = activeScroll.current
    const navigated = !prior || prior.jump !== jump || current.page !== page
    if (navigated) {
      area.scrollTop = position.top
      area.scrollLeft = 0
    } else if (positions !== prior.positions) {
      const anchor = pageAt(prior.positions, current.top)
      const before = prior.positions[anchor - 1]
      const after = positions[anchor - 1]
      if (before && after) area.scrollTop = after.top + (current.top - before.top) * after.height / before.height
      if (width !== prior.width) {
        area.scrollLeft = (current.left + area.clientWidth / 2) * width / prior.width - area.clientWidth / 2
      }
    }
    if (navigated || prior.query !== query) pendingMatch.current = query ? page : null
    previous.current = { positions, width, jump, query }
    activeScroll.current = { page, top: area.scrollTop, left: area.scrollLeft }
    updateRange(area.scrollTop, area.clientHeight)
  }, [areaRef, jump, page, positions, query, size.height, updateRange, width])

  useLayoutEffect(() => {
    const area = areaRef.current
    if (!area || width <= 0) return
    const onScroll = () => {
      const { scrollTop: top, scrollLeft: left, clientHeight } = area
      const old = activeScroll.current
      const visible = pageAt(positions, top + 1)
      activeScroll.current = { page: visible, top, left }
      updateRange(top, clientHeight)
      if (visible !== old.page) {
        pendingMatch.current = null
        onScrollPage(visible)
      }
    }
    area.addEventListener('scroll', onScroll)
    return () => { area.removeEventListener('scroll', onScroll) }
  }, [areaRef, onScrollPage, positions, updateRange, width])

  const onAspect = useCallback((page: number, aspect: number) => {
    setAspects((prev) => prev[page] === aspect ? prev : { ...prev, [page]: aspect })
  }, [])

  const reportMatch = useCallback((count: number | null, first: HTMLElement | null) => {
    onMatchCount(count)
    const area = areaRef.current
    if (!first || !area || pendingMatch.current !== page) return
    pendingMatch.current = null
    const viewport = area.getBoundingClientRect()
    const match = first.getBoundingClientRect()
    area.scrollLeft += match.left - viewport.left - (area.clientWidth - match.width) / 2
    const top = area.scrollTop + match.top - viewport.top - (area.clientHeight - match.height) / 2
    area.scrollTop = Math.max(positions[page - 1]?.top ?? 0, top)
  }, [areaRef, onMatchCount, page, positions])

  const lastPage = positions.at(-1)
  if (width <= 0 || !lastPage) return null
  // Leave enough space to bring the last page to the top at low zoom.
  const height = pdf.numPages > 1
    ? `calc(${String(lastPage.top)}px + max(${String(lastPage.height)}px, 76dvh))`
    : lastPage.height
  return (
    <div className="relative mx-auto" style={{ width, height }}>
      {positions.slice(range.first - 1, range.last).map(({ top, height }, index) => {
        const n = range.first + index
        return (
          <div
            key={n}
            role="group"
            aria-label={t('viewer.pageLabel', { page: n })}
            className="absolute inset-x-0 overflow-clip bg-white"
            style={{ top, height }}
          >
            <PdfPageView pdf={pdf} page={n} width={width} query={query} active={n === page} onAspect={onAspect} reportMatch={reportMatch} />
          </div>
        )
      })}
    </div>
  )
}

interface PdfPageViewProps {
  pdf: PdfHandle
  page: number
  width: number
  query: string
  active: boolean
  onAspect: (page: number, aspect: number) => void
  reportMatch: (count: number | null, first: HTMLElement | null) => void
}

function PdfPageView({ pdf, page, width, query, active, onAspect, reportMatch }: PdfPageViewProps) {
  const { t } = useTranslation('library')
  const canvasRef = useRef<HTMLCanvasElement>(null)
  const textRef = useRef<HTMLDivElement>(null)
  const [renderError, setRenderError] = useState(false)
  const [matches, setMatches] = useState<{ query: string; width: number; count: number; first: HTMLElement | null } | null>(null)

  useEffect(() => {
    const canvas = canvasRef.current
    if (!canvas) return
    setRenderError(false)
    let live = true
    const job = renderPage(pdf, page, canvas, width, (aspect) => { if (live) onAspect(page, aspect) })
    job.promise.catch((err: unknown) => {
      if (!live) return
      console.warn(`torq: page ${String(page)} failed to render`, err)
      setRenderError(true)
    })
    return () => { live = false; job.cancel() }
  }, [onAspect, pdf, page, width])

  useEffect(() => {
    const layer = textRef.current
    if (!layer) return
    let live = true
    setMatches(null)
    const job = renderTextLayer(pdf, page, layer, width)
    job.promise.then((result) => {
      if (!live || !result || !query) return
      const matches = matchRuns(result.runs, query)
      const first = markMatches(result.spans, matches)
      setMatches({ query, width, count: matches.length, first })
    }, (err: unknown) => {
      if (live) console.warn(`torq: text layer of page ${String(page)} failed to render`, err)
    })
    return () => { live = false; job.cancel() }
  }, [pdf, page, width, query])

  useEffect(() => {
    if (!active) return
    const current = matches?.query === query && matches.width === width ? matches : null
    reportMatch(current?.count ?? null, current?.first ?? null)
  }, [active, matches, query, reportMatch, width])

  return (
    <>
      {renderError && <ErrorBanner message={t('viewer.loadFailed')} />}
      <canvas ref={canvasRef} className="block max-w-none" />
      <div ref={textRef} className="textLayer" />
    </>
  )
}
