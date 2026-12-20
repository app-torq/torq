import { describe, expect, it } from 'vitest'
import { readMetricField } from '../../lib/format'
import { QUANTITY } from '../../lib/units'
import type { ServiceCategory, ServiceItemDefaults, ServiceItemLast, ServiceItemParts } from '../../lib/types'
import { axleAllowed, fillEmpty, filledAnything, hasFill, isAxleCategory, type ItemDraft, lastForItem, padsCoverAxle, sameGroup, undoFill } from './itemDefaults'

const draft = (patch: Partial<ItemDraft> = {}): ItemDraft => ({
  key: 1, categoryId: '3', name: '', brand: '', specification: '', quantity: '', unit: 'L',
  initialQuantity: { text: '', value: null }, oemPart: '', aftermarketPart: '', cost: '', costType: '', axle: '',
  ...patch,
})

const source = (patch: Partial<ServiceItemParts> = {}): ServiceItemParts => ({
  brand: 'Castrol', specification: '5W-30', quantity_ml: 4300, quantity_unit: 'L',
  oem_part_number: '11427953129', aftermarket_part_number: 'HU 816 x',
  ...patch,
})

describe('fillEmpty', () => {
  it('fills every empty part field', () => {
    const { draft: d, filled } = fillEmpty(draft(), source(), 'point')
    expect(d).toMatchObject({ brand: 'Castrol', specification: '5W-30', quantity: '4.3', unit: 'L', oemPart: '11427953129', aftermarketPart: 'HU 816 x' })
    expect(filled).toMatchObject({ brand: 'Castrol', specification: '5W-30', oemPart: '11427953129', aftermarketPart: 'HU 816 x', quantity: { text: '4.3', unit: 'L', previousUnit: 'L' } })
  })

  it('keeps typed text and fills only the rest', () => {
    const { draft: d, filled } = fillEmpty(draft({ brand: 'Mobil 1', oemPart: ' x ' }), source(), 'point')
    expect(d.brand).toBe('Mobil 1')
    expect(d.oemPart).toBe(' x ')
    expect(d.specification).toBe('5W-30')
    expect(filled.brand).toBeUndefined()
    expect(filled.oemPart).toBeUndefined()
  })

  it('fills whitespace-only fields', () => {
    expect(fillEmpty(draft({ brand: '  ' }), source(), 'point').draft.brand).toBe('Castrol')
  })

  it('keeps a typed quantity and its unit', () => {
    const initial = { text: '', value: null }
    const { draft: d, filled } = fillEmpty(draft({ quantity: '5', unit: 'qt', initialQuantity: initial }), source(), 'point')
    expect(d.quantity).toBe('5')
    expect(d.unit).toBe('qt')
    expect(d.initialQuantity).toBe(initial)
    expect(filled.quantity).toBeUndefined()
  })

  it('carries the source unit and remembers the previous one', () => {
    const { draft: d, filled } = fillEmpty(draft({ unit: 'L' }), source({ quantity_ml: 946, quantity_unit: 'qt' }), 'point')
    expect(d.unit).toBe('qt')
    expect(filled.quantity?.previousUnit).toBe('L')
  })

  it('keeps the draft unit when the source has none', () => {
    const { draft: d } = fillEmpty(draft({ unit: 'mL' }), source({ quantity_ml: 250, quantity_unit: null }), 'point')
    expect(d.unit).toBe('mL')
    expect(d.quantity).toBe('250')
  })

  it.each([
    ['L', 4300],
    ['qt', 4732],
    ['gal', 4732],
    ['fl_oz', 4732],
  ] as const)('reads an untouched %s quantity back as the exact mL', (unit, ml) => {
    for (const nf of ['point', 'comma'] as const) {
      const { draft: d } = fillEmpty(draft(), source({ quantity_ml: ml, quantity_unit: unit }), nf)
      expect(readMetricField(d.quantity, d.initialQuantity, QUANTITY[d.unit], nf, true)).toBe(ml)
    }
  })

  it('leaves the quantity alone when the source has none', () => {
    const { draft: d, filled } = fillEmpty(draft(), source({ quantity_ml: null, quantity_unit: null }), 'point')
    expect(d.quantity).toBe('')
    expect(filled.quantity).toBeUndefined()
  })

  it('never fills cost, cost type, category or id', () => {
    const before = draft({ id: 7, categoryId: '4', cost: '', costType: '' })
    const { draft: d } = fillEmpty(before, source(), 'point')
    expect(d.cost).toBe('')
    expect(d.costType).toBe('')
    expect(d.categoryId).toBe('4')
    expect(d.id).toBe(7)
    expect(d.key).toBe(1)
  })

  it('changes nothing when everything is typed', () => {
    const full = draft({ brand: 'a', specification: 'b', quantity: '1', oemPart: 'c', aftermarketPart: 'd' })
    const { draft: d, filled } = fillEmpty(full, source(), 'point')
    expect(d).toEqual(full)
    expect(filledAnything(filled)).toBe(false)
  })
})

describe('undoFill', () => {
  it('clears unchanged filled fields and restores the unit', () => {
    const before = draft({ unit: 'L' })
    const { draft: d, filled } = fillEmpty(before, source({ quantity_ml: 946, quantity_unit: 'qt' }), 'point')
    expect(undoFill(d, filled)).toEqual(before)
  })

  it('keeps what the user changed after the fill', () => {
    const { draft: d, filled } = fillEmpty(draft(), source(), 'point')
    const edited = { ...d, brand: 'Liqui Moly', quantity: '4.5' }
    const undone = undoFill(edited, filled)
    expect(undone.brand).toBe('Liqui Moly')
    expect(undone.quantity).toBe('4.5')
    expect(undone.initialQuantity).toEqual(d.initialQuantity)
    expect(undone.specification).toBe('')
    expect(undone.oemPart).toBe('')
  })

  it('keeps fields the fill did not set', () => {
    const { draft: d, filled } = fillEmpty(draft({ brand: 'Castrol', cost: '30' }), source(), 'point')
    const undone = undoFill(d, filled)
    expect(undone.brand).toBe('Castrol')
    expect(undone.cost).toBe('30')
  })

  it('keeps the quantity when the user changed its unit', () => {
    const { draft: d, filled } = fillEmpty(draft(), source(), 'point')
    const undone = undoFill({ ...d, unit: 'mL', initialQuantity: { text: '', value: null } }, filled)
    expect(undone.quantity).toBe('4.3')
    expect(undone.unit).toBe('mL')
  })
})

describe('hasFill', () => {
  it('tells whether a source has anything to fill', () => {
    expect(hasFill(null)).toBe(false)
    expect(hasFill(source())).toBe(true)
    expect(hasFill(source({ brand: '', specification: '', oem_part_number: '', aftermarket_part_number: '', quantity_ml: null, quantity_unit: null }))).toBe(false)
    expect(hasFill(source({ brand: '', specification: '', oem_part_number: '', aftermarket_part_number: '' }))).toBe(true)
  })
})

const category = (key: string | null): ServiceCategory => ({
  id: 1, builtin_key: key, custom_name: key === null ? 'Own' : null, is_fluid: false,
  default_interval_km: null, default_interval_months: null, archived: false, vehicle_type: null,
})

describe('isAxleCategory', () => {
  it('is true for tyres, pads, rotors and the archived combined category', () => {
    for (const key of ['tyres', 'brake_pads', 'brake_rotors', 'brake_pads_rotors']) expect(isAxleCategory(category(key))).toBe(true)
    expect(isAxleCategory(category('engine_oil'))).toBe(false)
    expect(isAxleCategory(category(null))).toBe(false)
    expect(isAxleCategory(undefined)).toBe(false)
  })
})

describe('lastForItem', () => {
  const last = (brand: string, axle: ServiceItemLast['axle'], name = ''): ServiceItemLast => ({
    ...source({ brand }), service_log_id: 1, service_date: '2026-01-01', odometer_km: 1000, odometer_recorded: true, axle, name,
  })
  const defaults: ServiceItemDefaults = {
    service_category_id: 1, plan: null, last: last('Rear', 'rear'),
    last_by_axle: { front: last('Front', 'front'), rear: last('Rear', 'rear'), both: null },
    last_by_name: [last('Mann', null, 'Oil filter'), last('Castrol', null, 'Oil')],
  }

  it('takes the axle\'s last item when the category tracks axles', () => {
    expect(lastForItem(defaults, category('brake_pads'), 'front', '')?.brand).toBe('Front')
    expect(lastForItem(defaults, category('brake_rotors'), 'rear', '')?.brand).toBe('Rear')
    expect(lastForItem(defaults, category('brake_pads'), 'both', '')).toBeNull()
  })

  it('takes the last item of any axle without an axle or axle category', () => {
    expect(lastForItem(defaults, category('brake_pads'), '', '')?.brand).toBe('Rear')
    expect(lastForItem(defaults, category('engine_oil'), 'front', '  ')?.brand).toBe('Rear')
    expect(lastForItem(undefined, category('brake_pads'), 'front', '')).toBeNull()
  })

  it('takes only the last item of the same name for a named item', () => {
    expect(lastForItem(defaults, category('engine_oil'), '', ' oil FILTER ')?.brand).toBe('Mann')
    expect(lastForItem(defaults, category('engine_oil'), '', 'Oil')?.brand).toBe('Castrol')
    expect(lastForItem(defaults, category('engine_oil'), '', 'Drain plug gasket')).toBeNull()
    expect(lastForItem(defaults, category('brake_pads'), 'front', 'Sport')).toBeNull()
  })
})

describe('sameGroup', () => {
  it('groups items by category and trimmed, case-insensitive name', () => {
    expect(sameGroup(draft({ name: 'Oil' }), draft({ name: ' oil ' }))).toBe(true)
    expect(sameGroup(draft(), draft())).toBe(true)
    expect(sameGroup(draft({ name: 'Oil' }), draft({ name: 'Oil filter' }))).toBe(false)
    expect(sameGroup(draft({ name: 'Oil' }), draft({ name: '' }))).toBe(false)
    expect(sameGroup(draft({ categoryId: '3', name: 'Oil' }), draft({ categoryId: '4', name: 'Oil' }))).toBe(false)
  })

  it('lets each named group of an axle category hold its own front and rear pair', () => {
    const items = [draft({ categoryId: '20', name: 'Summer', axle: 'front' }), draft({ categoryId: '20', name: 'Summer', axle: 'rear' })]
    const winter = draft({ categoryId: '20', name: 'Winter', axle: 'front' })
    expect(axleAllowed(items.filter((x) => sameGroup(x, winter)), 'front')).toBe(true)
    const summer = draft({ categoryId: '20', name: 'summer', axle: 'front' })
    expect(axleAllowed(items.filter((x) => sameGroup(x, summer)), 'front')).toBe(false)
  })
})

describe('axleAllowed and padsCoverAxle', () => {
  it('allows each axle once and both only alone', () => {
    expect(axleAllowed([], 'both')).toBe(true)
    expect(axleAllowed([draft({ axle: 'front' })], 'both')).toBe(false)
    expect(axleAllowed([draft({ axle: 'front' })], 'rear')).toBe(true)
    expect(axleAllowed([draft({ axle: 'front' })], 'front')).toBe(false)
    expect(axleAllowed([draft({ axle: 'both' })], 'rear')).toBe(false)
  })

  it('tells whether pads cover a rotor axle', () => {
    expect(padsCoverAxle([], 'front')).toBe(false)
    expect(padsCoverAxle([draft({ axle: 'rear' })], 'front')).toBe(false)
    expect(padsCoverAxle([draft({ axle: 'front' })], 'front')).toBe(true)
    expect(padsCoverAxle([draft({ axle: 'both' })], 'rear')).toBe(true)
    expect(padsCoverAxle([draft({ axle: '' })], 'rear')).toBe(true)
    expect(padsCoverAxle([draft({ axle: 'rear' })], 'both')).toBe(true)
  })
})
