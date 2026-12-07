import { afterEach, describe, expect, it, vi } from 'vitest'
import { screen } from '@testing-library/react'
import { MemoryRouter } from 'react-router'
import { vehiclePermissions } from '../../lib/permissions'
import type { CostReport, Vehicle } from '../../lib/types'
import { renderWithApp } from '../../test/render'
import { ReportsPage } from './ReportsPage'

const vehicles: Vehicle[] = [{
  id: 4, vehicle_type: 'car', make: 'Volkswagen', model: 'Golf', chassis_code: '', model_year: null, engine_code: '',
  vin: null, license_plate: null, hsn: null, tsn: null, displacement_cc: null, power_kw: null, power_w: null, fuel_type: null,
  current_odometer_km: 120000, odometer_unit: 'km', has_odometer: true, hour_meters: [], displacement_unit: null, power_unit: null,
  avatar_url: null, archived: false, reminder_counts: { due_soon: 0, overdue: 0 }, created_at: 'x', updated_at: 'x', permissions: vehiclePermissions,
}]

const report: CostReport = {
  from: '2026-01-01',
  to: '2026-12-31',
  total_cents: 100000,
  by_source: {
    routine_service_cents: 20000,
    self_repair_cents: 10000,
    accessories_cents: 10000,
    tyres_cents: 60000,
  },
  by_cost_type: { parts_cents: 90000, fluids_cents: 10000, other_cents: 0 },
  distance_km: 10000,
  cost_per_km_cents: 10,
  hours: null,
  cost_per_hour_cents: null,
  by_vehicle: [{
    vehicle_id: 4,
    total_cents: 100000,
    by_source: {
      routine_service_cents: 20000,
      self_repair_cents: 10000,
      accessories_cents: 10000,
      tyres_cents: 60000,
    },
    by_cost_type: { parts_cents: 90000, fluids_cents: 10000, other_cents: 0 },
    distance_km: 10000,
    cost_per_km_cents: 10,
    hours: null,
    cost_per_hour_cents: null,
  }],
}

afterEach(() => { vi.restoreAllMocks() })

describe('ReportsPage', () => {
  it('shows tyres_cents in the breakdown and vehicle table', async () => {
    vi.spyOn(globalThis, 'fetch').mockImplementation((input) => {
      const url = typeof input === 'string' ? input : input instanceof URL ? input.href : input.url
      const body = url.includes('/vehicles') ? { items: vehicles, total: 1 } : report
      return Promise.resolve(new Response(JSON.stringify(body), { status: 200, headers: { 'Content-Type': 'application/json' } }))
    })
    renderWithApp(<MemoryRouter><ReportsPage /></MemoryRouter>)
    expect(await screen.findByText('Service, projects and accessories')).toBeInTheDocument()
    expect(screen.getAllByText('Tyres')).toHaveLength(2)
    expect(screen.getAllByText(/600\.00/)).toHaveLength(2)
  })
})
