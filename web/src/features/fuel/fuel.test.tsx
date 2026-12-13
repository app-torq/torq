import { afterEach, describe, expect, it, vi } from 'vitest'
import { screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter, Outlet, Route, Routes } from 'react-router'
import type { ReactNode } from 'react'
import type { FillUp, FillUpList, Permission, Vehicle } from '../../lib/types'
import { renderWithApp, testSession } from '../../test/render'
import { visibleTabs } from '../vehicles/tabs'
import { priceFromTotal, totalFromPrice } from './cost'
import { FillUpDialog } from './FillUpDialog'
import { FuelPage } from './FuelPage'

function makeVehicle(permissions: Permission[], overrides: Partial<Vehicle> = {}): Vehicle {
  return {
    id: 4,
    vehicle_type: 'car',
    make: 'Volkswagen',
    model: 'Golf',
    chassis_code: '',
    model_year: 2021,
    engine_code: '',
    vin: null,
    license_plate: null,
    hsn: null,
    tsn: null,
    displacement_cc: null,
    power_kw: null,
    power_w: null,
    fuel_type: null,
    current_odometer_km: 11000,
    odometer_unit: 'km',
    has_odometer: true,
    hour_meters: [],
    displacement_unit: null,
    power_unit: null,
    avatar_url: null,
    archived: false,
    reminder_counts: { due_soon: 0, overdue: 0 },
    created_at: 'x',
    updated_at: 'x',
    permissions,
    fuel_logging: true,
    ...overrides,
  }
}

function makeFillUp(overrides: Partial<FillUp> = {}): FillUp {
  return {
    id: 1,
    vehicle_id: 4,
    fill_date: '2026-11-01',
    odometer_km: 10000,
    volume_ml: 40000,
    price_per_l_cents: 179.9,
    total_cost_cents: 7196,
    full_tank: true,
    missed_previous: false,
    notes: '',
    economy_distance_km: null,
    economy_volume_ml: null,
    created_at: 'x',
    updated_at: 'x',
    ...overrides,
  }
}

// Newest first, as the server lists them.
const list: FillUpList = {
  items: [
    makeFillUp({ id: 4, fill_date: '2026-12-01', odometer_km: 11000, volume_ml: 30000, total_cost_cents: null, price_per_l_cents: null, economy_distance_km: 500, economy_volume_ml: 30000 }),
    makeFillUp({ id: 3, fill_date: '2026-11-20', odometer_km: 10500, volume_ml: 35000, total_cost_cents: 6297, economy_distance_km: 500, economy_volume_ml: 35000, notes: 'Aral, Super E10' }),
    makeFillUp({ id: 2, fill_date: '2026-11-10', odometer_km: 10200, volume_ml: 20000, full_tank: false, missed_previous: true, total_cost_cents: null, price_per_l_cents: null }),
    makeFillUp({ id: 1 }),
  ],
  summary: { count: 4, total_volume_ml: 125000, total_cost_cents: 13493, measured_distance_km: 1000, measured_volume_ml: 65000 },
}

function json(body: unknown, status = 200) {
  return new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } })
}

function mockList(body: FillUpList = list) {
  return vi.spyOn(globalThis, 'fetch').mockImplementation((input) => {
    const url = typeof input === 'string' ? input : input instanceof Request ? input.url : String(input)
    if (url.endsWith('/vehicles/4/fill-ups')) return Promise.resolve(json(body))
    return Promise.resolve(json({}))
  })
}

function inVehicle(v: Vehicle, ui: ReactNode, session = testSession) {
  return renderWithApp(
    <MemoryRouter>
      <Routes>
        <Route element={<Outlet context={v} />}>
          <Route path="*" element={ui} />
        </Route>
      </Routes>
    </MemoryRouter>,
    session,
  )
}

const nbsp = (s: string | null) => (s ?? '').replace(/[\u00a0\u202f]/g, ' ')

afterEach(() => { vi.restoreAllMocks() })

describe('cost', () => {
  it('rounds the total to the cent and derives the price from a total', () => {
    expect(totalFromPrice(179.9, 40000)).toBe(7196)
    expect(totalFromPrice(179.9, 35000)).toBe(6297)
    expect(totalFromPrice(150, 33333)).toBe(5000)
    expect(priceFromTotal(8000, 40000)).toBe(200)
  })
})

describe('FuelPage', () => {
  it('shows the summary, the trend and the fill-ups in L/100 km', async () => {
    mockList()
    inVehicle(makeVehicle(['fuel.write', 'fuel.delete']), <FuelPage />)

    const summary = await screen.findByRole('region', { name: 'Fuel summary' })
    // 65 L over 1,000 km, not the mean of the single figures.
    expect(within(summary).getByText('6.5 L/100 km')).toBeInTheDocument()
    expect(within(summary).getByText('€134.93')).toBeInTheDocument()
    expect(within(summary).getByText('125 L')).toBeInTheDocument()
    expect(within(summary).getByText('4 fill-ups')).toBeInTheDocument()
    expect(within(summary).getByText('1,000 km')).toBeInTheDocument()

    expect(screen.getByRole('group', { name: 'Fuel economy per fill-up' })).toBeInTheDocument()

    const rows = within(screen.getByRole('table')).getAllByRole('row')
    expect(rows).toHaveLength(5)
    const [, newest, second, partial, first] = rows
    if (!newest || !second || !partial || !first) throw new Error('expected four fill-up rows')
    expect(within(newest).getByText('6.0 L/100 km')).toBeInTheDocument()
    expect(within(second).getByText('7.0 L/100 km')).toBeInTheDocument()
    expect(within(second).getByText('€62.97')).toBeInTheDocument()
    expect(nbsp(within(second).getByText(/\/L$/).textContent)).toBe('€1.799/L')
    expect(within(second).getByText('10,500 km')).toBeInTheDocument()
    expect(within(second).getByText('Aral, Super E10')).toBeInTheDocument()
    expect(within(partial).getByText('Partial')).toBeInTheDocument()
    expect(within(partial).getByText('Previous fill-up not logged')).toBeInTheDocument()
    expect(within(first).getAllByText('—').length).toBeGreaterThan(0)

    expect(screen.getByRole('button', { name: 'Log fill-up' })).toBeInTheDocument()
    expect(within(newest).getByRole('button', { name: 'Edit' })).toBeInTheDocument()
    expect(within(newest).getByRole('button', { name: 'Delete' })).toBeInTheDocument()
  })

  it('uses the user\'s economy unit', async () => {
    mockList()
    const session = { ...testSession, user: { ...testSession.user, fuel_economy_unit: 'mpg_us' as const } }
    inVehicle(makeVehicle([]), <FuelPage />, session)

    const summary = await screen.findByRole('region', { name: 'Fuel summary' })
    expect(within(summary).getByText('36.2 mpg')).toBeInTheDocument()
    const rows = within(screen.getByRole('table')).getAllByRole('row')
    expect(within(rows[2] as HTMLElement).getByText('33.6 mpg')).toBeInTheDocument()
  })

  it('says economy needs two full fill-ups and hides the chart before that', async () => {
    mockList({ items: [makeFillUp()], summary: { count: 1, total_volume_ml: 40000, total_cost_cents: 7196, measured_distance_km: 0, measured_volume_ml: 0 } })
    inVehicle(makeVehicle([]), <FuelPage />)

    expect(await screen.findByText('Fuel economy needs two full fill-ups with odometer readings.')).toBeInTheDocument()
    expect(screen.queryByRole('group', { name: 'Fuel economy per fill-up' })).toBeNull()
    expect(screen.queryByText('Average economy')).toBeNull()
  })

  it('hides write and delete actions without the permissions', async () => {
    mockList()
    inVehicle(makeVehicle([]), <FuelPage />)

    await screen.findByRole('table')
    expect(screen.queryByRole('button', { name: 'Log fill-up' })).toBeNull()
    expect(screen.queryByRole('button', { name: 'Edit' })).toBeNull()
    expect(screen.queryByRole('button', { name: 'Delete' })).toBeNull()
  })

  it('shows nothing about fuel while fuel logging is off', () => {
    const fetchSpy = mockList()
    inVehicle(makeVehicle(['fuel.write'], { fuel_logging: false }), <FuelPage />)

    expect(screen.getByText('This item no longer exists.')).toBeInTheDocument()
    expect(screen.queryByRole('heading', { name: 'Fuel' })).toBeNull()
    expect(fetchSpy).not.toHaveBeenCalled()
  })
})

describe('FillUpDialog', () => {
  function body(fetchSpy: { mock: { calls: unknown[][] } }, method: string): Record<string, unknown> {
    const call = (fetchSpy.mock.calls as [string, RequestInit | undefined][]).find(([, init]) => init?.method === method)
    if (!call) throw new Error(`no ${method} request`)
    return JSON.parse(call[1]?.body as string) as Record<string, unknown>
  }

  it('calculates the total from price and amount and sends the price', async () => {
    const fetchSpy = vi.spyOn(globalThis, 'fetch').mockResolvedValue(json({ fill_up: makeFillUp() }, 201))
    inVehicle(makeVehicle(['fuel.write']), <FillUpDialog open onClose={() => undefined} vehicle={makeVehicle(['fuel.write'])} />)

    expect(screen.getByText('Current odometer: 11,000 km')).toBeInTheDocument()
    await userEvent.type(screen.getByLabelText(/^Odometer/), '11420')
    await userEvent.type(screen.getByLabelText('Amount'), '40')
    await userEvent.type(screen.getByLabelText(/^Price per L/), '1.799')
    expect(screen.getByLabelText(/^Total/)).toHaveValue('71.96')
    expect(screen.getByLabelText('Full tank')).toBeChecked()
    expect(screen.getByLabelText('Missed a fill-up before this')).not.toBeChecked()

    await userEvent.click(screen.getByRole('button', { name: 'Save' }))
    await vi.waitFor(() => { expect(fetchSpy.mock.calls.some(([, init]) => init?.method === 'POST')).toBe(true) })
    const sent = body(fetchSpy, 'POST')
    expect(sent).toMatchObject({ odometer_km: 11420, volume_ml: 40000, price_per_l_cents: 179.9, total_cost_cents: null, full_tank: true, missed_previous: false })
    expect(fetchSpy.mock.calls[0]?.[0]).toBe('/api/v1/vehicles/4/fill-ups')
  })

  it('derives the price from a typed total and sends the total', async () => {
    const fetchSpy = vi.spyOn(globalThis, 'fetch').mockResolvedValue(json({ fill_up: makeFillUp() }, 201))
    inVehicle(makeVehicle(['fuel.write']), <FillUpDialog open onClose={() => undefined} vehicle={makeVehicle(['fuel.write'])} />)

    await userEvent.type(screen.getByLabelText('Amount'), '40')
    await userEvent.type(screen.getByLabelText(/^Total/), '80')
    expect(screen.getByLabelText(/^Price per L/)).toHaveValue('2')
    await userEvent.click(screen.getByLabelText('Full tank'))

    await userEvent.click(screen.getByRole('button', { name: 'Save' }))
    await vi.waitFor(() => { expect(fetchSpy.mock.calls.some(([, init]) => init?.method === 'POST')).toBe(true) })
    expect(body(fetchSpy, 'POST')).toMatchObject({ volume_ml: 40000, price_per_l_cents: null, total_cost_cents: 8000, full_tank: false, odometer_km: null })
  })

  it('keeps the stored values of an untouched fill-up in gallons', async () => {
    const fetchSpy = vi.spyOn(globalThis, 'fetch').mockResolvedValue(json({ fill_up: makeFillUp() }))
    const session = { ...testSession, user: { ...testSession.user, volume_unit: 'qt' as const } }
    const fillUp = makeFillUp({ id: 9, volume_ml: 41234, price_per_l_cents: 179.93, total_cost_cents: 7420 })
    inVehicle(makeVehicle(['fuel.write']), <FillUpDialog open onClose={() => undefined} vehicle={makeVehicle(['fuel.write'])} fillUp={fillUp} />, session)

    expect(screen.getByLabelText('Amount')).toHaveValue('10.893')
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))
    await vi.waitFor(() => { expect(fetchSpy.mock.calls.some(([, init]) => init?.method === 'PUT')).toBe(true) })
    expect(body(fetchSpy, 'PUT')).toMatchObject({ volume_ml: 41234, price_per_l_cents: 179.93, total_cost_cents: 7420, odometer_km: 10000 })
    expect(fetchSpy.mock.calls[0]?.[0]).toBe('/api/v1/fill-ups/9')
  })

  it('requires an amount', async () => {
    const fetchSpy = vi.spyOn(globalThis, 'fetch').mockResolvedValue(json({}))
    inVehicle(makeVehicle(['fuel.write']), <FillUpDialog open onClose={() => undefined} vehicle={makeVehicle(['fuel.write'])} />)

    await userEvent.click(screen.getByRole('button', { name: 'Save' }))
    expect(await screen.findByText('Required.')).toBeInTheDocument()
    expect(fetchSpy).not.toHaveBeenCalled()
  })
})

describe('vehicle tabs', () => {
  const names = (v: Vehicle, perms: Permission[]) => visibleTabs(v, (p) => perms.includes(p)).map((t) => t.to)

  it('shows the Fuel tab after Service only with fuel logging on and fuel.view', () => {
    expect(names(makeVehicle([]), ['service_logs.view', 'fuel.view'])).toEqual(['', 'specs', 'service', 'fuel'])
    expect(names(makeVehicle([], { fuel_logging: false }), ['service_logs.view', 'fuel.view'])).toEqual(['', 'specs', 'service'])
    const older: Partial<Vehicle> = makeVehicle([])
    delete older.fuel_logging
    expect(names(older as Vehicle, ['fuel.view'])).toEqual(['', 'specs'])
    expect(names(makeVehicle([]), ['service_logs.view'])).toEqual(['', 'specs', 'service'])
  })
})
