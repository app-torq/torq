import { describe, expect, it } from 'vitest'
import type { VehicleSpecs } from '../../lib/types'
import { emptyRow, planBody } from './servicePlan'
import { canFill, fillFromSpecs, specValues } from './specFill'

const specs: VehicleSpecs = {
  engine_oil_viscosity: '5W-30', engine_oil_spec: ' VW 504 00 ', engine_oil_capacity_ml: 4700,
  transmission_fluid_spec: 'G 052 182', transmission_fluid_capacity_ml: 2000,
  differential_fluid_spec: '', differential_fluid_capacity_ml: 900,
  brake_fluid_spec: 'DOT 4', brake_fluid_capacity_ml: null,
  coolant_spec: '', coolant_capacity_ml: null,
  wheel_lug_torque_nm: 120, tire_pressure_front_bar: null, tire_pressure_rear_bar: null,
  tire_pressure_front_max_bar: null, tire_pressure_rear_max_bar: null, meta: {},
  motorcycle: {
    final_drive: null, sprocket_front_teeth: null, sprocket_rear_teeth: null, chain_size: '', chain_links: null,
    fork_oil_spec: 'SAE 10W', fork_oil_capacity_ml: 492, valve_clearance_intake_min_mm: null, valve_clearance_intake_max_mm: null,
    valve_clearance_exhaust_min_mm: null, valve_clearance_exhaust_max_mm: null,
  },
  parts: {
    tire_size_front: '', tire_size_rear: '', spark_plug_type: 'NGK LMAR8A-9', spark_plug_gap_min_mm: null, spark_plug_gap_max_mm: null,
    spark_plug_count: 4, oil_filter_part_number: '06L115562B',
  },
  suspension: {
    preload_front: '', preload_rear: '', compression_front_clicks: null, compression_rear_clicks: null,
    rebound_front_clicks: null, rebound_rear_clicks: null, sag_front_mm: null, sag_rear_mm: null,
  },
}

describe('spec sheet values for a plan category', () => {
  it('maps engine oil, fluids and fork oil', () => {
    expect(specValues('engine_oil', specs, 'petrol')).toEqual({ specification: '5W-30 VW 504 00', quantityMl: 4700, oemPart: '06L115562B', perLeg: false })
    expect(specValues('engine_oil', { ...specs, engine_oil_viscosity: '' }, 'petrol')?.specification).toBe('VW 504 00')
    expect(specValues('transmission_fluid', specs, 'petrol')).toEqual({ specification: 'G 052 182', quantityMl: 2000, oemPart: '', perLeg: false })
    expect(specValues('differential_fluid', specs, 'petrol')).toEqual({ specification: '', quantityMl: 900, oemPart: '', perLeg: false })
    expect(specValues('brake_fluid', specs, 'petrol')).toEqual({ specification: 'DOT 4', quantityMl: null, oemPart: '', perLeg: false })
    expect(specValues('fork_oil', specs, 'petrol')).toEqual({ specification: 'SAE 10W', quantityMl: 492, oemPart: '', perLeg: true })
  })

  it('returns null without values, for custom and other categories', () => {
    expect(specValues('coolant', specs, 'petrol')).toBeNull()
    expect(specValues(null, specs, 'petrol')).toBeNull()
    expect(specValues('valve_clearance', specs, 'petrol')).toBeNull()
    expect(specValues('air_filter', specs, 'petrol')).toBeNull()
  })

  it('formats spark plugs as count and type, only for engines that have them', () => {
    expect(specValues('spark_glow_plugs', specs, 'petrol')).toEqual({ specification: '4 × NGK LMAR8A-9', quantityMl: null, oemPart: '', perLeg: false })
    expect(specValues('spark_glow_plugs', specs, null)?.specification).toBe('4 × NGK LMAR8A-9')
    const typeOnly = { ...specs, parts: { ...specs.parts, spark_plug_count: null } }
    expect(specValues('spark_glow_plugs', typeOnly, 'petrol')?.specification).toBe('NGK LMAR8A-9')
    const countOnly = { ...specs, parts: { ...specs.parts, spark_plug_type: ' ' } }
    expect(specValues('spark_glow_plugs', countOnly, 'petrol')).toBeNull()
    expect(specValues('spark_glow_plugs', specs, 'diesel')).toBeNull()
    expect(specValues('spark_glow_plugs', specs, 'electric')).toBeNull()
  })
})

describe('filling a plan row from the spec sheet', () => {
  const oil = specValues('engine_oil', specs, 'petrol')
  if (!oil) throw new Error('no engine oil values')

  it('fills only empty fields and keeps typed values', () => {
    const typed = { ...emptyRow('1', 'L'), brand: 'Castrol', specification: '5W-40' }
    const filled = fillFromSpecs(typed, oil, 'point')
    expect(filled).toMatchObject({ brand: 'Castrol', specification: '5W-40', quantity: '4.7', oemPart: '06L115562B', aftermarketPart: '' })
    expect(canFill(filled, oil)).toBe(false)
    expect(fillFromSpecs(filled, oil, 'point')).toBe(filled)
    expect(canFill(typed, oil)).toBe(true)
  })

  it('puts the quantity in the row unit and saves the exact mL untouched', () => {
    const inQuarts = fillFromSpecs(emptyRow('1', 'qt'), oil, 'point')
    expect(inQuarts.quantity).toBe('4.97')
    expect(planBody([inQuarts], 'km', 'point').items[0]?.parts).toEqual({
      brand: '', specification: '5W-30 VW 504 00', quantity_ml: 4700, quantity_unit: 'qt', oem_part_number: '06L115562B', aftermarket_part_number: '',
    })
    const inLitres = fillFromSpecs(emptyRow('1', 'L'), oil, 'comma')
    expect(inLitres.quantity).toBe('4,7')
    expect(planBody([inLitres], 'km', 'comma').items[0]?.parts?.quantity_ml).toBe(4700)
  })
})
