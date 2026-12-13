import { describe, expect, it } from 'vitest'
import { markMatches, matchRuns, type TextRun } from './textMatches'

const run = (str: string, eol = false): TextRun => ({ str, eol })

describe('matchRuns', () => {
  it('maps a match inside one run to that run', () => {
    expect(matchRuns([run('Check the '), run('Blinker relay')], 'blinker')).toEqual([[{ run: 1, start: 0, end: 7 }]])
  })

  it('splits a word spread over several runs', () => {
    expect(matchRuns([run('the Blin'), run('ker relay')], 'blinker')).toEqual([[{ run: 0, start: 4, end: 8 }, { run: 1, start: 0, end: 3 }]])
  })

  it('matches a quoted phrase across a line end, leaving the line end out', () => {
    expect(matchRuns([run('front brake', true), run('pads set')], '"brake pads"')).toEqual([[{ run: 0, start: 6, end: 11 }, { run: 1, start: 0, end: 4 }]])
  })

  it('finds every match and normalised part numbers', () => {
    expect(matchRuns([run('1K0-698'), run('-151 and 1K0698151')], '1K0698151')).toEqual([
      [{ run: 0, start: 0, end: 7 }, { run: 1, start: 0, end: 4 }],
      [{ run: 1, start: 9, end: 18 }],
    ])
  })

  it('returns nothing without a query, text or match', () => {
    expect(matchRuns([run('blinker')], '')).toEqual([])
    expect(matchRuns([], 'blinker')).toEqual([])
    expect(matchRuns([run('wiper')], 'blinker')).toEqual([])
  })
})

describe('markMatches', () => {
  it('wraps the matched parts in mark and returns the first one', () => {
    const a = document.createElement('span')
    a.textContent = 'the Blin'
    const b = document.createElement('span')
    b.textContent = 'ker and blinker'
    const first = markMatches([a, b], matchRuns([run('the Blin'), run('ker and blinker')], 'blinker'))
    expect(a.innerHTML).toBe('the <mark>Blin</mark>')
    expect(b.innerHTML).toBe('<mark>ker</mark> and <mark>blinker</mark>')
    expect(first).toBe(a.querySelector('mark'))
    expect(b.textContent).toBe('ker and blinker')
  })

  it('returns null without matches', () => {
    expect(markMatches([document.createElement('span')], [])).toBeNull()
  })
})
