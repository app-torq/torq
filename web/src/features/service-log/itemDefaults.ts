// Prefill rules for service items (issue #102): parts from the last entry or
// the plan fill only what the user left empty, and a fill can be undone.

import { metricField, type MetricField } from '../../lib/format'
import { QUANTITY, type QuantityUnit } from '../../lib/units'
import type { CostType, NumberFormat, ServiceCategory, ServiceItemAxle, ServiceItemParts } from '../../lib/types'

/** Whether items in this category track front/rear axle position. */
export function isAxleCategory(cat: ServiceCategory | undefined): boolean {
  return cat?.builtin_key === 'tyres' || cat?.builtin_key === 'brake_pads_rotors'
}

/** One item of the service form as typed. */
export interface ItemDraft {
  key: number
  categoryId: string
  brand: string
  specification: string
  quantity: string
  unit: QuantityUnit
  /** The stored amount and its text, so an untouched quantity is saved unchanged. */
  initialQuantity: MetricField
  oemPart: string
  aftermarketPart: string
  cost: string
  costType: CostType | ''
  axle: ServiceItemAxle | ''
  /** The stored item this one edits, so the server keeps what the user doesn't see. */
  id?: number
  /** What the service plan filled in when the category was chosen, for undo. */
  planFill?: FilledFields | undefined
}

type TextKey = 'brand' | 'specification' | 'oemPart' | 'aftermarketPart'

const TEXT_FIELDS: [TextKey, keyof ServiceItemParts][] = [
  ['brand', 'brand'],
  ['specification', 'specification'],
  ['oemPart', 'oem_part_number'],
  ['aftermarketPart', 'aftermarket_part_number'],
]

/** What a fill set, so it can be undone. */
export interface FilledFields {
  brand?: string
  specification?: string
  oemPart?: string
  aftermarketPart?: string
  quantity?: { text: string; unit: QuantityUnit; previousUnit: QuantityUnit }
}

const text = (v: unknown): string => (typeof v === 'string' ? v.trim() : '')

/** Whether source has anything to fill. */
export function hasFill(source: ServiceItemParts | null | undefined): source is ServiceItemParts {
  if (!source) return false
  return source.quantity_ml !== null || TEXT_FIELDS.some(([, s]) => text(source[s]) !== '')
}

/** Whether a fill set anything. */
export function filledAnything(filled: FilledFields): boolean {
  return Object.keys(filled).length > 0
}

/**
 * Copies source's part fields into the fields of draft that are empty. The
 * quantity keeps the source's exact mL while its text is left untouched.
 */
export function fillEmpty(draft: ItemDraft, source: ServiceItemParts, nf: NumberFormat): { draft: ItemDraft; filled: FilledFields } {
  const next: ItemDraft = { ...draft }
  const filled: FilledFields = {}
  for (const [d, s] of TEXT_FIELDS) {
    const value = text(source[s])
    if (draft[d].trim() === '' && value !== '') {
      next[d] = value
      filled[d] = value
    }
  }
  if (draft.quantity.trim() === '' && source.quantity_ml !== null) {
    const unit = source.quantity_unit ?? draft.unit
    const q = metricField(source.quantity_ml, QUANTITY[unit], nf)
    next.quantity = q.text
    next.initialQuantity = q
    next.unit = unit
    filled.quantity = { text: q.text, unit, previousUnit: draft.unit }
  }
  return { draft: next, filled }
}

/** Clears what a fill set, except fields the user has changed since. */
export function undoFill(draft: ItemDraft, filled: FilledFields): ItemDraft {
  const next: ItemDraft = { ...draft }
  for (const [d] of TEXT_FIELDS) {
    const value = filled[d]
    if (value !== undefined && draft[d] === value) next[d] = ''
  }
  const q = filled.quantity
  if (q && draft.quantity === q.text && draft.unit === q.unit) {
    next.quantity = ''
    next.unit = q.previousUnit
    next.initialQuantity = { text: '', value: null }
  }
  return next
}
