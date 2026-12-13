import { describe, expect, it } from 'vitest'
import type { ConditionArea, ConditionAreaCode, ConditionFinding, ConditionMeasurements, ConditionRating, ConditionReport } from '../../lib/types'
import { compareReports, newFindingIds, orderPair, ratingTrend } from './compare'
import { treadKeysFor, wearSeries } from './measurements'

const noMeasurements: ConditionMeasurements = {
  tread_front_left_mm: null, tread_front_right_mm: null, tread_rear_left_mm: null, tread_rear_right_mm: null, tread_front_mm: null,
  tread_rear_mm: null, pad_front_mm: null, pad_rear_mm: null, disc_front_mm: null, disc_rear_mm: null,
}

const codes: ConditionAreaCode[] = ['body_paint', 'interior', 'underbody_rust', 'leaks', 'tyres', 'brakes']

function finding(id: number, description: string, fixed = false): ConditionFinding {
  return { id, area: 'body_paint', description, fixed, repair_id: null, repair: null, attachments: [], created_at: 'x', updated_at: 'x' }
}

function report(id: number, date: string, opts: {
  odometer?: number | null
  ratings?: Partial<Record<ConditionAreaCode, ConditionRating>>
  findings?: Partial<Record<ConditionAreaCode, ConditionFinding[]>>
  measurements?: Partial<ConditionMeasurements>
} = {}): ConditionReport {
  const areas: ConditionArea[] = codes.map((a, i) => ({
    id: id * 10 + i, area: a, rating: opts.ratings?.[a] ?? 'not_checked', note: '', attachments: [], findings: opts.findings?.[a] ?? [],
  }))
  return {
    id, vehicle_id: 4, report_date: date, odometer_km: opts.odometer ?? null, title: '', notes: '',
    measurements: { ...noMeasurements, ...opts.measurements },
    ratings: { good: 0, fair: 0, poor: 0, not_checked: 6 }, findings: 0, open_findings: 0, created_at: 'x', updated_at: 'x', areas,
  }
}

describe('ratingTrend', () => {
  it('ranks good over fair over poor', () => {
    expect(ratingTrend('good', 'poor')).toBe('worse')
    expect(ratingTrend('poor', 'good')).toBe('better')
    expect(ratingTrend('fair', 'good')).toBe('better')
    expect(ratingTrend('fair', 'fair')).toBe('unchanged')
  })

  it('does not compare an area not checked on either side', () => {
    expect(ratingTrend('not_checked', 'good')).toBe('not_comparable')
    expect(ratingTrend('poor', 'not_checked')).toBe('not_comparable')
    expect(ratingTrend('not_checked', 'not_checked')).toBe('not_comparable')
  })
})

describe('orderPair', () => {
  it('puts the older report first whatever the order picked', () => {
    const a = report(1, '2026-03-01')
    const b = report(2, '2026-11-01')
    expect(orderPair(a, b).map((r) => r.id)).toEqual([1, 2])
    expect(orderPair(b, a).map((r) => r.id)).toEqual([1, 2])
  })

  it('orders reports of the same day by id', () => {
    const a = report(9, '2026-03-01')
    const b = report(3, '2026-03-01')
    expect(orderPair(a, b).map((r) => r.id)).toEqual([3, 9])
  })
})

describe('newFindingIds', () => {
  it('marks findings of the newer report whose text the older one lacks, ignoring case and spaces', () => {
    const older = report(1, '2026-03-01', { findings: { body_paint: [finding(1, 'Scratch on the left door')] } })
    const newer = report(2, '2026-11-01', {
      findings: { body_paint: [finding(5, '  scratch ON the left door ', true), finding(6, 'Dent in the bonnet')], leaks: [finding(7, 'Oil sweating at sump')] },
    })
    expect([...newFindingIds(older, newer)].sort()).toEqual([6, 7])
  })
})

describe('compareReports', () => {
  it('compares areas, measurements and distance with the older report first', () => {
    const older = report(1, '2026-03-01', {
      odometer: 10_000,
      ratings: { body_paint: 'good', tyres: 'good', brakes: 'fair' },
      measurements: { tread_front_left_mm: 7.2, pad_front_mm: 10, disc_rear_mm: 22 },
    })
    const newer = report(2, '2026-11-01', {
      odometer: 18_500,
      ratings: { body_paint: 'poor', tyres: 'good', brakes: 'good' },
      measurements: { tread_front_left_mm: 4.1, pad_front_mm: 10, tread_rear_mm: 3 },
    })
    const c = compareReports(newer, older)
    expect(c.older.id).toBe(1)
    expect(c.newer.id).toBe(2)
    expect(c.distanceKm).toBe(8500)
    const trend = Object.fromEntries(c.areas.map((a) => [a.area, a.trend]))
    expect(trend).toEqual({ body_paint: 'worse', interior: 'not_comparable', underbody_rust: 'not_comparable', leaks: 'not_comparable', tyres: 'unchanged', brakes: 'better' })
    expect(c.measurements.map((m) => [m.key, m.older, m.newer, m.diff])).toEqual([
      ['tread_front_left_mm', 7.2, 4.1, -3.1],
      ['tread_rear_mm', null, 3, null],
      ['pad_front_mm', 10, 10, 0],
      ['disc_rear_mm', 22, null, null],
    ])
  })

  it('has no distance unless both reports have an odometer', () => {
    expect(compareReports(report(1, '2026-03-01', { odometer: 10_000 }), report(2, '2026-11-01')).distanceKm).toBeNull()
  })
})

describe('wearSeries', () => {
  it('keeps series with two or more measured reports, oldest first', () => {
    const list = [
      { id: 3, report_date: '2026-11-01', measurements: { ...noMeasurements, tread_front_left_mm: 4, tread_rear_left_mm: 6 } },
      { id: 2, report_date: '2026-06-01', measurements: { ...noMeasurements, tread_front_left_mm: 5.5 } },
      { id: 1, report_date: '2026-01-01', measurements: { ...noMeasurements, tread_front_left_mm: 7 } },
    ]
    const series = wearSeries(list, 'tread')
    expect(series.map((s) => s.key)).toEqual(['tread_front_left_mm'])
    expect(series[0]?.points.map((p) => [p.date, p.value])).toEqual([['2026-01-01', 7], ['2026-06-01', 5.5], ['2026-11-01', 4]])
    expect(wearSeries(list, 'disc')).toEqual([])
  })

  it('offers front and rear tread for motorcycles, four wheels otherwise', () => {
    expect(treadKeysFor('motorcycle')).toEqual(['tread_front_mm', 'tread_rear_mm'])
    expect(treadKeysFor('car')).toHaveLength(4)
  })
})
