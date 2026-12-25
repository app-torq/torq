import { afterEach, describe, expect, it, vi } from 'vitest'
import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter, Outlet, Route, Routes } from 'react-router'
import { vehiclePermissions } from '../../lib/permissions'
import type { OdometerReading, Vehicle } from '../../lib/types'
import { renderWithApp } from '../../test/render'
import { HourReadingsPage, OdometerReadingsPage } from './ReadingsPage'
import { VehicleOverview } from './VehicleOverview'

const vehicle: Vehicle = {
  id: 4, vehicle_type: 'car', make: 'Volvo', model: 'V70', chassis_code: '', model_year: null, engine_code: '',
  vin: null, license_plate: null, hsn: null, tsn: null, displacement_cc: null, power_kw: null, power_w: null, fuel_type: null,
  current_odometer_km: 100120, odometer_unit: 'km', has_odometer: true, hour_meters: [{ id: 3, name: 'Heater', current_hours: 20 }],
  displacement_unit: null, power_unit: null, avatar_url: null, archived: false, reminder_counts: { due_soon: 0, overdue: 0 },
  created_at: 'x', updated_at: 'x', permissions: vehiclePermissions,
}

/** 120 readings 10 km apart, newest first. */
const readings: OdometerReading[] = Array.from({ length: 120 }, (_, i) => ({
  id: 120 - i, reading_date: '2026-10-01', odometer_km: 101200 - i * 10, source: 'quick_update',
  ...(i < 119 ? { previous_odometer_km: 101190 - i * 10 } : {}),
}))

/** Serves the reading lists page by page; a filter with from=2030-… matches nothing. */
function serve() {
  const urls: URL[] = []
  vi.spyOn(globalThis, 'fetch').mockImplementation((input) => {
    const url = new URL(typeof input === 'string' ? input : input instanceof Request ? input.url : input.href, 'http://torq.test')
    let body: unknown = { items: [], total: 0 }
    if (url.pathname.endsWith('readings')) {
      urls.push(url)
      if (url.pathname.includes('/hour-meters/')) {
        body = { items: [{ id: 9, reading_date: '2026-10-02', hours: 20, previous_hours: 17.5, source: 'quick_update', created_at: 'x' }], total: 1 }
      } else if (!url.searchParams.get('from')?.startsWith('2030')) {
        const offset = Number(url.searchParams.get('offset') ?? 0)
        const limit = Number(url.searchParams.get('limit'))
        body = { items: readings.slice(offset, offset + limit), total: readings.length }
      }
    }
    return Promise.resolve(new Response(JSON.stringify(body), { status: 200, headers: { 'Content-Type': 'application/json' } }))
  })
  return urls
}

function open(path: string, v: Vehicle = vehicle) {
  return renderWithApp(
    <MemoryRouter initialEntries={[path]}>
      <Routes>
        <Route path="/vehicles/:id" element={<Outlet context={v} />}>
          <Route index element={<VehicleOverview />} />
          <Route path="readings" element={<OdometerReadingsPage />} />
          <Route path="readings/hours/:meterId" element={<HourReadingsPage />} />
        </Route>
      </Routes>
    </MemoryRouter>,
  )
}

afterEach(() => { vi.restoreAllMocks() })

describe('ReadingsPage', () => {
  it('loads more readings by offset until all are there', async () => {
    const urls = serve()
    open('/vehicles/4/readings')
    expect(await screen.findByText('120 readings')).toBeInTheDocument()
    expect(screen.getAllByRole('row')).toHaveLength(50)
    await userEvent.click(screen.getByRole('button', { name: 'Load more' }))
    await waitFor(() => { expect(screen.getAllByRole('row')).toHaveLength(100) })
    await userEvent.click(screen.getByRole('button', { name: 'Load more' }))
    await waitFor(() => { expect(screen.getAllByRole('row')).toHaveLength(120) })
    expect(screen.queryByRole('button', { name: 'Load more' })).toBeNull()
    expect(urls.map((u) => [u.searchParams.get('limit'), u.searchParams.get('offset')])).toEqual([['50', '0'], ['50', '50'], ['50', '100']])
  })

  it('filters by date and says when nothing matches', async () => {
    const urls = serve()
    open('/vehicles/4/readings?to=2030-12-31')
    await screen.findByText('120 readings')
    await userEvent.type(screen.getByLabelText('From'), '2030-01-01')
    expect(await screen.findByText('No readings in this period.')).toBeInTheDocument()
    const last = urls.at(-1)?.searchParams
    expect([last?.get('from'), last?.get('to')]).toEqual(['2030-01-01', '2030-12-31'])
    // Only complete dates are requested.
    expect(urls).toHaveLength(2)
  })

  it('shows the readings of an hour meter', async () => {
    const urls = serve()
    open('/vehicles/4/readings/hours/3')
    expect(await screen.findByRole('heading', { name: 'Heater: readings' })).toBeInTheDocument()
    expect(await screen.findByText('+2.5 h')).toBeInTheDocument()
    expect(screen.getByText('1 reading')).toBeInTheDocument()
    expect(urls[0]?.pathname).toBe('/api/v1/hour-meters/3/readings')
  })

  it('offers no corrections on an archived vehicle', async () => {
    serve()
    open('/vehicles/4/readings', { ...vehicle, archived: true })
    await screen.findByText('120 readings')
    expect(screen.queryByRole('button', { name: 'Correct reading' })).toBeNull()
  })

  it('is not found without an odometer or for an unknown meter', () => {
    const urls = serve()
    const first = open('/vehicles/4/readings', { ...vehicle, has_odometer: false })
    expect(screen.getByText('This item no longer exists.')).toBeInTheDocument()
    first.unmount()
    open('/vehicles/4/readings/hours/99')
    expect(screen.getByText('This item no longer exists.')).toBeInTheDocument()
    expect(urls).toHaveLength(0)
  })

  it('is linked from the overview with the number of readings', async () => {
    const urls = serve()
    open('/vehicles/4')
    expect(await screen.findByRole('link', { name: 'Show all readings (120)' })).toHaveAttribute('href', '/vehicles/4/readings')
    expect(await screen.findByRole('link', { name: 'Show all readings (1)' })).toHaveAttribute('href', '/vehicles/4/readings/hours/3')
    expect(urls.map((u) => u.searchParams.get('limit'))).toEqual(['50', '50'])
  })
})
