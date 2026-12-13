import type { ReactNode } from 'react'
import type { SearchHit } from '../../lib/types'

export interface HighlightRange {
  start: number
  end: number
}

/**
 * Returns the app route for a search hit; library hits open the viewer on
 * their page, with query to highlight its matches there (#191).
 */
export function searchHitPath(hit: SearchHit, query?: string): string {
  if (hit.kind === 'library') return libraryHitPath(hit.id, hit.page, query)
  if (hit.kind === 'service') return `/service/${String(hit.id)}`
  if (hit.kind === 'project') return `/repairs/${String(hit.id)}`
  // The remaining kinds always name their vehicle.
  if (!hit.vehicle) return '/search'
  switch (hit.kind) {
    case 'vehicle':
      return `/vehicles/${String(hit.vehicle.id)}`
    case 'accessory':
      return `/vehicles/${String(hit.vehicle.id)}/accessories/${String(hit.id)}`
    case 'spec':
      return `/vehicles/${String(hit.vehicle.id)}/specs`
  }
}

/** Returns the viewer route for a library search hit: /library/:id?page=N&q=query. */
export function libraryHitPath(documentId: number, page?: number, query?: string): string {
  const params = new URLSearchParams()
  if (page !== undefined) params.set('page', String(page))
  const q = query?.trim()
  if (q) params.set('q', q)
  const search = params.toString()
  return `/library/${String(documentId)}${search ? `?${search}` : ''}`
}

function normalizePart(s: string): string {
  return s.toLowerCase().replace(/[ .-]/g, '')
}

function parseQueryTerms(query: string): string[] {
  const parts: string[] = []
  let cur = ''
  let quoted = false

  for (const ch of query.trim()) {
    if (ch === '"') {
      quoted = !quoted
    } else if (!quoted && /\s/.test(ch)) {
      if (cur.length > 0) {
        parts.push(cur.toLowerCase())
        cur = ''
      }
    } else {
      cur += ch
    }
  }
  if (cur.length > 0) {
    parts.push(cur.toLowerCase())
  }
  return parts
}

function findRawMatches(text: string, needle: string, out: HighlightRange[]): void {
  if (!needle) return
  const lower = text.toLowerCase()
  if (lower.length !== text.length) {
    // Rare Unicode expansion (e.g. İ): map lowered code-unit offsets back to original text.
    const lowerToOrig: number[] = []
    for (let i = 0; i < text.length; i++) {
      const lc = text.charAt(i).toLowerCase()
      for (let j = 0; j < lc.length; j++) lowerToOrig.push(i)
    }
    let pos = 0
    while (pos <= lower.length - needle.length) {
      const idx = lower.indexOf(needle, pos)
      if (idx === -1) break
      const start = lowerToOrig[idx]
      const endOrig = lowerToOrig[idx + needle.length - 1]
      if (start !== undefined && endOrig !== undefined) {
        out.push({ start, end: endOrig + 1 })
      }
      pos = idx + needle.length
    }
    return
  }

  let pos = 0
  while (pos <= lower.length - needle.length) {
    const idx = lower.indexOf(needle, pos)
    if (idx === -1) break
    out.push({ start: idx, end: idx + needle.length })
    pos = idx + needle.length
  }
}

interface NormalizedText {
  norm: string
  normToOrig: number[]
}

function buildNormalizedText(text: string): NormalizedText {
  const chars: string[] = []
  const normToOrig: number[] = []
  for (let i = 0; i < text.length; i++) {
    const ch = text.charAt(i)
    if (ch === ' ' || ch === '-' || ch === '.') continue
    const lower = ch.toLowerCase()
    for (let j = 0; j < lower.length; j++) {
      chars.push(lower.charAt(j))
      normToOrig.push(i)
    }
  }
  return { norm: chars.join(''), normToOrig }
}

function findNormalizedMatches(
  text: string,
  indexed: NormalizedText,
  needle: string,
  requireNoWhitespace: boolean,
  out: HighlightRange[],
): void {
  if (needle.length < 2) return
  let pos = 0
  while (pos <= indexed.norm.length - needle.length) {
    const idx = indexed.norm.indexOf(needle, pos)
    if (idx === -1) break
    const start = indexed.normToOrig[idx]
    const endOrig = indexed.normToOrig[idx + needle.length - 1]
    if (start !== undefined && endOrig !== undefined) {
      const end = endOrig + 1
      if (!requireNoWhitespace || !/\s/.test(text.slice(start, end))) {
        out.push({ start, end })
      }
    }
    pos = idx + needle.length
  }
}

/**
 * Finds sorted, non-overlapping case-insensitive match ranges for parsed query
 * terms (splitting outside double quotes) and normalized part-number matches
 * (ignoring spaces, dashes, and dots).
 */
export function highlightRanges(text: string, query: string): HighlightRange[] {
  if (!text) return []
  const terms = parseQueryTerms(query)
  if (terms.length === 0) return []

  const ranges: HighlightRange[] = []
  const indexed = buildNormalizedText(text)

  for (const term of terms) {
    findRawMatches(text, term, ranges)
    const normTerm = normalizePart(term)
    // Skip single-term normalization for quoted multi-word phrases unless it looks like a part number.
    const isQuotedProse = /\s/.test(term) && !/[\d.-]/.test(term)
    if (!isQuotedProse) {
      findNormalizedMatches(text, indexed, normTerm, false, ranges)
    }
  }

  if (terms.length > 1) {
    const normFull = normalizePart(query.replace(/"/g, '').trim())
    findNormalizedMatches(text, indexed, normFull, true, ranges)
  }

  if (ranges.length === 0) return []
  ranges.sort((a, b) => a.start - b.start || a.end - b.end)

  const merged: HighlightRange[] = []
  for (const r of ranges) {
    const prev = merged[merged.length - 1]
    if (prev && r.start <= prev.end) {
      if (r.end > prev.end) prev.end = r.end
    } else {
      merged.push({ start: r.start, end: r.end })
    }
  }
  return merged
}

/** Renders text with query match ranges highlighted in <mark>. */
export function HighlightExcerpt({ text, query }: { text: string; query: string }) {
  const ranges = highlightRanges(text, query)
  if (ranges.length === 0) return <>{text}</>

  const nodes: ReactNode[] = []
  let cursor = 0
  for (const r of ranges) {
    if (r.start > cursor) {
      nodes.push(text.slice(cursor, r.start))
    }
    nodes.push(
      <mark key={r.start} className="rounded-sm bg-amber-500/25 px-0.5 text-amber-200">
        {text.slice(r.start, r.end)}
      </mark>,
    )
    cursor = r.end
  }
  if (cursor < text.length) {
    nodes.push(text.slice(cursor))
  }
  return <>{nodes}</>
}
