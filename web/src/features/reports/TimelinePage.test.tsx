import { afterEach, describe, expect, it, vi } from 'vitest'
import { screen } from '@testing-library/react'
import { MemoryRouter, Outlet, Route, Routes } from 'react-router'
import { vehiclePermissions } from '../../lib/permissions'
import type { TimelineItem, Vehicle } from '../../lib/types'
import { renderWithApp } from '../../test/render'
import { TimelinePage } from './TimelinePage'

const vehicle: Vehicle = {
  id: 4, vehicle_type: 'car', make: 'Volkswagen', model: 'Golf', chassis_code: '', model_year: null, engine_code: '',
  vin: null, license_plate: null, hsn: null, tsn: null, displacement_cc: null, power_kw: null, power_w: null, fuel_type: null,
  current_odometer_km: 120000, odometer_unit: 'km', has_odometer: true, hour_meters: [], displacement_unit: null, power_unit: null,
  avatar_url: null, archived: false, reminder_counts: { due_soon: 0, overdue: 0 }, created_at: 'x', updated_at: 'x', permissions: vehiclePermissions,
}

function respond(items: TimelineItem[]) {
  return vi.spyOn(globalThis, 'fetch').mockImplementation((input) => {
    const url = typeof input === 'string' ? input : input instanceof URL ? input.href : input.url
    if (url.includes('/service-categories')) {
      return Promise.resolve(new Response(JSON.stringify({ items: [], total: 0 }), { status: 200, headers: { 'Content-Type': 'application/json' } }))
    }
    return Promise.resolve(new Response(JSON.stringify({ items, total: items.length }), { status: 200, headers: { 'Content-Type': 'application/json' } }))
  })
}

function renderTimeline() {
  return renderWithApp(
    <MemoryRouter initialEntries={['/vehicles/4/history']}>
      <Routes>
        <Route element={<Outlet context={vehicle} />}>
          <Route path="/vehicles/:id/history" element={<TimelinePage />} />
        </Route>
      </Routes>
    </MemoryRouter>,
  )
}

afterEach(() => { vi.restoreAllMocks() })

describe('TimelinePage', () => {
  it('renders tyre swap entries with link to set or tyres tab and subtitle', async () => {
    respond([
      {
        kind: 'tyre_swap',
        id: 12,
        date: '2026-04-10',
        odometer_km: 118000,
        title: 'Summer 18"',
        subtitle: 'Winter 17"',
        entity_id: 5,
        total_cents: 0,
        odometer_recorded: true,
        meter_readings: [],
      },
      {
        kind: 'tyre_swap',
        id: 11,
        date: '2025-11-01',
        odometer_km: 110000,
        title: 'Winter 17"',
        total_cents: 0,
        odometer_recorded: true,
        meter_readings: [],
      },
    ])
    renderTimeline()
    expect(await screen.findByText('Summer 18"')).toBeInTheDocument()
    expect(screen.getByText('Unmounted: Winter 17"')).toBeInTheDocument()
    expect(screen.getByRole('link', { name: /Summer 18"/ })).toHaveAttribute('href', '/vehicles/4/tyres/5')
    expect(screen.getByRole('link', { name: /110,000 km.*Winter 17"/ })).toHaveAttribute('href', '/vehicles/4/tyres')
    expect(screen.queryByText(/0\.00/)).toBeNull()
  })
})
