// pdf.js glue for the library viewer. pdf.js (pdfjs-dist, research R5) is
// imported dynamically, so it lands in its own chunk and loads only when a
// document is opened.

import type { PDFDocumentProxy, RenderTask } from 'pdfjs-dist'
import type { TextRun } from './textMatches'

type PdfJs = typeof import('pdfjs-dist')

let pdfjs: Promise<PdfJs> | null = null

function loadPdfJs(): Promise<PdfJs> {
  pdfjs ??= Promise.all([import('pdfjs-dist'), import('pdfjs-dist/build/pdf.worker.min.mjs?url')]).then(([lib, worker]) => {
    lib.GlobalWorkerOptions.workerSrc = worker.default
    return lib
  })
  return pdfjs
}

/**
 * Where the decoders for JPEG 2000 and JBIG2 images (common in scans) live.
 * The plain JavaScript versions are used, since the CSP allows no
 * WebAssembly; the build copies them there (vite.config.ts, pdfjsDecoders).
 */
function decoderUrl(version: string): string {
  return import.meta.env.DEV ? '/node_modules/pdfjs-dist/wasm/' : `/assets/pdfjs-${version}/`
}

/** An open PDF. */
export interface PdfHandle {
  numPages: number
  doc: PDFDocumentProxy
}

export interface PdfOutlineEntry {
  title: string
  dest: string | unknown[] | null
  items: PdfOutlineEntry[]
}

export async function outlinePage(handle: PdfHandle, dest: NonNullable<PdfOutlineEntry['dest']>): Promise<number | null> {
  const destination = typeof dest === 'string' ? await handle.doc.getDestination(dest) : dest
  const target: unknown = destination?.[0]
  let index: number
  if (typeof target === 'number') {
    index = target
  } else if (target && typeof target === 'object' && 'num' in target && 'gen' in target &&
    typeof target.num === 'number' && typeof target.gen === 'number') {
    index = await handle.doc.getPageIndex({ num: target.num, gen: target.gen })
  } else {
    return null
  }
  return Number.isInteger(index) && index >= 0 && index < handle.numPages ? index + 1 : null
}

/** A running load or render that can be called off. */
export interface PdfJob<T> {
  promise: Promise<T>
  cancel: () => void
}

/** Opens the PDF at url; range requests let large manuals show their first page early. */
export function openPdf(url: string): PdfJob<PdfHandle> {
  let task: { destroy: () => Promise<void> } | null = null
  let cancelled = false
  const promise = loadPdfJs().then(async (lib) => {
    if (cancelled) throw new Error('cancelled')
    const loading = lib.getDocument({ url, withCredentials: true, useWasm: false, wasmUrl: decoderUrl(lib.version) })
    task = loading
    const doc = await loading.promise
    return { numPages: doc.numPages, doc }
  })
  return {
    promise,
    cancel: () => {
      cancelled = true
      void task?.destroy()
    },
  }
}

// The render still running on each canvas: pdf.js refuses a second render on
// a canvas until the first one has stopped.
const running = new WeakMap<HTMLCanvasElement, Promise<unknown>>()

/**
 * Renders a page to canvas at cssWidth CSS pixels wide, sharp on
 * high-density screens. Resolves when done, or when cancelled.
 */
export function renderPage(handle: PdfHandle, pageNumber: number, canvas: HTMLCanvasElement, cssWidth: number, onAspect: (aspect: number) => void): PdfJob<void> {
  let task: RenderTask | null = null
  let cancelled = false
  // A function, so the checks after each await see a cancel that happened meanwhile.
  const isCancelled = () => cancelled
  const before = running.get(canvas) ?? Promise.resolve()
  const promise = before.catch(() => undefined).then(async () => {
    if (isCancelled()) return
    const page = await handle.doc.getPage(pageNumber)
    if (isCancelled()) return
    const natural = page.getViewport({ scale: 1 })
    onAspect(natural.height / natural.width)
    const scale = cssWidth / natural.width
    const viewport = page.getViewport({ scale })
    // Keep zoomed scans within browser canvas limits, including on high-DPI screens.
    const ratio = Math.min(window.devicePixelRatio || 1, 4096 / viewport.width, 4096 / viewport.height)
    canvas.width = Math.max(1, Math.floor(viewport.width * ratio))
    canvas.height = Math.max(1, Math.floor(viewport.height * ratio))
    canvas.style.width = `${String(Math.floor(viewport.width))}px`
    canvas.style.height = `${String(Math.floor(viewport.height))}px`
    task = page.render({ canvas, viewport, transform: [ratio, 0, 0, ratio, 0, 0] })
    try {
      await task.promise
    } catch (err) {
      if (!isCancelled()) throw err
    }
  })
  running.set(canvas, promise)
  return {
    promise,
    cancel: () => {
      cancelled = true
      task?.cancel()
    },
  }
}

/** A page's text layer: its runs of text and the span of each run (#191). */
export interface TextLayerResult {
  runs: TextRun[]
  spans: (HTMLElement | undefined)[]
}

/**
 * Renders the page's selectable text layer into container (a .textLayer
 * element over the canvas), at the same cssWidth as renderPage. Resolves with
 * null when cancelled.
 */
export function renderTextLayer(handle: PdfHandle, pageNumber: number, container: HTMLElement, cssWidth: number): PdfJob<TextLayerResult | null> {
  let layer: { cancel: () => void } | null = null
  let cancelled = false
  const isCancelled = () => cancelled
  const promise = loadPdfJs().then(async (lib) => {
    if (isCancelled()) return null
    const page = await handle.doc.getPage(pageNumber)
    if (isCancelled()) return null
    const content = await page.getTextContent()
    if (isCancelled()) return null
    // CSS pixels, without the devicePixelRatio: the layer lies over the canvas's CSS box.
    const viewport = page.getViewport({ scale: cssWidth / page.getViewport({ scale: 1 }).width })
    container.replaceChildren()
    container.style.setProperty('--total-scale-factor', String(viewport.scale))
    const textLayer = new lib.TextLayer({ textContentSource: content, container, viewport })
    layer = textLayer
    try {
      await textLayer.render()
    } catch (err) {
      if (isCancelled()) return null
      throw err
    }
    if (isCancelled()) return null
    const runs: TextRun[] = []
    for (const item of content.items) {
      if ('str' in item) runs.push({ str: item.str, eol: item.hasEOL })
    }
    return { runs, spans: textLayer.textDivs }
  })
  return {
    promise,
    cancel: () => {
      cancelled = true
      layer?.cancel()
    },
  }
}
