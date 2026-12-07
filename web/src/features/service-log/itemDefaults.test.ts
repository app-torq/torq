import { describe, expect, it } from 'vitest'
import { readMetricField } from '../../lib/format'
import { QUANTITY } from '../../lib/units'
import type { ServiceItemParts } from '../../lib/types'
import { fillEmpty, filledAnything, hasFill, type ItemDraft, undoFill } from './itemDefaults'

const draft = (patch: Partial<ItemDraft> = {}): ItemDraft => ({
  key: 1, categoryId: '3', brand: '', specification: '', quantity: '', unit: 'L',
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
