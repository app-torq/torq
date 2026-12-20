// Prefill rules for service items (issue #102): parts from the last entry or
// the plan fill only what the user left empty, and a fill can be undone.

import { metricField, type MetricField } from '../../lib/format'
import { QUANTITY, type QuantityUnit } from '../../lib/units'
import type { CostType, NumberFormat, ServiceCategory, ServiceItemAxle, ServiceItemDefaults, ServiceItemLast, ServiceItemParts } from '../../lib/types'

// brake_pads_rotors is archived (issue #211) but old items still carry an axle.
const AXLE_CATEGORIES = new Set(['tyres', 'brake_pads', 'brake_rotors', 'brake_pads_rotors'])

/** Whether items in this category track front/rear axle position. */
export function isAxleCategory(cat: ServiceCategory | undefined): boolean {
  return cat?.builtin_key != null && AXLE_CATEGORIES.has(cat.builtin_key)
}

/** An item name as compared: trimmed and case-insensitive. */
export function nameKey(name: string): string {
  return name.trim().toLowerCase()
}

/** Whether two items belong to one group: the same category and the same name (issue #227). */
export function sameGroup(a: Pick<ItemDraft, 'categoryId' | 'name'>, b: Pick<ItemDraft, 'categoryId' | 'name'>): boolean {
  return a.categoryId === b.categoryId && nameKey(a.name) === nameKey(b.name)
}

/**
 * The parts "Same as last time" offers for an item. A named item gets only the
 * last item of that name. Otherwise: the last item on the same axle when the
 * category tracks axles and one is chosen, else the last of any axle.
 */
export function lastForItem(defaults: ServiceItemDefaults | undefined, cat: ServiceCategory | undefined, axle: ServiceItemAxle | '', name: string): ServiceItemLast | null {
  if (!defaults) return null
  const key = nameKey(name)
  if (key !== '') return defaults.last_by_name.find((l) => nameKey(l.name) === key) ?? null
  if (isAxleCategory(cat) && axle !== '') return defaults.last_by_axle[axle]
  return defaults.last
}

/** Whether an item on axle may join its siblings, the other items of its group (no axle twice, both only alone). */
export function axleAllowed(siblings: ItemDraft[], axle: ServiceItemAxle | ''): boolean {
  if (axle === '' || axle === 'both') return siblings.length === 0
  return !siblings.some((s) => s.axle === axle || s.axle === 'both')
}

/** Whether pads items already cover the axle of a rotor item; an item without an axle counts as both. */
export function padsCoverAxle(pads: ItemDraft[], axle: ServiceItemAxle | ''): boolean {
  if (axle === '' || axle === 'both') return pads.length > 0
  return pads.some((p) => p.axle === axle || p.axle === 'both' || p.axle === '')
}

/** One item of the service form as typed. */
export interface ItemDraft {
  key: number
  categoryId: string
  /** Optional; tells items of one category apart. */
  name: string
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
  /** The key of the brake rotor item this pads item was added for; it follows that item's axle. Not sent. */
  companionOf?: number | undefined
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
