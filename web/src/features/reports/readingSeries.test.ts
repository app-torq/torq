import { describe, expect, it } from 'vitest'
import {
  READING_LIMIT,
  autoGranularity,
  bucketValues,
  buckets,
  dayDate,
  dayNumber,
  isTruncated,
  periodSpan,
  ratePer,
  toSeriesPoints,
  trend,
  weekStart,
} from './readingSeries'

const r = (reading_date: string, value: number, extra: { id?: number; deleted_at?: string } = {}) => ({ reading_date, value, ...extra })

describe('day numbers', () => {
  it('round-trips dates in UTC', () => {
    expect(dayNumber('1970-01-01')).toBe(0)
    expect(dayNumber('2024-03-01') - dayNumber('2024-02-28')).toBe(2)
    expect(dayDate(dayNumber('2024-02-29'))).toBe('2024-02-29')
  })
})

describe('toSeriesPoints', () => {
  it('leaves out deleted readings', () => {
    const pts = toSeriesPoints([r('2024-01-01', 100), r('2024-01-05', 999, { deleted_at: '2024-01-06T00:00:00Z' }), r('2024-01-10', 200)])
    expect(pts.map((p) => p.value)).toEqual([100, 200])
  })

  it('sorts by date, then value, then id', () => {
    const pts = toSeriesPoints([r('2024-02-01', 300, { id: 4 }), r('2024-01-01', 150, { id: 3 }), r('2024-01-01', 100, { id: 2 }), r('2024-01-01', 100, { id: 1 })])
    expect(pts.map((p) => [p.date, p.value])).toEqual([['2024-01-01', 100], ['2024-01-01', 100], ['2024-01-01', 150], ['2024-02-01', 300]])
  })

  it('counts sinceStart from the first reading in the period', () => {
    const pts = toSeriesPoints([r('2023-12-31', 50), r('2024-01-02', 120), r('2024-01-20', 400), r('2024-02-01', 500)], '2024-01-01', '2024-01-31')
    expect(pts.map((p) => p.sinceStart)).toEqual([0, 280])
    expect(pts[0]?.dayNumber).toBe(dayNumber('2024-01-02'))
  })

  it('returns no points without readings', () => {
    expect(toSeriesPoints([])).toEqual([])
  })
})

describe('autoGranularity', () => {
  it('picks day, week, month or year from the period length', () => {
    expect(autoGranularity('2024-01-01', '2024-01-31')).toBe('day')
    expect(autoGranularity('2024-01-01', '2024-02-01')).toBe('day')
    expect(autoGranularity('2024-01-01', '2024-02-02')).toBe('week')
    expect(autoGranularity('2024-01-01', '2024-03-31')).toBe('week')
    expect(autoGranularity('2024-01-01', '2024-07-02')).toBe('week')
    expect(autoGranularity('2024-01-01', '2024-07-03')).toBe('month')
    expect(autoGranularity('2024-01-01', '2024-12-31')).toBe('month')
    expect(autoGranularity('2022-01-01', '2024-12-31')).toBe('month')
    expect(autoGranularity('2020-01-01', '2024-12-31')).toBe('year')
  })
})

describe('buckets', () => {
  it('aligns months to the 1st and clips the first and last', () => {
    const b = buckets('2024-01-15', '2024-03-10', 'month')
    expect(b.map((x) => [x.key, x.start, x.end])).toEqual([
      ['2024-01', '2024-01-15', '2024-01-31'],
      ['2024-02', '2024-02-01', '2024-02-29'],
      ['2024-03', '2024-03-01', '2024-03-10'],
    ])
    expect(b[1] && b[1].endDay - b[1].startDay).toBe(29)
  })

  it('aligns years to January 1st', () => {
    const b = buckets('2022-06-01', '2024-02-15', 'year')
    expect(b.map((x) => [x.key, x.start, x.end])).toEqual([
      ['2022', '2022-06-01', '2022-12-31'],
      ['2023', '2023-01-01', '2023-12-31'],
      ['2024', '2024-01-01', '2024-02-15'],
    ])
  })

  it('aligns weeks to Monday across a year boundary and clips the first and last', () => {
    // 2026-12-30 is a Wednesday, 2027-01-12 a Tuesday.
    const b = buckets('2026-12-30', '2027-01-12', 'week')
    expect(b.map((x) => [x.key, x.start, x.end])).toEqual([
      ['2026-12-28', '2026-12-30', '2027-01-03'],
      ['2027-01-04', '2027-01-04', '2027-01-10'],
      ['2027-01-11', '2027-01-11', '2027-01-12'],
    ])
    expect(b.map((x) => x.endDay - x.startDay)).toEqual([5, 7, 2])
  })

  it('finds the Monday of a week', () => {
    expect(dayDate(weekStart(dayNumber('2027-01-03')))).toBe('2026-12-28') // Sunday
    expect(dayDate(weekStart(dayNumber('2027-01-04')))).toBe('2027-01-04') // Monday
    expect(dayDate(weekStart(dayNumber('1970-01-01')))).toBe('1969-12-29') // Thursday, day 0
    expect(dayDate(weekStart(dayNumber('1969-12-31')))).toBe('1969-12-29') // before day 0
  })

  it('makes one bucket per day', () => {
    const b = buckets('2023-02-27', '2023-03-01', 'day')
    expect(b.map((x) => x.key)).toEqual(['2023-02-27', '2023-02-28', '2023-03-01'])
  })
})

describe('bucketValues', () => {
  it('interpolates the boundary value between two readings', () => {
    // Midday Jan 31 to midday Feb 2: the Feb 1 boundary is halfway.
    const pts = toSeriesPoints([r('2024-01-31', 1000), r('2024-02-02', 1200)])
    const b = buckets('2024-01-01', '2024-02-29', 'month')
    expect(bucketValues(pts, b)).toEqual([50, 150])
  })

  it('counts the first and last bucket from and to the readings', () => {
    const pts = toSeriesPoints([r('2024-01-10', 0), r('2024-03-11', 610)])
    const b = buckets('2024-01-01', '2024-03-31', 'month')
    const v = bucketValues(pts, b) as number[]
    // 61 days between readings, 10 per day: Jan 10 12:00 to Feb 1 is 21.5 days.
    expect(v[0]).toBeCloseTo(215)
    expect(v[1]).toBeCloseTo(290)
    expect(v[2]).toBeCloseTo(105)
    expect(v.reduce((a, x) => a + x, 0)).toBeCloseTo(610)
  })

  it('leaves buckets without data null', () => {
    const pts = toSeriesPoints([r('2024-03-05', 100), r('2024-04-20', 300)])
    const b = buckets('2024-01-01', '2024-06-30', 'month')
    const v = bucketValues(pts, b)
    expect(v[0]).toBeNull()
    expect(v[1]).toBeNull()
    expect(v[4]).toBeNull()
    expect(v[5]).toBeNull()
    expect((v[2] as number) + (v[3] as number)).toBeCloseTo(200)
  })

  it('keeps same-day readings in their own bucket', () => {
    const pts = toSeriesPoints([r('2024-01-01', 100), r('2024-01-01', 150), r('2024-01-02', 170)])
    expect(bucketValues(pts, buckets('2024-01-01', '2024-01-02', 'day'))).toEqual([60, 10])
  })

  it('is all null without points', () => {
    expect(bucketValues([], buckets('2024-01-01', '2024-01-03', 'day'))).toEqual([null, null, null])
  })
})

describe('trend', () => {
  it('is null with fewer than two readings on different dates', () => {
    expect(trend([])).toBeNull()
    expect(trend(toSeriesPoints([r('2024-01-01', 100)]))).toBeNull()
    expect(trend(toSeriesPoints([r('2024-01-01', 100), r('2024-01-01', 200)]))).toBeNull()
  })

  it('gives the average rate per day, week, month and year', () => {
    const t = trend(toSeriesPoints([r('2024-01-01', 0), r('2024-01-11', 50), r('2024-01-21', 200)]))
    expect(t?.perDay).toBe(10)
    expect(ratePer(10, 'day')).toBe(10)
    expect(ratePer(10, 'week')).toBe(70)
    expect(ratePer(10, 'month')).toBeCloseTo(304.375)
    expect(ratePer(10, 'year')).toBeCloseTo(3652.5)
  })
})

describe('truncation', () => {
  it('flags a response at the reading limit', () => {
    expect(READING_LIMIT).toBe(500)
    expect(isTruncated(499)).toBe(false)
    expect(isTruncated(500)).toBe(true)
  })
})

describe('periodSpan', () => {
  it('uses the span of all series for the all-time preset', () => {
    const a = toSeriesPoints([r('2021-05-01', 1), r('2023-01-01', 2)])
    const b = toSeriesPoints([r('2020-03-01', 1), r('2022-01-01', 2)])
    expect(periodSpan('', '', [a, b])).toEqual({ from: '2020-03-01', to: '2023-01-01' })
  })

  it('keeps set bounds and fills only the empty one', () => {
    const a = toSeriesPoints([r('2021-05-01', 1), r('2023-01-01', 2)])
    expect(periodSpan('2022-01-01', '', [a])).toEqual({ from: '2022-01-01', to: '2023-01-01' })
    expect(periodSpan('2024-01-01', '2024-12-31', [])).toEqual({ from: '2024-01-01', to: '2024-12-31' })
  })

  it('is null without data for an open period', () => {
    expect(periodSpan('', '', [[], []])).toBeNull()
  })
})
