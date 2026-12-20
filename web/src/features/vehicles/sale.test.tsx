import { afterEach, describe, expect, it, vi } from 'vitest'
import { screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter, Outlet, Route, Routes } from 'react-router'
import type { HandoverDocument, Permission, Vehicle } from '../../lib/types'
import type { Session } from '../../app/session'
import { vehiclePermissions } from '../../lib/permissions'
import { renderWithApp, testSession } from '../../test/render'
import { MarkSoldDialog } from './MarkSoldDialog'
import { HandoverDialog } from './HandoverDialog'
import { VehicleOverview } from './VehicleOverview'

function makeVehicle(overrides: Partial<Vehicle> = {}): Vehicle {
  return {
    id: 4, vehicle_type: 'car', make: 'Volkswagen', model: 'Golf', chassis_code: '', model_year: 2012, engine_code: '',
    vin: null, license_plate: null, hsn: null, tsn: null, displacement_cc: null, power_kw: null, power_w: null, fuel_type: null,
    current_odometer_km: 16093, odometer_unit: 'mi', has_odometer: true, hour_meters: [], displacement_unit: null, power_unit: null,
    avatar_url: null, archived: false, reminder_counts: { due_soon: 0, overdue: 0 }, created_at: 'x', updated_at: 'x',
    permissions: vehiclePermissions, sale: null,
    ...overrides,
  }
}

/** A signed-in member (not an administrator) holding only these garage-wide permissions. */
function member(permissions: Permission[]): Session {
  return { ...testSession, user: { ...testSession.user, role: 'member', permissions } }
}

const withoutCosts = member([...vehiclePermissions, 'notes.view', 'service_logs.view', 'repairs.view'])

function json(body: unknown, status = 200) {
  return new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } })
}

const urlOf = (input: RequestInfo | URL) => (typeof input === 'string' ? input : input instanceof URL ? input.href : input.url)

/** Answers PUT /sale with handler and everything else with an empty list. */
function mockSale(handler: (body: Record<string, unknown>) => Response) {
  return vi.spyOn(globalThis, 'fetch').mockImplementation((input, init) => {
    if (urlOf(input).endsWith('/vehicles/4/sale') && init?.method === 'PUT') {
      return Promise.resolve(handler(JSON.parse(init.body as string) as Record<string, unknown>))
    }
    return Promise.resolve(json({ items: [] }))
  })
}

const salePuts = (spy: ReturnType<typeof mockSale>) =>
  spy.mock.calls.filter(([input, init]) => urlOf(input).endsWith('/sale') && init?.method === 'PUT').map(([, init]) => JSON.parse(init?.body as string) as Record<string, unknown>)

afterEach(() => { vi.restoreAllMocks() })

describe('MarkSoldDialog', () => {
  it('sends the odometer in km for a vehicle in miles and the price in cents', async () => {
    const spy = mockSale(() => json({ vehicle: makeVehicle({ archived: true }) }))
    const onHandover = vi.fn()
    renderWithApp(<MarkSoldDialog open onClose={() => undefined} vehicle={makeVehicle()} onHandover={onHandover} />)
    const odometer = screen.getByLabelText('Odometer at sale')
    // Prefilled with the current reading in the vehicle's unit.
    expect(odometer).toHaveValue('10000')
    await userEvent.clear(odometer)
    await userEvent.type(odometer, '12000')
    await userEvent.type(screen.getByLabelText(/Sale price/), '6500')
    await userEvent.click(screen.getByRole('button', { name: 'Mark as sold' }))
    expect(await screen.findByText('Sold. Download the handover package for the buyer?')).toBeInTheDocument()
    const [body] = salePuts(spy)
    expect(body).toMatchObject({ odometer_km: 19312, price_cents: 650000, confirm_large_jump: false })
    expect(body?.sold_on).toMatch(/^\d{4}-\d{2}-\d{2}$/)
    await userEvent.click(screen.getByRole('button', { name: 'Handover package' }))
    expect(onHandover).toHaveBeenCalled()
  })

  it('keeps an untouched odometer and hides the price without costs.view', async () => {
    const spy = mockSale(() => json({ vehicle: makeVehicle({ archived: true }) }))
    renderWithApp(<MarkSoldDialog open onClose={() => undefined} vehicle={makeVehicle()} />, withoutCosts)
    expect(screen.queryByLabelText(/Sale price/)).toBeNull()
    await userEvent.click(screen.getByRole('button', { name: 'Mark as sold' }))
    expect(await screen.findByText('The vehicle is now in the archive.')).toBeInTheDocument()
    const [body] = salePuts(spy)
    expect(body?.odometer_km).toBe(16093)
    expect(body).not.toHaveProperty('price_cents')
  })

  it('asks before a large jump and resends with the confirmation', async () => {
    const spy = mockSale((body) => (body.confirm_large_jump
      ? json({ vehicle: makeVehicle({ archived: true }) })
      : json({ error: { code: 'odometer.large_jump_requires_confirmation' } }, 409)))
    renderWithApp(<MarkSoldDialog open onClose={() => undefined} vehicle={makeVehicle()} />)
    const odometer = screen.getByLabelText('Odometer at sale')
    await userEvent.clear(odometer)
    await userEvent.type(odometer, '90000')
    await userEvent.click(screen.getByRole('button', { name: 'Mark as sold' }))
    expect(await screen.findByText('Large jump')).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Confirm' }))
    expect(await screen.findByText('The vehicle is now in the archive.')).toBeInTheDocument()
    expect(salePuts(spy).map((b) => b.confirm_large_jump)).toEqual([false, true])
  })

  it('shows a field error from the server and corrects an existing sale', async () => {
    mockSale(() => json({ error: { code: 'validation.failed', fields: { odometer_km: 'vehicle.sale_odometer_below_current' } } }, 422))
    const sold = makeVehicle({ archived: true, sale: { sold_on: '2026-12-18', odometer_km: 16093, price_cents: 650000 } })
    renderWithApp(<MarkSoldDialog open onClose={() => undefined} vehicle={sold} />)
    expect(screen.getByRole('heading', { name: 'Correct sale' })).toBeInTheDocument()
    expect(screen.getByLabelText(/Sale price/)).toHaveValue('6500')
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))
    expect(await screen.findByText("The odometer at sale can't be lower than the current odometer.")).toBeInTheDocument()
  })
})

const docs: HandoverDocument[] = [
  { kind: 'library', id: 3, section: 'library', entry_title: 'Workshop manual', entry_date: null, file_name: 'manual.pdf', mime_type: 'application/pdf', size_bytes: 3 * 1024 * 1024 },
  { kind: 'attachment', id: 2, section: 'repairs', entry_title: 'Clutch', entry_date: '2026-03-01', file_name: 'clutch.jpg', mime_type: 'image/jpeg', size_bytes: 512 * 1024 },
  { kind: 'attachment', id: 1, section: 'service_logs', entry_title: 'Oil change', entry_date: '2026-05-02', file_name: 'invoice.pdf', mime_type: 'application/pdf', size_bytes: 512 * 1024 },
]

function mockDocuments(documents: HandoverDocument[]) {
  return vi.spyOn(globalThis, 'fetch').mockImplementation((input) => {
    if (urlOf(input).endsWith('/vehicles/4/handover/documents')) return Promise.resolve(json({ documents }))
    return Promise.resolve(json({ items: [] }))
  })
}

describe('HandoverDialog', () => {
  it('groups documents by section, selects them and links the package', async () => {
    mockDocuments(docs)
    renderWithApp(<HandoverDialog open onClose={() => undefined} vehicle={makeVehicle()} />)
    const groups = await screen.findAllByRole('region')
    expect(groups.map((g) => g.getAttribute('aria-label'))).toEqual(['Service', 'Repairs', 'Library'])
    expect(within(groups[0] as HTMLElement).getByText('2026-05-02 · Oil change')).toBeInTheDocument()
    expect(within(groups[2] as HTMLElement).getByText('Workshop manual')).toBeInTheDocument()
    const link = screen.getByRole('link', { name: 'Download package' })
    expect(link.getAttribute('href')).toBe('/api/v1/vehicles/4/handover?include_costs=true&include_notes=true&include_photo=false')
    expect(screen.getByText(/No documents selected/)).toBeInTheDocument()
    // No avatar: no photo option.
    expect(screen.queryByLabelText('Vehicle photo')).toBeNull()

    await userEvent.click(screen.getByRole('button', { name: 'Select all' }))
    expect(screen.getByText('3 documents selected, 4 MB')).toBeInTheDocument()
    expect(link.getAttribute('href')).toBe('/api/v1/vehicles/4/handover?include_costs=true&include_notes=true&include_photo=false&attachment_ids=2%2C1&library_document_ids=3')

    await userEvent.click(screen.getByRole('button', { name: 'Select none' }))
    await userEvent.click(screen.getByRole('checkbox', { name: 'Repairs' }))
    await userEvent.click(screen.getByLabelText('Include costs'))
    expect(screen.getByText('1 document selected, 512 KB')).toBeInTheDocument()
    expect(link.getAttribute('href')).toBe('/api/v1/vehicles/4/handover?include_costs=false&include_notes=true&include_photo=false&attachment_ids=2')
  })

  it('says what the package holds when there are no documents', async () => {
    mockDocuments([])
    renderWithApp(<HandoverDialog open onClose={() => undefined} vehicle={makeVehicle({ avatar_url: '/api/v1/vehicles/4/avatar' })} />)
    expect(await screen.findByText(/This vehicle has no documents/)).toBeInTheDocument()
    expect(screen.getByLabelText('Vehicle photo')).toBeChecked()
    expect(screen.getByRole('link', { name: 'Download package' }).getAttribute('href')).toContain('include_photo=true')
  })
})

function renderOverview(v: Vehicle, session: Session) {
  vi.spyOn(globalThis, 'fetch').mockImplementation(() => Promise.resolve(json({ items: [] })))
  return renderWithApp(
    <MemoryRouter>
      <Routes>
        <Route element={<Outlet context={v} />}>
          <Route path="*" element={<VehicleOverview />} />
        </Route>
      </Routes>
    </MemoryRouter>,
    session,
  )
}

describe('VehicleOverview sale', () => {
  const sold = makeVehicle({ archived: true, sale: { sold_on: '2026-12-18', odometer_km: 16093, price_cents: 650000 } })

  it('shows the sale and offers correcting, restoring and the handover package', () => {
    renderOverview(sold, member([...vehiclePermissions, 'costs.view']))
    expect(screen.getByText('Sold on 2026-12-18 at 10,000 mi for €6,500.00')).toBeInTheDocument()
    expect(screen.getByText(/clears its sale details/)).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Correct sale' })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Restore' })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Handover package' })).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Mark as sold' })).toBeNull()
  })

  it('leaves out what the sale lacks and hides actions without permission', () => {
    renderOverview(makeVehicle({ archived: true, sale: { sold_on: '2026-12-18', odometer_km: 16093, price_cents: null }, permissions: ['history.export'] }), member([]))
    expect(screen.getByText('Sold on 2026-12-18 at 10,000 mi')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Correct sale' })).toBeNull()
    expect(screen.queryByRole('button', { name: 'Restore' })).toBeNull()
    expect(screen.getByRole('button', { name: 'Handover package' })).toBeInTheDocument()
  })

  it('offers marking an active vehicle as sold to editors', () => {
    renderOverview(makeVehicle({ permissions: ['vehicles.edit'] }), member([]))
    expect(screen.getByRole('button', { name: 'Mark as sold' })).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Handover package' })).toBeNull()
  })
})
