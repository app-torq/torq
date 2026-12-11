// pdf.js glue for the library viewer. pdf.js (pdfjs-dist, research R5) is
// imported dynamically, so it lands in its own chunk and loads only when a
// document is opened.

import type { PDFDocumentProxy, RenderTask } from 'pdfjs-dist'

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
 * Renders a page to canvas at cssWidth CSS pixels wide (fit width), sharp on
 * high-density screens. Resolves when done, or when cancelled.
 */
export function renderPage(handle: PdfHandle, pageNumber: number, canvas: HTMLCanvasElement, cssWidth: number): PdfJob<void> {
  let task: RenderTask | null = null
  let cancelled = false
  // A function, so the checks after each await see a cancel that happened meanwhile.
  const isCancelled = () => cancelled
  const before = running.get(canvas) ?? Promise.resolve()
  const promise = before.catch(() => undefined).then(async () => {
    if (isCancelled()) return
    const page = await handle.doc.getPage(pageNumber)
    if (isCancelled()) return
    const scale = cssWidth / page.getViewport({ scale: 1 }).width
    const ratio = window.devicePixelRatio || 1
    const viewport = page.getViewport({ scale: scale * ratio })
    canvas.width = Math.floor(viewport.width)
    canvas.height = Math.floor(viewport.height)
    canvas.style.width = `${String(Math.floor(viewport.width / ratio))}px`
    canvas.style.height = `${String(Math.floor(viewport.height / ratio))}px`
    task = page.render({ canvas, viewport })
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
