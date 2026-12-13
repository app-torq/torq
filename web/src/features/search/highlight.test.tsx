import { describe, expect, it } from 'vitest'
import { render } from '@testing-library/react'
import type { SearchHit } from '../../lib/types'
import { HighlightExcerpt, highlightRanges, searchHitPath } from './highlight'

function makeHit(kind: SearchHit['kind'], id: number, vehicleId = 7): SearchHit {
  return {
    kind,
    id,
    vehicle: { id: vehicleId, name: 'VW Golf' },
    date: null,
    title: 'Test',
    matched_field: 'title',
    excerpt: 'Test',
  }
}

describe('searchHitPath', () => {
  it('maps each search hit kind to its app route', () => {
    expect(searchHitPath(makeHit('vehicle', 7, 7))).toBe('/vehicles/7')
    expect(searchHitPath(makeHit('service', 42, 7))).toBe('/service/42')
    expect(searchHitPath(makeHit('project', 19, 7))).toBe('/repairs/19')
    expect(searchHitPath(makeHit('accessory', 88, 7))).toBe('/vehicles/7/accessories/88')
    expect(searchHitPath(makeHit('spec', 7, 7))).toBe('/vehicles/7/specs')
  })

  it('opens library hits on their page with the query to highlight', () => {
    const hit: SearchHit = { ...makeHit('library', 3), page: 12 }
    expect(searchHitPath(hit)).toBe('/library/3?page=12')
    expect(searchHitPath(hit, '  ')).toBe('/library/3?page=12')
    expect(searchHitPath(hit, ' "brake pads" ')).toBe('/library/3?page=12&q=%22brake+pads%22')
    expect(searchHitPath(makeHit('library', 3), 'blinker')).toBe('/library/3?q=blinker')
    expect(searchHitPath(makeHit('service', 42), 'blinker')).toBe('/service/42')
  })
})

describe('highlightRanges', () => {
  it('matches a single word case-insensitively', () => {
    expect(highlightRanges('Synthetic Engine Oil 5W-30', 'oil')).toEqual([{ start: 17, end: 20 }])
  })

  it('matches multiple unquoted terms independently and merges overlapping/adjacent ranges', () => {
    expect(highlightRanges('Front brake and rear pads', 'brake pads')).toEqual([
      { start: 6, end: 11 },
      { start: 21, end: 25 },
    ])
    expect(highlightRanges('BrakePads kit', 'brake pads')).toEqual([{ start: 0, end: 9 }])
  })

  it('keeps quoted phrases together instead of splitting on whitespace', () => {
    expect(highlightRanges('Front brake and rear pads', '"brake pads"')).toEqual([])
    expect(highlightRanges('Front brake pads set', '"brake pads"')).toEqual([{ start: 6, end: 16 }])
  })

  it('matches normalized part numbers across spaces, dashes, and dots', () => {
    expect(highlightRanges('OEM 1K0-698-151 front pads', '1K0 698 151')).toEqual([{ start: 4, end: 15 }])
    expect(highlightRanges('OEM 1K0698151 front pads', '1K0 698 151')).toEqual([{ start: 4, end: 13 }])
    expect(highlightRanges('OEM 1K0.698.151 front pads', '1K0-698-151')).toEqual([{ start: 4, end: 15 }])
    expect(highlightRanges('OEM 1K0 698 151 front pads', '1K0698151')).toEqual([{ start: 4, end: 15 }])
  })

  it('treats regex special characters as literals', () => {
    expect(highlightRanges('Contains 100% (OEM) additive', '100% (oem)')).toEqual([
      { start: 9, end: 13 },
      { start: 14, end: 19 },
    ])
  })

  it('returns empty ranges for empty query or no match', () => {
    expect(highlightRanges('Engine oil change', '')).toEqual([])
    expect(highlightRanges('Engine oil change', '   ')).toEqual([])
    expect(highlightRanges('', 'oil')).toEqual([])
    expect(highlightRanges('Engine oil change', 'spark')).toEqual([])
  })
})

describe('HighlightExcerpt', () => {
  it('wraps matched ranges in mark elements and leaves unmatched text plain', () => {
    const { container } = render(<HighlightExcerpt text="Front 1K0-698-151 brake pads" query="1K0 698 151" />)
    const marks = container.querySelectorAll('mark')
    expect(marks).toHaveLength(1)
    expect(marks[0]?.textContent).toBe('1K0-698-151')
    expect(container.textContent).toBe('Front 1K0-698-151 brake pads')
  })

  it('renders plain text when there are no matches', () => {
    const { container } = render(<HighlightExcerpt text="Brake fluid DOT 4" query="coolant" />)
    expect(container.querySelectorAll('mark')).toHaveLength(0)
    expect(container.textContent).toBe('Brake fluid DOT 4')
  })
})
