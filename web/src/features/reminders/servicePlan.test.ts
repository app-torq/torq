import { describe, expect, it } from 'vitest'
import type { Reminder, ServiceItemParts } from '../../lib/types'
import { suggestionRows } from './PlanAutofillDialog'
import { applyPlanBody, emptyRow, mergeSuggestions, planBody, planDiffers, rowOf } from './servicePlan'

const reminder: Reminder = {
  id: 3, vehicle_id: 7, service_category_id: 1, title: '', interval_km: 10000, interval_months: null, interval_days: 365,
  lead_km: 1000, lead_days: 30, start_date: '2026-01-01', start_odometer_km: 20000, last_done_unknown: false,
  baseline: { date: '2026-01-01', odometer_km: 20000, hours: null, source: 'start' }, next_due_km: null, next_due_date: null,
  remaining_km: null, remaining_days: null, state: 'upcoming', state_trigger: null, paused: false, hour_meter_id: null,
  interval_hours: null, lead_hours: null, start_hours: null, last_done_hours: null, next_due_hours: null, remaining_hours: null,
}

const oil: ServiceItemParts = {
  brand: 'Motul', specification: '10W-40', quantity_ml: 4732, quantity_unit: 'qt', oem_part_number: '', aftermarket_part_number: 'HF204',
}

describe('service plan rows', () => {
  it('saves an untouched miles value as its km and parses new input', () => {
    const row = rowOf({ service_category_id: 6, interval_km: 12000, interval_months: null, interval_hours: null, note: 'x' }, 'mi', 'point', 'L')
    expect(row.km).toBe('7456')
    const fresh = { ...emptyRow('3', 'L'), months: '24' }
    const { items, errors } = planBody([row, fresh], 'mi', 'point')
    expect(errors).toEqual({})
    expect(items).toEqual([
      { service_category_id: 6, interval_km: 12000, interval_months: null, interval_hours: null, note: 'x', parts: null },
      { service_category_id: 3, interval_km: null, interval_months: 24, interval_hours: null, note: '', parts: null },
    ])
    expect(planBody([{ ...fresh, months: '1.5', km: 'abc' }], 'km', 'point').errors).toEqual({
      'items.0.interval_months': 'validation.number', 'items.0.interval_km': 'validation.number',
    })
  })

  it('round-trips untouched parts with their exact mL and unit', () => {
    const row = rowOf({ service_category_id: 1, interval_km: null, interval_months: 12, interval_hours: null, note: '', parts: oil }, 'km', 'point', 'L')
    expect(row).toMatchObject({ brand: 'Motul', specification: '10W-40', unit: 'qt', oemPart: '', aftermarketPart: 'HF204' })
    expect(row.quantity).not.toBe('')
    const { items, errors } = planBody([row], 'km', 'point')
    expect(errors).toEqual({})
    expect(items[0]?.parts).toEqual(oil)
    // A row without parts shows the user's large unit.
    expect(rowOf({ service_category_id: 1, interval_km: null, interval_months: 12, interval_hours: null, note: '', parts: null }, 'km', 'point', 'qt').unit).toBe('qt')
  })

  it('sends null for empty parts, trims text and checks the quantity', () => {
    const blank = { ...emptyRow('3', 'L'), months: '12', brand: '  ', oemPart: ' ' }
    expect(planBody([blank], 'km', 'point').items[0]?.parts).toBeNull()
    const typed = { ...emptyRow('3', 'L'), months: '12', brand: ' Ate ', quantity: '0.5' }
    expect(planBody([typed], 'km', 'point').items[0]?.parts).toEqual({
      brand: 'Ate', specification: '', quantity_ml: 500, quantity_unit: 'L', oem_part_number: '', aftermarket_part_number: '',
    })
    expect(planBody([{ ...typed, brand: '', quantity: 'x' }, { ...typed, quantity: '0' }], 'km', 'point').errors).toEqual({
      'items.0.parts.quantity_ml': 'validation.positive', 'items.1.parts.quantity_ml': 'validation.positive',
    })
  })

  it('compares a plan item with its reminder; days never match months', () => {
    const item = { interval_km: 10000, interval_months: 12, interval_hours: null }
    expect(planDiffers(item, { ...reminder, interval_days: null, interval_months: 12 })).toBe(false)
    expect(planDiffers(item, reminder)).toBe(true)
    expect(planDiffers({ ...item, interval_km: 8000 }, { ...reminder, interval_days: null, interval_months: 12 })).toBe(true)
  })

  it('applies the plan to a reminder, replacing days and keeping leads below the intervals', () => {
    const body = applyPlanBody({ ...reminder, lead_days: 400, interval_days: 500 }, { interval_km: 800, interval_months: 12, interval_hours: null }, null)
    expect(body).toMatchObject({
      vehicle_id: 7, service_category_id: 1, interval_km: 800, interval_months: 12, interval_days: null,
      lead_km: 799, lead_days: 335, start_date: '2026-01-01', start_odometer_km: 20000, hour_meter_id: null, interval_hours: null, lead_hours: null,
    })
    expect(applyPlanBody(reminder, { interval_km: null, interval_months: null, interval_hours: 250 }, 9)).toMatchObject({
      interval_km: null, lead_km: null, hour_meter_id: 9, interval_hours: 250, lead_hours: 25,
    })
  })
})

describe('plan auto-fill suggestions', () => {
  const items = {
    '5': { interval_km: 40000, interval_months: null, interval_hours: null, source_url: 'https://a.test', source_name: 'a.test' },
    '1': { interval_km: 10000, interval_months: 12, interval_hours: 100, source_url: 'https://b.test', source_name: 'b.test' },
  }

  it('lists plan categories first with their current interval', () => {
    const rows = suggestionRows(items, new Map([[1, { km: 8000, months: null, hours: null }]]), [1])
    expect(rows.map((r) => r.categoryId)).toEqual([1, 5])
    expect(rows[0]?.current).toEqual({ km: 8000, months: null, hours: null })
    expect(rows[1]?.current).toBeNull()
  })

  it('merges ticked suggestions: existing items take the found intervals, new ones are appended', () => {
    const rows = [{ ...rowOf({ service_category_id: 1, interval_km: 8000, interval_months: null, interval_hours: null, note: 'keep', parts: oil }, 'km', 'point', 'L') }]
    const merged = mergeSuggestions(rows, [
      { categoryId: 1, km: 10000, months: 12, hours: 100 },
      { categoryId: 5, km: 40000, months: null, hours: null },
    ], { unit: 'km', nf: 'point', hasOdometer: true, hasMeter: false, quantityUnit: 'L' })
    expect(planBody(merged, 'km', 'point').items).toEqual([
      { service_category_id: 1, interval_km: 10000, interval_months: 12, interval_hours: null, note: 'keep', parts: oil },
      { service_category_id: 5, interval_km: 40000, interval_months: null, interval_hours: null, note: '', parts: null },
    ])
    // Nothing the vehicle can track: nothing added.
    expect(mergeSuggestions([], [{ categoryId: 5, km: 40000, months: null, hours: null }], { unit: 'km', nf: 'point', hasOdometer: false, hasMeter: false, quantityUnit: 'L' })).toEqual([])
  })
})
