import { afterEach, describe, expect, it, vi } from 'vitest'
import { screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter, Outlet, Route, Routes } from 'react-router'
import type { ReactNode } from 'react'
import type { Permission, ServiceLog, TyreSet, TyreSpareWheel, TyreSwap, TyreTreadMeasurement, Vehicle } from '../../lib/types'
import { renderWithApp, testSession } from '../../test/render'
import { parseDotAge, treadStatus } from './dot'
import { SwapDialog } from './SwapDialog'
import { TreadDialog } from './TreadDialog'
import { SpareWheelForm } from './SpareWheelFormPage'
import { TyreSetDetailPage } from './TyreSetDetailPage'
import { TyreSetForm } from './TyreSetFormPage'
import { TyresTab } from './TyresTab'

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
    current_odometer_km: 84000,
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
    ...overrides,
  }
}

function makeSet(overrides: Partial<TyreSet> = {}): TyreSet {
  return {
    id: 1,
    vehicle_id: 4,
    name: 'Summer 18" Michelin',
    season: 'summer',
    brand: 'Michelin',
    model: 'Pilot Sport 5',
    size_front: '225/40 R18',
    size_rear: '',
    dot_front: '2024',
    dot_rear: '',
    wheel_details: '8Jx18 ET45',
    storage_location: 'Garage rack',
    purchase_date: '2024-04-01',
    purchase_cost_cents: 65000,
    wheels_cost_cents: null,
    total_cents: 65000,
    retired: false,
    notes: '',
    mounted: false,
    mounted_axle: null,
    distance_km: 12500,
    latest_tread: null,
    tread_count: 0,
    created_at: 'x',
    updated_at: 'x',
    ...overrides,
  }
}

function makeSwap(overrides: Partial<TyreSwap> = {}): TyreSwap {
  return {
    id: 10,
    vehicle_id: 4,
    mounted_set_id: 1,
    mounted_set_name: 'Summer 18" Michelin',
    unmounted_set_id: 2,
    unmounted_set_name: 'Winter 17" Continental',
    axle: 'all',
    swapped_on: '2026-04-02',
    odometer_km: 82000,
    hour_meter_id: null,
    hours: null,
    service_log_id: null,
    notes: 'Torqued to 120 Nm',
    created_at: 'x',
    updated_at: 'x',
    ...overrides,
  }
}

function makeTread(overrides: Partial<TyreTreadMeasurement> = {}): TyreTreadMeasurement {
  return {
    id: 20,
    tyre_set_id: 1,
    measured_on: '2026-06-01',
    odometer_km: 84000,
    hour_meter_id: null,
    hours: null,
    front_left_mm: 6.5,
    front_right_mm: 6.4,
    rear_left_mm: 7.0,
    rear_right_mm: 7.1,
    front_mm: null,
    rear_mm: null,
    min_depth_mm: 6.4,
    notes: '',
    created_at: 'x',
    updated_at: 'x',
    ...overrides,
  }
}

function json(body: unknown, status = 200) {
  return new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } })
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

afterEach(() => { vi.restoreAllMocks() })

describe('dot.ts', () => {
  it('parses valid WWYY DOT codes and classifies age status', () => {
    const now = new Date(Date.UTC(2026, 5, 15)) // ~week 24 of 2026
    expect(parseDotAge('2426', now)).toEqual({ week: 24, year: 2026, ageYears: 0, status: 'ok' })
    expect(parseDotAge('2423', now)).toEqual({ week: 24, year: 2023, ageYears: 3, status: 'ok' })
    expect(parseDotAge('2520', now)).toEqual({ week: 25, year: 2020, ageYears: 5, status: 'ok' })
    expect(parseDotAge('2420', now)).toEqual({ week: 24, year: 2020, ageYears: 6, status: 'caution' })
    expect(parseDotAge('1016', now)).toEqual({ week: 10, year: 2016, ageYears: 10, status: 'old' })
    expect(parseDotAge('5320', now)).toEqual({ week: 53, year: 2020, ageYears: 5, status: 'ok' })
  })

  it('returns null for empty or invalid DOT codes', () => {
    expect(parseDotAge('')).toBeNull()
    expect(parseDotAge('123')).toBeNull()
    expect(parseDotAge('12345')).toBeNull()
    expect(parseDotAge('0023')).toBeNull()
    expect(parseDotAge('5423')).toBeNull()
    expect(parseDotAge('abcd')).toBeNull()
  })

  it('computes treadStatus per season', () => {
    expect(treadStatus(null, 'summer')).toBeNull()
    expect(treadStatus(1.5, 'summer')).toBe('critical')
    expect(treadStatus(1.5, 'winter')).toBe('critical')
    expect(treadStatus(1.6, 'summer')).toBe('low')
    expect(treadStatus(2.9, 'summer')).toBe('low')
    expect(treadStatus(3.0, 'summer')).toBe('ok')
    expect(treadStatus(3.5, 'all_season')).toBe('ok')
    expect(treadStatus(3.5, 'other')).toBe('ok')
    expect(treadStatus(3.9, 'winter')).toBe('low')
    expect(treadStatus(4.0, 'winter')).toBe('ok')
  })
})

describe('TyresTab', () => {
  it('lists active sets (mounted first, then stored), retired sets, badges, and swap history', async () => {
    const sets: TyreSet[] = [
      makeSet({
        id: 2,
        name: 'Winter 17" Continental',
        season: 'winter',
        brand: 'Continental',
        model: 'WinterContact TS 870',
        size_front: '205/55 R17',
        size_rear: '225/50 R17',
        dot_front: '0119',
        storage_location: 'Tyre hotel',
        mounted: false,
        distance_km: 9200,
        latest_tread: makeTread({ min_depth_mm: 3.5 }),
      }),
      makeSet({
        id: 1,
        name: 'Summer 18" Michelin',
        season: 'summer',
        mounted: true, mounted_axle: 'all',
        storage_location: 'Garage rack',
        distance_km: 12500,
        latest_tread: makeTread({ min_depth_mm: 6.4 }),
      }),
      makeSet({
        id: 3,
        name: 'Old Track Set',
        season: 'other',
        brand: 'Toyo',
        model: 'R888R',
        dot_front: '0114',
        retired: true,
        mounted: false,
        distance_km: 4000,
        latest_tread: makeTread({ min_depth_mm: 1.4 }),
      }),
    ]
    const swaps: TyreSwap[] = [makeSwap()]

    vi.spyOn(globalThis, 'fetch').mockImplementation((input) => {
      const url = typeof input === 'string' ? input : input instanceof Request ? input.url : String(input)
      if (url.endsWith('/tyre-sets')) return Promise.resolve(json({ items: sets }))
      if (url.endsWith('/tyre-swaps')) return Promise.resolve(json({ items: swaps }))
      return Promise.resolve(json({}))
    })

    inVehicle(makeVehicle(['tyres.write', 'tyres.delete']), <TyresTab />)

    const activeRegion = await screen.findByRole('region', { name: 'Active' })
    const activeItems = within(activeRegion).getAllByRole('listitem')
    expect(activeItems).toHaveLength(2)
    const [firstItem, secondItem] = activeItems
    if (!firstItem || !secondItem) throw new Error('Expected two active items')
    // Mounted set must appear before stored set
    expect(within(firstItem).getByText('Summer 18" Michelin')).toBeInTheDocument()
    expect(within(firstItem).getByText('Mounted')).toBeInTheDocument()
    // Storage location is omitted when mounted
    expect(within(firstItem).queryByText(/Garage rack/)).toBeNull()
    expect(within(firstItem).getByRole('button', { name: 'Unmount' })).toBeInTheDocument()
    expect(within(firstItem).getByRole('button', { name: 'Log measurement' })).toBeInTheDocument()

    // Stored set shows stored badge, staggered size, storage location, ageing badge, low winter tread badge, and Mount button
    expect(within(secondItem).getByText('Winter 17" Continental')).toBeInTheDocument()
    expect(within(secondItem).getByText('Stored')).toBeInTheDocument()
    expect(within(secondItem).getByText('205/55 R17 / 225/50 R17')).toBeInTheDocument()
    expect(within(secondItem).getByText(/Tyre hotel/)).toBeInTheDocument()
    expect(within(secondItem).getByText('Ageing (6+ yrs)')).toBeInTheDocument()
    expect(within(secondItem).getByText('Low tread')).toBeInTheDocument()
    expect(within(secondItem).getByRole('button', { name: 'Mount set' })).toBeInTheDocument()

    // Retired set in its own section with old DOT badge and critical tread badge
    const retiredRegion = screen.getByRole('region', { name: 'Retired sets' })
    expect(within(retiredRegion).getByText('Old Track Set')).toBeInTheDocument()
    expect(within(retiredRegion).getByText('Retired')).toBeInTheDocument()
    expect(within(retiredRegion).getByText('Old (10+ yrs)')).toBeInTheDocument()
    expect(within(retiredRegion).getByText('Critical tread')).toBeInTheDocument()

    // Add tyre set link
    expect(screen.getByRole('link', { name: /Add tyre set/ })).toHaveAttribute('href', '/vehicles/4/tyres/new')

    // Swap history section
    const swapRegion = screen.getByRole('region', { name: 'Swap history' })
    expect(within(swapRegion).getByText('2026-04-02')).toBeInTheDocument()
    expect(within(swapRegion).getByText('82,000 km')).toBeInTheDocument()
    expect(within(swapRegion).getByRole('button', { name: 'Edit' })).toBeInTheDocument()
    expect(within(swapRegion).getByRole('button', { name: 'Delete' })).toBeInTheDocument()
  })

  it('hides write and delete actions for read-only users', async () => {
    vi.spyOn(globalThis, 'fetch').mockImplementation((input) => {
      const url = typeof input === 'string' ? input : input instanceof Request ? input.url : String(input)
      if (url.endsWith('/tyre-sets')) return Promise.resolve(json({ items: [makeSet({ mounted: true, mounted_axle: 'all' })] }))
      if (url.endsWith('/tyre-swaps')) return Promise.resolve(json({ items: [makeSwap()] }))
      return Promise.resolve(json({}))
    })
    const session = {
      ...testSession,
      user: { ...testSession.user, role: 'member' as const, permissions: ['tyres.view' as Permission] },
    }

    inVehicle(makeVehicle([]), <TyresTab />, session)
    expect(await screen.findByText('Summer 18" Michelin')).toBeInTheDocument()
    expect(screen.queryByRole('link', { name: /Add tyre set/ })).toBeNull()
    expect(screen.queryByRole('button', { name: 'Unmount' })).toBeNull()
    expect(screen.queryByRole('button', { name: 'Mount set' })).toBeNull()
    expect(screen.queryByRole('button', { name: 'Log measurement' })).toBeNull()
    expect(screen.queryByRole('button', { name: 'Log swap' })).toBeNull()
    expect(screen.queryByRole('button', { name: 'Edit' })).toBeNull()
    expect(screen.queryByRole('button', { name: 'Delete' })).toBeNull()
  })

  it('shows the axle of each mounted set and of front or rear swaps, and leaves the replaced set to the server on mount', async () => {
    const sets = [
      makeSet({ id: 1, name: 'CrossClimate III', mounted: true, mounted_axle: 'front' }),
      makeSet({ id: 2, name: 'CrossClimate II', mounted: true, mounted_axle: 'rear' }),
      makeSet({ id: 3, name: 'Winter 17' }),
    ]
    const swaps = [
      makeSwap({ id: 11, mounted_set_id: 1, mounted_set_name: 'CrossClimate III', unmounted_set_id: null, unmounted_set_name: '', axle: 'front', swapped_on: '2026-05-01' }),
      makeSwap({ id: 10, mounted_set_id: 2, mounted_set_name: 'CrossClimate II', unmounted_set_id: null, unmounted_set_name: '', axle: 'all', swapped_on: '2025-04-01' }),
    ]
    vi.spyOn(globalThis, 'fetch').mockImplementation((input) => {
      const url = typeof input === 'string' ? input : input instanceof Request ? input.url : String(input)
      if (url.endsWith('/tyre-sets')) return Promise.resolve(json({ items: sets }))
      if (url.endsWith('/tyre-swaps')) return Promise.resolve(json({ items: swaps }))
      return Promise.resolve(json({ items: [] }))
    })

    inVehicle(makeVehicle(['tyres.write']), <TyresTab />)

    const activeRegion = await screen.findByRole('region', { name: 'Active' })
    const front = within(activeRegion).getAllByRole('listitem').find((li) => li.textContent.includes('CrossClimate III'))
    const rear = within(activeRegion).getAllByRole('listitem').find((li) => li.textContent.includes('CrossClimate II') && !li.textContent.includes('CrossClimate III'))
    if (!front || !rear) throw new Error('Expected both mounted sets')
    expect(within(front).getByText('Mounted · front axle')).toBeInTheDocument()
    expect(within(rear).getByText('Mounted · rear axle')).toBeInTheDocument()

    const history = screen.getByRole('region', { name: 'Swap history' })
    const [frontSwap, allSwap] = within(history).getAllByRole('listitem')
    if (!frontSwap || !allSwap) throw new Error('Expected two swaps')
    expect(within(frontSwap).getByText('Front axle')).toBeInTheDocument()
    expect(within(allSwap).queryByText(/axle/i)).toBeNull()

    const stored = within(activeRegion).getAllByRole('listitem').find((li) => li.textContent.includes('Winter 17'))
    if (!stored) throw new Error('Expected the stored set')
    await userEvent.click(within(stored).getByRole('button', { name: 'Mount set' }))
    const dialog = await screen.findByRole('dialog')
    expect(within(dialog).getByLabelText<HTMLSelectElement>('Mounted set').value).toBe('3')
    expect(within(dialog).getByLabelText<HTMLSelectElement>('Unmounted set').value).toBe('')
    expect(within(dialog).getByText('CrossClimate III (front axle) and CrossClimate II (rear axle) are mounted and will be unmounted.')).toBeInTheDocument()
  })
})

describe('TreadDialog', () => {
  it('renders 4 wheel inputs for cars and submits mm values', async () => {
    const fetchSpy = vi.spyOn(globalThis, 'fetch').mockResolvedValue(json({ measurement: makeTread() }, 201))
    const onClose = vi.fn()
    inVehicle(
      makeVehicle(['tyres.write']),
      <TreadDialog open onClose={onClose} vehicle={makeVehicle(['tyres.write'])} set={makeSet()} />,
    )

    await userEvent.type(screen.getByLabelText('Front left'), '6.5')
    await userEvent.type(screen.getByLabelText('Front right'), '6.4')
    await userEvent.type(screen.getByLabelText('Rear left'), '7.0')
    await userEvent.type(screen.getByLabelText('Rear right'), '7.1')
    expect(screen.queryByLabelText('Front')).toBeNull()
    expect(screen.queryByLabelText('Rear')).toBeNull()

    await userEvent.click(screen.getByRole('button', { name: 'Save' }))

    const post = fetchSpy.mock.calls.find(([, init]) => init?.method === 'POST')
    expect(post?.[0]).toBe('/api/v1/tyre-sets/1/tread')
    expect(JSON.parse(post?.[1]?.body as string)).toMatchObject({
      front_left_mm: 6.5,
      front_right_mm: 6.4,
      rear_left_mm: 7,
      rear_right_mm: 7.1,
      front_mm: null,
      rear_mm: null,
    })
  })

  it('renders 2 wheel inputs for motorcycles', async () => {
    const fetchSpy = vi.spyOn(globalThis, 'fetch').mockResolvedValue(json({ measurement: makeTread({ front_mm: 4.5, rear_mm: 5.2 }) }, 201))
    const moto = makeVehicle(['tyres.write'], { vehicle_type: 'motorcycle' })
    inVehicle(moto, <TreadDialog open onClose={vi.fn()} vehicle={moto} set={makeSet()} />)

    await userEvent.type(screen.getByLabelText('Front'), '4.5')
    await userEvent.type(screen.getByLabelText('Rear'), '5.2')
    expect(screen.queryByLabelText('Front left')).toBeNull()

    await userEvent.click(screen.getByRole('button', { name: 'Save' }))
    const post = fetchSpy.mock.calls.find(([, init]) => init?.method === 'POST')
    expect(JSON.parse(post?.[1]?.body as string)).toMatchObject({
      front_mm: 4.5,
      rear_mm: 5.2,
      front_left_mm: null,
      front_right_mm: null,
      rear_left_mm: null,
      rear_right_mm: null,
    })
  })

  it('converts inches to mm and preserves untouched values without rounding drift', async () => {
    const fetchSpy = vi.spyOn(globalThis, 'fetch').mockResolvedValue(json({ measurement: makeTread() }))
    const inchSession = { ...testSession, user: { ...testSession.user, length_unit: 'in' as const } }
    const v = makeVehicle(['tyres.write'])
    const existing = makeTread({ front_left_mm: 6.5, front_right_mm: 6.4, rear_left_mm: 7.0, rear_right_mm: 7.1 })

    inVehicle(v, <TreadDialog open onClose={vi.fn()} vehicle={v} set={makeSet()} measurement={existing} />, inchSession)

    // 6.5 / 25.4 = 0.2559 -> displayed as "0.26"
    const flInput = screen.getByLabelText<HTMLInputElement>('Front left')
    expect(flInput.value).toBe('0.26')

    // Edit only Front right to 0.20 in (= 5.08 mm); Front left stays untouched at 6.5 mm
    const frInput = screen.getByLabelText('Front right')
    await userEvent.clear(frInput)
    await userEvent.type(frInput, '0.20')

    await userEvent.click(screen.getByRole('button', { name: 'Save' }))

    const put = fetchSpy.mock.calls.find(([, init]) => init?.method === 'PUT')
    expect(put?.[0]).toBe('/api/v1/tyre-tread/20')
    expect(JSON.parse(put?.[1]?.body as string)).toMatchObject({
      front_left_mm: 6.5,
      front_right_mm: 5.08,
      rear_left_mm: 7.0,
      rear_right_mm: 7.1,
    })
  })
})

describe('SwapDialog & TyreSetForm', () => {
  it('prefills odometer on new swap and posts to /tyre-swaps', async () => {
    const fetchSpy = vi.spyOn(globalThis, 'fetch').mockResolvedValue(json({ tyre_swap: makeSwap() }, 201))
    const v = makeVehicle(['tyres.write'], { current_odometer_km: 84500 })
    inVehicle(v, <SwapDialog open onClose={vi.fn()} vehicle={v} sets={[makeSet({ id: 1 })]} initialMountedSetId={1} />)

    expect(screen.getByLabelText<HTMLInputElement>(/Odometer/).value).toBe('84500')
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))

    const post = fetchSpy.mock.calls.find(([, init]) => init?.method === 'POST')
    expect(post?.[0]).toBe('/api/v1/vehicles/4/tyre-swaps')
    expect(JSON.parse(post?.[1]?.body as string)).toMatchObject({
      mounted_set_id: 1,
      unmounted_set_id: null,
      odometer_km: 84500,
    })
  })

  it('disables retired checkbox when editing a mounted set and hides purchase cost without costs.view', () => {
    const session = {
      ...testSession,
      user: { ...testSession.user, role: 'member' as const, permissions: ['tyres.view' as Permission, 'tyres.write' as Permission] },
    }
    const v = makeVehicle(['tyres.write'])
    inVehicle(v, <TyreSetForm vehicle={v} tyreSet={makeSet({ mounted: true, mounted_axle: 'all' })} />, session)

    expect(screen.getByLabelText('Retired')).toBeDisabled()
    expect(screen.getByText('Unmount this tyre set before retiring it.')).toBeInTheDocument()
    expect(screen.queryByLabelText(/Tyres cost/)).toBeNull()
    expect(screen.queryByLabelText(/Wheels \/ rims cost/)).toBeNull()
  })

  it('sends the tyres and the wheels cost', async () => {
    const fetchSpy = vi.spyOn(globalThis, 'fetch').mockResolvedValue(json({ tyre_set: makeSet() }))
    const v = makeVehicle(['tyres.write'])
    inVehicle(v, <TyreSetForm vehicle={v} tyreSet={makeSet()} />)

    expect(screen.getByLabelText<HTMLInputElement>(/Tyres cost/).value).toBe('650')
    await userEvent.type(screen.getByLabelText(/Wheels \/ rims cost/), '480.50')
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))

    const put = fetchSpy.mock.calls.find(([, init]) => init?.method === 'PUT')
    expect(put?.[0]).toBe('/api/v1/tyre-sets/1')
    expect(JSON.parse(put?.[1]?.body as string)).toMatchObject({ purchase_cost_cents: 65000, wheels_cost_cents: 48050 })
  })

  it('takes files for a new set', () => {
    const v = makeVehicle(['tyres.write'])
    inVehicle(v, <TyreSetForm vehicle={v} />)
    expect(screen.getByText('Invoices and photos')).toBeInTheDocument()
  })

  it('links a swap to one of the vehicle\'s service entries', async () => {
    const log: ServiceLog = {
      id: 77, vehicle_id: 4, service_date: '2026-04-02', odometer_km: 82000, odometer_recorded: true, meter_readings: [], notes: '',
      extra_cost_cents: 0, extra_cost_label: '', total_cents: 4000, created_at: 'x', updated_at: 'x',
      items: [{ id: 1, category_id: 9, name: '', brand: '', specification: '', quantity_ml: null, quantity_unit: null, oem_part_number: '', aftermarket_part_number: '', cost_cents: 4000, cost_type: 'parts' }],
    }
    const fetchSpy = vi.spyOn(globalThis, 'fetch').mockImplementation((input, init) => {
      const url = typeof input === 'string' ? input : input instanceof Request ? input.url : String(input)
      if (url.startsWith('/api/v1/service-logs')) return Promise.resolve(json({ items: [log], total: 1 }))
      if (url.startsWith('/api/v1/service-categories')) return Promise.resolve(json({ items: [{ id: 9, builtin_key: null, custom_name: 'Tyre fitting', vehicle_type: null }] }))
      if (init?.method === 'POST') return Promise.resolve(json({ tyre_swap: makeSwap({ service_log_id: 77 }) }, 201))
      return Promise.resolve(json({}))
    })
    const v = makeVehicle(['tyres.write'])
    inVehicle(v, <SwapDialog open onClose={vi.fn()} vehicle={v} sets={[makeSet({ id: 1 })]} initialMountedSetId={1} />)

    const select = screen.getByLabelText('Service entry')
    expect(screen.getByText('Fitting cost and invoice live in the service entry.')).toBeInTheDocument()
    await screen.findByRole('option', { name: '2026-04-02 · Tyre fitting' })
    await userEvent.selectOptions(select, '77')
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))

    const post = fetchSpy.mock.calls.find(([, init]) => init?.method === 'POST')
    expect(post?.[0]).toBe('/api/v1/vehicles/4/tyre-swaps')
    expect(JSON.parse(post?.[1]?.body as string)).toMatchObject({ mounted_set_id: 1, service_log_id: 77 })
  })

  it('hides the service entry without service_logs.view and leaves the link out', async () => {
    const fetchSpy = vi.spyOn(globalThis, 'fetch').mockResolvedValue(json({ tyre_swap: makeSwap() }))
    const session = {
      ...testSession,
      user: { ...testSession.user, role: 'member' as const, permissions: ['tyres.view' as Permission, 'tyres.write' as Permission] },
    }
    const v = makeVehicle(['tyres.write'])
    inVehicle(v, <SwapDialog open onClose={vi.fn()} vehicle={v} sets={[makeSet({ id: 1 })]} swap={makeSwap()} />, session)

    expect(screen.queryByLabelText('Service entry')).toBeNull()
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))
    const put = fetchSpy.mock.calls.find(([, init]) => init?.method === 'PUT')
    expect(JSON.parse(put?.[1]?.body as string)).not.toHaveProperty('service_log_id')
    expect(fetchSpy.mock.calls.some(([url]) => typeof url === 'string' && url.startsWith('/api/v1/service-logs'))).toBe(false)
  })

  it('says the mounted set gets unmounted when a different set is mounted with no unmounted set', async () => {
    vi.spyOn(globalThis, 'fetch').mockImplementation((input) => {
      const url = typeof input === 'string' ? input : input instanceof Request ? input.url : String(input)
      if (url.endsWith('/tyre-swaps')) return Promise.resolve(json({ items: [makeSwap({ mounted_set_id: 2, mounted_set_name: 'Winter 17', unmounted_set_id: null, swapped_on: '2025-11-01' })] }))
      return Promise.resolve(json({ items: [] }))
    })
    const sets = [makeSet({ id: 1 }), makeSet({ id: 2, name: 'Winter 17', mounted: true, mounted_axle: 'all' })]
    const v = makeVehicle(['tyres.write'])
    inVehicle(v, <SwapDialog open onClose={vi.fn()} vehicle={v} sets={sets} initialMountedSetId={1} />)

    const hint = 'Winter 17 is mounted and will be unmounted.'
    expect(screen.getByText(hint)).toBeInTheDocument()
    await userEvent.selectOptions(screen.getByLabelText('Unmounted set'), '2')
    expect(screen.queryByText(hint)).toBeNull()
  })

  it('shows no unmount hint when the mounted set is chosen as unmounted or a swap is edited', () => {
    vi.spyOn(globalThis, 'fetch').mockResolvedValue(json({ items: [] }))
    const sets = [makeSet({ id: 1 }), makeSet({ id: 2, name: 'Winter 17', mounted: true, mounted_axle: 'all' })]
    const v = makeVehicle(['tyres.write'])
    const { unmount } = inVehicle(v, <SwapDialog open onClose={vi.fn()} vehicle={v} sets={sets} initialMountedSetId={1} initialUnmountedSetId={2} />)
    expect(screen.queryByText(/is mounted and will be unmounted/)).toBeNull()
    unmount()

    inVehicle(v, <SwapDialog open onClose={vi.fn()} vehicle={v} sets={sets} swap={makeSwap({ mounted_set_id: 1, unmounted_set_id: null })} />)
    expect(screen.queryByText(/is mounted and will be unmounted/)).toBeNull()
  })

  it('sends the chosen axle', async () => {
    const fetchSpy = vi.spyOn(globalThis, 'fetch').mockResolvedValue(json({ tyre_swap: makeSwap({ axle: 'rear' }) }, 201))
    const v = makeVehicle(['tyres.write'])
    inVehicle(v, <SwapDialog open onClose={vi.fn()} vehicle={v} sets={[makeSet({ id: 1 })]} initialMountedSetId={1} />)

    const select = screen.getByLabelText<HTMLSelectElement>('Axle')
    expect(select.value).toBe('all')
    expect(within(select).getAllByRole('option').map((o) => o.textContent)).toEqual(['Both axles', 'Front axle', 'Rear axle'])
    await userEvent.selectOptions(select, 'rear')
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))

    const post = fetchSpy.mock.calls.find(([, init]) => init?.method === 'POST')
    expect(JSON.parse(post?.[1]?.body as string)).toMatchObject({ mounted_set_id: 1, unmounted_set_id: null, axle: 'rear' })
  })

  it('keeps the stored axle when a swap is edited', async () => {
    const fetchSpy = vi.spyOn(globalThis, 'fetch').mockResolvedValue(json({ tyre_swap: makeSwap({ axle: 'front' }) }))
    const v = makeVehicle(['tyres.write'])
    inVehicle(v, <SwapDialog open onClose={vi.fn()} vehicle={v} sets={[makeSet({ id: 1 })]} swap={makeSwap({ axle: 'front' })} />)

    expect(screen.getByLabelText<HTMLSelectElement>('Axle').value).toBe('front')
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))
    const put = fetchSpy.mock.calls.find(([, init]) => init?.method === 'PUT')
    expect(JSON.parse(put?.[1]?.body as string)).toMatchObject({ axle: 'front' })
  })

  it('starts an unmount on the axle the set is mounted on', () => {
    vi.spyOn(globalThis, 'fetch').mockResolvedValue(json({ items: [] }))
    const sets = [makeSet({ id: 1, mounted: true, mounted_axle: 'rear' }), makeSet({ id: 2, name: 'Winter 17', mounted: true, mounted_axle: 'all' })]
    const v = makeVehicle(['tyres.write'])
    const { unmount } = inVehicle(v, <SwapDialog open onClose={vi.fn()} vehicle={v} sets={sets} initialMountedSetId={null} initialUnmountedSetId={1} />)
    expect(screen.getByLabelText<HTMLSelectElement>('Axle').value).toBe('rear')
    unmount()

    inVehicle(v, <SwapDialog open onClose={vi.fn()} vehicle={v} sets={sets} initialMountedSetId={null} initialUnmountedSetId={2} />)
    expect(screen.getByLabelText<HTMLSelectElement>('Axle').value).toBe('all')
  })

  it('names the set on the chosen axle, or both sets of a mixed setup, as replaced', async () => {
    vi.spyOn(globalThis, 'fetch').mockResolvedValue(json({ items: [] }))
    const sets = [
      makeSet({ id: 1, name: 'CrossClimate III' }),
      makeSet({ id: 2, name: 'CrossClimate II', mounted: true, mounted_axle: 'rear' }),
      makeSet({ id: 3, name: 'Winter 17', mounted: true, mounted_axle: 'front' }),
    ]
    const v = makeVehicle(['tyres.write'])
    inVehicle(v, <SwapDialog open onClose={vi.fn()} vehicle={v} sets={sets} initialMountedSetId={1} />)

    expect(screen.getByText('Winter 17 (front axle) and CrossClimate II (rear axle) are mounted and will be unmounted.')).toBeInTheDocument()
    await userEvent.selectOptions(screen.getByLabelText('Axle'), 'front')
    expect(screen.getByText('Winter 17 is mounted and will be unmounted.')).toBeInTheDocument()
    await userEvent.selectOptions(screen.getByLabelText('Axle'), 'rear')
    expect(screen.getByText('CrossClimate II is mounted and will be unmounted.')).toBeInTheDocument()
    // Mounting the rear set on both axles only displaces the front set.
    await userEvent.selectOptions(screen.getByLabelText('Mounted set'), '2')
    await userEvent.selectOptions(screen.getByLabelText('Axle'), 'all')
    expect(screen.getByText('Winter 17 is mounted and will be unmounted.')).toBeInTheDocument()
  })

  it('shows no replaced set when the chosen axle is free', async () => {
    vi.spyOn(globalThis, 'fetch').mockResolvedValue(json({ items: [] }))
    const sets = [makeSet({ id: 1 }), makeSet({ id: 2, name: 'CrossClimate II', mounted: true, mounted_axle: 'rear' })]
    const v = makeVehicle(['tyres.write'])
    inVehicle(v, <SwapDialog open onClose={vi.fn()} vehicle={v} sets={sets} initialMountedSetId={1} />)

    await userEvent.selectOptions(screen.getByLabelText('Axle'), 'front')
    expect(screen.queryByText(/is mounted and will be unmounted/)).toBeNull()
  })
})

describe('TyreSetDetailPage', () => {
  it('shows the tyres, wheels and total cost, the files and the swap\'s service entry', async () => {
    const set = makeSet({
      purchase_cost_cents: 65000, wheels_cost_cents: 48000, total_cents: 113000,
      attachments: [{ id: 5, original_name: 'invoice.pdf', mime_type: 'application/pdf', size_bytes: 1200, caption: '', url: '/api/v1/attachments/5', created_at: 'x' }],
    })
    vi.spyOn(globalThis, 'fetch').mockImplementation((input) => {
      const url = typeof input === 'string' ? input : input instanceof Request ? input.url : String(input)
      if (url.endsWith('/tyre-sets/1')) return Promise.resolve(json({ tyre_set: set }))
      if (url.endsWith('/tread')) return Promise.resolve(json({ items: [] }))
      if (url.endsWith('/tyre-swaps')) return Promise.resolve(json({ items: [makeSwap({ service_log_id: 77 })] }))
      if (url.endsWith('/tyre-sets')) return Promise.resolve(json({ items: [set] }))
      return Promise.resolve(json({}))
    })
    const v = makeVehicle(['tyres.write'])
    renderWithApp(
      <MemoryRouter initialEntries={['/vehicles/4/tyres/1']}>
        <Routes>
          <Route element={<Outlet context={v} />}>
            <Route path="/vehicles/:vehicleId/tyres/:setId" element={<TyreSetDetailPage />} />
          </Route>
        </Routes>
      </MemoryRouter>,
    )

    expect(await screen.findByText('Tyres cost')).toBeInTheDocument()
    expect(screen.getByText('650.00', { exact: false })).toBeInTheDocument()
    expect(screen.getByText('Wheels / rims cost')).toBeInTheDocument()
    expect(screen.getByText('480.00', { exact: false })).toBeInTheDocument()
    expect(screen.getByText('1,130.00', { exact: false })).toBeInTheDocument()
    expect(screen.getByText('Invoices and photos')).toBeInTheDocument()
    expect(screen.getAllByText('invoice.pdf').length).toBeGreaterThan(0)
    expect(await screen.findByRole('link', { name: 'Service entry' })).toHaveAttribute('href', '/service/77')
  })

  it('shows the storage location of a stored set and "Mounted" for a mounted one', async () => {
    const render = async (set: TyreSet) => {
      vi.spyOn(globalThis, 'fetch').mockImplementation((input) => {
        const url = typeof input === 'string' ? input : input instanceof Request ? input.url : String(input)
        if (url.endsWith('/tyre-sets/1')) return Promise.resolve(json({ tyre_set: set }))
        if (url.endsWith('/tyre-sets')) return Promise.resolve(json({ items: [set] }))
        return Promise.resolve(json({ items: [] }))
      })
      const v = makeVehicle(['tyres.write'])
      const r = renderWithApp(
        <MemoryRouter initialEntries={['/vehicles/4/tyres/1']}>
          <Routes>
            <Route element={<Outlet context={v} />}>
              <Route path="/vehicles/:vehicleId/tyres/:setId" element={<TyreSetDetailPage />} />
            </Route>
          </Routes>
        </MemoryRouter>,
      )
      const row = (await screen.findByText('Storage location')).parentElement as HTMLElement
      return { r, value: within(row).getByRole('definition').textContent }
    }

    const stored = await render(makeSet({ mounted: false, storage_location: 'Garage rack' }))
    expect(stored.value).toBe('Garage rack')
    stored.r.unmount()
    vi.restoreAllMocks()

    const mounted = await render(makeSet({ mounted: true, mounted_axle: 'all', storage_location: 'Garage rack' }))
    expect(mounted.value).toBe('Mounted')
    expect(screen.queryByText('Garage rack')).toBeNull()
    mounted.r.unmount()
    vi.restoreAllMocks()

    const rear = await render(makeSet({ mounted: true, mounted_axle: 'rear', storage_location: 'Garage rack' }))
    expect(rear.value).toBe('Mounted · rear axle')
  })
})

function makeSpare(overrides: Partial<TyreSpareWheel> = {}): TyreSpareWheel {
  return {
    id: 3,
    vehicle_id: 4,
    kind: 'full_size',
    brand: 'Michelin',
    model: 'Primacy 4',
    size: '205/55 R16',
    dot: '2024',
    tread_mm: 7.2,
    wheel_type: 'steel',
    wheel_size: '6.5Jx16 ET42',
    location: 'trunk',
    pressure_bar: 2.5,
    max_speed_kmh: null,
    purchase_date: '2024-05-01',
    purchase_cost_cents: 9000,
    last_checked_on: '2026-10-01',
    notes: 'Jack under the floor',
    created_at: 'x',
    updated_at: 'x',
    ...overrides,
  }
}

function mockTab(spare: TyreSpareWheel | null, sets: TyreSet[] = []) {
  return vi.spyOn(globalThis, 'fetch').mockImplementation((input) => {
    const url = typeof input === 'string' ? input : input instanceof Request ? input.url : String(input)
    if (url.endsWith('/tyre-sets')) return Promise.resolve(json({ items: sets }))
    if (url.endsWith('/tyre-swaps')) return Promise.resolve(json({ items: [] }))
    if (url.endsWith('/spare-wheel')) return Promise.resolve(json({ spare_wheel: spare }))
    return Promise.resolve(json({}))
  })
}

describe('Spare wheel', () => {
  it('says none is recorded and offers to record one', async () => {
    mockTab(null)
    inVehicle(makeVehicle(['tyres.write', 'tyres.delete']), <TyresTab />)
    const region = await screen.findByRole('region', { name: 'Spare wheel' })
    expect(await within(region).findByText('No spare wheel recorded.')).toBeInTheDocument()
    expect(within(region).getByRole('link', { name: /Record spare wheel/ })).toHaveAttribute('href', '/vehicles/4/tyres/spare')
  })

  it('offers no record link without tyres.write', async () => {
    mockTab(null)
    const session = {
      ...testSession,
      user: { ...testSession.user, role: 'member' as const, permissions: ['tyres.view' as Permission] },
    }
    inVehicle(makeVehicle([]), <TyresTab />, session)
    expect(await screen.findByText('No spare wheel recorded.')).toBeInTheDocument()
    expect(screen.queryByRole('link', { name: /Record spare wheel/ })).toBeNull()
  })

  it('shows a full-size spare with DOT age and the pressure in psi, with edit and delete', async () => {
    mockTab(makeSpare(), [makeSet()])
    const psi = { ...testSession, user: { ...testSession.user, pressure_unit: 'psi' as const } }
    inVehicle(makeVehicle(['tyres.write', 'tyres.delete']), <TyresTab />, psi)
    const region = await screen.findByRole('region', { name: 'Spare wheel' })
    expect(await within(region).findByText('Full-size spare')).toBeInTheDocument()
    expect(within(region).getByText('Michelin Primacy 4')).toBeInTheDocument()
    expect(within(region).getByText('205/55 R16')).toBeInTheDocument()
    expect(within(region).getByText(/^DOT 2024 \(/)).toBeInTheDocument()
    expect(within(region).getByText('Tread depth: 7.2 mm')).toBeInTheDocument()
    expect(within(region).getByText('Wheel: Steel wheel 6.5Jx16 ET42')).toBeInTheDocument()
    expect(within(region).getByText('Location: Trunk well')).toBeInTheDocument()
    expect(within(region).getByText('Pressure: 36.3 psi')).toBeInTheDocument()
    expect(within(region).getByText(/Purchase cost: €90\.00/)).toBeInTheDocument()
    expect(within(region).getByText('Last checked: 2026-10-01')).toBeInTheDocument()
    expect(within(region).getByText('Jack under the floor')).toBeInTheDocument()
    expect(within(region).queryByText(/Max\./)).toBeNull()
    expect(within(region).getByRole('link', { name: 'Edit spare wheel' })).toHaveAttribute('href', '/vehicles/4/tyres/spare')

    await userEvent.click(within(region).getByRole('button', { name: 'Delete' }))
    const dialog = await screen.findByRole('dialog')
    expect(within(dialog).getByText('Delete the spare wheel?')).toBeInTheDocument()
  })

  it('shows the speed limit of a space-saver in mph for a vehicle in miles', async () => {
    mockTab(makeSpare({ kind: 'space_saver', max_speed_kmh: 80 }))
    inVehicle(makeVehicle([], { odometer_unit: 'mi' }), <TyresTab />)
    const region = await screen.findByRole('region', { name: 'Spare wheel' })
    expect(await within(region).findByText('Space-saver spare')).toBeInTheDocument()
    expect(within(region).getByText('Max. 50 mph')).toBeInTheDocument()
  })

  it('shows "no spare wheel" with what is still recorded', async () => {
    mockTab(makeSpare({
      kind: 'none', brand: '', model: '', size: '', dot: '', tread_mm: null, wheel_type: null, wheel_size: '', location: null, pressure_bar: null,
      purchase_cost_cents: 2500, last_checked_on: '2026-09-01',
    }))
    inVehicle(makeVehicle([]), <TyresTab />)
    const region = await screen.findByRole('region', { name: 'Spare wheel' })
    expect(await within(region).findByText('No spare wheel — repair kit or run-flat tyres')).toBeInTheDocument()
    expect(within(region).getByText('Last checked: 2026-09-01')).toBeInTheDocument()
    expect(within(region).queryByText(/Pressure/)).toBeNull()
  })

  it('hides the tyre fields for kind none and the max speed unless it is a space-saver', async () => {
    const v = makeVehicle(['tyres.write'])
    inVehicle(v, <SpareWheelForm vehicle={v} />)
    const kind = screen.getByLabelText<HTMLSelectElement>(/^Type/)
    expect(kind.value).toBe('full_size')
    expect(screen.getByLabelText(/^Brand/)).toBeInTheDocument()
    expect(screen.queryByLabelText(/^Max speed/)).toBeNull()

    await userEvent.selectOptions(kind, 'space_saver')
    expect(screen.getByLabelText(/^Max speed/)).toBeInTheDocument()
    expect(screen.getByText('Space-savers are usually limited to 80 km/h.')).toBeInTheDocument()

    await userEvent.selectOptions(kind, 'none')
    expect(screen.queryByLabelText(/^Brand/)).toBeNull()
    expect(screen.queryByLabelText(/^Pressure/)).toBeNull()
    expect(screen.queryByLabelText(/^Max speed/)).toBeNull()
    expect(screen.getByLabelText(/^Last checked/)).toBeInTheDocument()
    expect(screen.getByLabelText(/^Purchase cost/)).toBeInTheDocument()
  })

  it('sends metric values and keeps untouched converted values unchanged', async () => {
    const fetchSpy = vi.spyOn(globalThis, 'fetch').mockResolvedValue(json({ spare_wheel: makeSpare() }))
    const session = { ...testSession, user: { ...testSession.user, pressure_unit: 'psi' as const, length_unit: 'in' as const } }
    const v = makeVehicle(['tyres.write'], { odometer_unit: 'mi' })
    inVehicle(v, <SpareWheelForm vehicle={v} spareWheel={makeSpare({ kind: 'space_saver', max_speed_kmh: 80 })} />, session)

    expect(screen.getByLabelText<HTMLInputElement>(/^Max speed/).value).toBe('50')
    expect(screen.getByLabelText<HTMLInputElement>(/^Tread depth/).value).toBe('0.28')
    const pressure = screen.getByLabelText<HTMLInputElement>(/^Pressure/)
    expect(pressure.value).toBe('36.3')
    await userEvent.clear(pressure)
    await userEvent.type(pressure, '60')
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))

    const put = fetchSpy.mock.calls.find(([, init]) => init?.method === 'PUT')
    expect(put?.[0]).toBe('/api/v1/vehicles/4/spare-wheel')
    expect(JSON.parse(put?.[1]?.body as string)).toEqual({
      kind: 'space_saver',
      brand: 'Michelin',
      model: 'Primacy 4',
      size: '205/55 R16',
      dot: '2024',
      tread_mm: 7.2,
      wheel_type: 'steel',
      wheel_size: '6.5Jx16 ET42',
      location: 'trunk',
      pressure_bar: 4.1369,
      max_speed_kmh: 80,
      purchase_date: '2024-05-01',
      last_checked_on: '2026-10-01',
      purchase_cost_cents: 9000,
      notes: 'Jack under the floor',
    })
  })

  it('sends the tyre fields empty for kind none', async () => {
    const fetchSpy = vi.spyOn(globalThis, 'fetch').mockResolvedValue(json({ spare_wheel: makeSpare({ kind: 'none' }) }))
    const v = makeVehicle(['tyres.write'])
    inVehicle(v, <SpareWheelForm vehicle={v} spareWheel={makeSpare()} />)
    await userEvent.selectOptions(screen.getByLabelText(/^Type/), 'none')
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))

    const put = fetchSpy.mock.calls.find(([, init]) => init?.method === 'PUT')
    expect(JSON.parse(put?.[1]?.body as string)).toMatchObject({
      kind: 'none', brand: '', model: '', size: '', dot: '', tread_mm: null, wheel_type: null, wheel_size: '', location: null,
      pressure_bar: null, max_speed_kmh: null, purchase_date: '2024-05-01', purchase_cost_cents: 9000, last_checked_on: '2026-10-01',
    })
  })
})
