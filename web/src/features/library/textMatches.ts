// Search matches on a PDF page's text layer (#191). pdf.js splits a page's
// text into runs (one span each); a match can cover parts of several runs, so
// the runs are matched as one text and the matches are mapped back.

import { highlightRanges } from '../search/highlight'

/** One text item of a page: its text and whether a line ends after it. */
export interface TextRun {
  str: string
  eol: boolean
}

/** The part [start, end) of run number `run` that belongs to a match. */
export interface RunPiece {
  run: number
  start: number
  end: number
}

/**
 * Matches query against the runs' joined text (a line end counts as a space,
 * so phrases match across lines) with the rules of the search excerpts, and
 * returns each match as its pieces per run, in page order.
 */
export function matchRuns(runs: readonly TextRun[], query: string): RunPiece[][] {
  const starts: number[] = []
  let text = ''
  for (const r of runs) {
    starts.push(text.length)
    text += r.str
    if (r.eol) text += ' '
  }
  const matches: RunPiece[][] = []
  let first = 0 // the first run that can still overlap a match; matches are sorted
  for (const range of highlightRanges(text, query)) {
    const pieces: RunPiece[] = []
    for (let i = first; i < runs.length; i++) {
      const runStart = starts[i] ?? 0
      const runEnd = runStart + (runs[i]?.str.length ?? 0)
      if (runStart >= range.end) break
      if (runEnd <= range.start) {
        first = i + 1
        continue
      }
      pieces.push({ run: i, start: Math.max(range.start, runStart) - runStart, end: Math.min(range.end, runEnd) - runStart })
    }
    if (pieces.length > 0) matches.push(pieces)
  }
  return matches
}

/**
 * Wraps the matched parts of each run's element in <mark> and returns the
 * first mark of the page (or null). Elements are the text layer's spans, in
 * the order of the runs; a span holds its run's text.
 */
export function markMatches(elements: readonly (HTMLElement | undefined)[], matches: readonly RunPiece[][]): HTMLElement | null {
  const byRun = new Map<number, RunPiece[]>()
  for (const piece of matches.flat()) {
    const list = byRun.get(piece.run)
    if (list) list.push(piece)
    else byRun.set(piece.run, [piece])
  }
  let first: HTMLElement | null = null
  for (const [run, pieces] of byRun) {
    const el = elements[run]
    if (!el) continue
    const text = el.textContent
    const nodes: Node[] = []
    let cursor = 0
    for (const p of pieces) {
      if (p.start > cursor) nodes.push(document.createTextNode(text.slice(cursor, p.start)))
      const mark = document.createElement('mark')
      mark.textContent = text.slice(p.start, p.end)
      nodes.push(mark)
      first ??= mark
      cursor = p.end
    }
    if (cursor < text.length) nodes.push(document.createTextNode(text.slice(cursor)))
    el.replaceChildren(...nodes)
  }
  return first
}
