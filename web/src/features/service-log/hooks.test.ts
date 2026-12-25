import { describe, expect, it } from 'vitest'
import type { ServiceCategory, VehicleType } from '../../lib/types'
import { appliesTo } from './hooks'

const category = (vehicle_type: VehicleType | null): ServiceCategory => ({
  id: 1, builtin_key: 'cabin_filter', custom_name: null, is_fluid: false, default_interval_km: null, default_interval_months: null, archived: false, vehicle_type,
})

describe('appliesTo', () => {
  it('offers car categories for cars, vans and unknown types, not for motorcycles', () => {
    expect(appliesTo(category('car'), 'car')).toBe(true)
    expect(appliesTo(category('car'), 'van')).toBe(true)
    expect(appliesTo(category('car'), 'tractor' as VehicleType)).toBe(true)
    expect(appliesTo(category('car'), 'motorcycle')).toBe(false)
  })

  it('offers motorcycle categories only for motorcycles', () => {
    expect(appliesTo(category('motorcycle'), 'motorcycle')).toBe(true)
    expect(appliesTo(category('motorcycle'), 'car')).toBe(false)
    expect(appliesTo(category('motorcycle'), 'van')).toBe(false)
  })

  it('offers general categories always and everything without a vehicle', () => {
    expect(appliesTo(category(null), 'van')).toBe(true)
    expect(appliesTo(category('motorcycle'), undefined)).toBe(true)
  })
})
