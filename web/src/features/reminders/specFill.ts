// Filling a plan row's parts from the vehicle's spec sheet (#130): which
// spec sheet values belong to a category, and putting them into empty fields.
import { metricField } from '../../lib/format'
import { QUANTITY } from '../../lib/units'
import type { FuelType, NumberFormat, VehicleSpecs } from '../../lib/types'
import { hasSparkPlugs } from '../vehicles/SpecSheet'
import type { PlanRow } from './servicePlan'

/** The spec sheet values for a plan row's parts; quantity metric. */
export interface SpecValues {
  specification: string
  quantityMl: number | null
  oemPart: string
  /** The quantity is per fork leg. */
  perLeg: boolean
}

type FluidKey = 'transmission_fluid' | 'differential_fluid' | 'brake_fluid' | 'coolant'
const FLUIDS: readonly FluidKey[] = ['transmission_fluid', 'differential_fluid', 'brake_fluid', 'coolant']
const isFluid = (k: string | null): k is FluidKey => FLUIDS.includes(k as FluidKey)

const join = (...parts: string[]) => parts.map((p) => p.trim()).filter((p) => p !== '').join(' ')

/**
 * The spec sheet values for a built-in category, or null when the category
 * has none or the sheet holds nothing for it. Custom categories never match.
 */
export function specValues(builtinKey: string | null, specs: VehicleSpecs, fuelType: FuelType | null): SpecValues | null {
  let out: SpecValues | null = null
  const values = (specification: string, quantityMl: number | null, oemPart = '', perLeg = false): SpecValues =>
    ({ specification: specification.trim(), quantityMl, oemPart: oemPart.trim(), perLeg })
  if (builtinKey === 'engine_oil') {
    out = values(join(specs.engine_oil_viscosity, specs.engine_oil_spec), specs.engine_oil_capacity_ml, specs.parts.oil_filter_part_number)
  } else if (isFluid(builtinKey)) {
    out = values(specs[`${builtinKey}_spec`], specs[`${builtinKey}_capacity_ml`])
  } else if (builtinKey === 'spark_glow_plugs') {
    if (!hasSparkPlugs(fuelType)) return null
    const type = specs.parts.spark_plug_type.trim()
    const count = specs.parts.spark_plug_count
    out = values(type !== '' && count !== null ? `${String(count)} × ${type}` : type, null)
  } else if (builtinKey === 'fork_oil') {
    out = values(specs.motorcycle.fork_oil_spec, specs.motorcycle.fork_oil_capacity_ml, '', true)
  }
  if (!out || (out.specification === '' && out.quantityMl === null && out.oemPart === '')) return null
  return out
}

/** The fields of the row the values would fill: only empty ones. */
function fills(row: PlanRow, values: SpecValues) {
  return {
    specification: values.specification !== '' && row.specification.trim() === '',
    quantity: values.quantityMl !== null && row.quantity.trim() === '',
    oemPart: values.oemPart !== '' && row.oemPart.trim() === '',
  }
}

/** Whether filling from the values would change the row. */
export function canFill(row: PlanRow, values: SpecValues): boolean {
  const f = fills(row, values)
  return f.specification || f.quantity || f.oemPart
}

/**
 * The row with its empty parts fields filled from the values; typed values
 * stay. The quantity goes in the row's unit and keeps its exact mL. Returns
 * the same row when nothing changes.
 */
export function fillFromSpecs(row: PlanRow, values: SpecValues, nf: NumberFormat): PlanRow {
  const f = fills(row, values)
  if (!f.specification && !f.quantity && !f.oemPart) return row
  const next = { ...row }
  if (f.specification) next.specification = values.specification
  if (f.oemPart) next.oemPart = values.oemPart
  if (f.quantity) {
    const base = metricField(values.quantityMl, QUANTITY[row.unit], nf)
    next.quantity = base.text
    next.quantityBase = base
  }
  return next
}
