import { afterEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, screen, waitFor, within } from '@testing-library/react'
import { MemoryRouter, Route, Routes } from 'react-router'
import { renderWithApp, testSession } from '../../test/render'
import type { Session } from '../../app/session'
import type { Vehicle, VehicleHistory } from '../../lib/types'
import { vehiclePermissions } from '../../lib/permissions'
import { HistoryPrintPage } from './HistoryPrintPage'

const history: VehicleHistory = {
  schema: 'torq.vehicle-history/v1',
  instance: { name: '' },
  vehicle: {
    id: 7, vehicle_type: 'car', make: 'BMW', model: '320d', chassis_code: 'F31', model_year: 2016, engine_code: 'B47', vin: null,
    license_plate: null, current_odometer_km: 215000, hsn: null, tsn: null, displacement_cc: null, power_kw: null, power_w: null,
    fuel_type: null, odometer_unit: 'km', displacement_unit: null, power_unit: null, has_odometer: true, hour_meters: [],
  },
  specs: {}, spec_entries: [], service_logs: [], repairs: [], accessories: [],
}

const urlOf = (input: RequestInfo | URL) => (typeof input === 'string' ? input : input instanceof URL ? input.href : input.url)

const vehicle: Vehicle = {
  ...history.vehicle, avatar_url: null, archived: false, reminder_counts: { due_soon: 0, overdue: 0 }, created_at: 'x', updated_at: 'x',
  permissions: vehiclePermissions,
}

function respond(handler: (url: string, init?: RequestInit) => unknown, avatarUrl: string | null = null) {
  return vi.spyOn(globalThis, 'fetch').mockImplementation((input, init) => {
    const url = urlOf(input)
    const body = url.endsWith('/api/v1/vehicles/7') ? { vehicle: { ...vehicle, avatar_url: avatarUrl } } : handler(url, init)
    return Promise.resolve(new Response(JSON.stringify(body), { status: 200, headers: { 'Content-Type': 'application/json' } }))
  })
}

function renderPage(session: Session = testSession) {
  return renderWithApp(
    <MemoryRouter initialEntries={['/vehicles/7/history/print']}>
      <Routes>
        <Route path="/vehicles/:id/history/print" element={<HistoryPrintPage />} />
      </Routes>
    </MemoryRouter>,
    session,
  )
}

const withEmail = (confirmed: boolean): Session => ({
  user: { ...testSession.user, email: 'marek@example.test', email_confirmed: confirmed },
  instance: { ...testSession.instance, email_available: true },
})

afterEach(() => {
  vi.restoreAllMocks()
})

describe('HistoryPrintPage', () => {
  it('links the PDF download with the chosen options', async () => {
    respond(() => history)
    renderPage()
    expect(await screen.findByRole('heading', { name: 'BMW 320d' })).toBeInTheDocument()
    fireEvent.click(screen.getByLabelText('Include costs'))
    const link = screen.getByRole('link', { name: 'Download PDF' })
    expect(link.getAttribute('href')).toBe('/api/v1/vehicles/7/history?include_costs=false&include_notes=true&include_photo=false&format=pdf')
    expect(screen.queryByLabelText('Vehicle photo')).toBeNull()
    // Without email set up there is nothing to send.
    expect(screen.queryByRole('button', { name: 'Send by email' })).toBeNull()
  })

  it('includes the vehicle photo by default when there is one', async () => {
    const fetchSpy = respond((url) => (url.endsWith('/history/email') ? { result: { ok: true, error: null, detail: '' } } : history), '/api/v1/vehicles/7/avatar?v=1')
    renderPage(withEmail(true))
    expect(await screen.findByRole('img', { name: 'BMW 320d' })).toHaveAttribute('src', '/api/v1/vehicles/7/avatar?v=1')
    const box = screen.getByLabelText('Vehicle photo')
    expect(box).toBeChecked()
    const link = screen.getByRole('link', { name: 'Download PDF' })
    expect(link.getAttribute('href')).toBe('/api/v1/vehicles/7/history?include_costs=true&include_notes=true&include_photo=true&format=pdf')
    expect(screen.getByRole('link', { name: 'Download JSON' }).getAttribute('href')).not.toContain('include_photo')
    const historyCalls = () => fetchSpy.mock.calls.filter(([u]) => urlOf(u).includes('/history?')).length
    const before = historyCalls()
    fireEvent.click(box)
    expect(screen.queryByRole('img', { name: 'BMW 320d' })).toBeNull()
    expect(link.getAttribute('href')).toBe('/api/v1/vehicles/7/history?include_costs=true&include_notes=true&include_photo=false&format=pdf')
    fireEvent.click(screen.getByRole('button', { name: 'Send by email' }))
    await screen.findByText('The PDF is on its way to marek@example.test.')
    const call = fetchSpy.mock.calls.find(([u]) => urlOf(u).endsWith('/history/email'))
    expect(JSON.parse(call?.[1]?.body as string)).toEqual({ include_costs: true, include_notes: true, include_photo: false })
    // The photo is only in the PDF; the preview isn't loaded again.
    expect(historyCalls()).toBe(before)
  })

  it('asks to confirm the address before mailing', async () => {
    respond(() => history)
    renderPage(withEmail(false))
    await screen.findByRole('heading', { name: 'BMW 320d' })
    expect(screen.getByRole('button', { name: 'Send by email' })).toBeDisabled()
    expect(screen.getByText(/confirm your email address first/)).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Email notifications' }).getAttribute('href')).toBe('/settings/notifications')
  })

  it('mails the PDF and reports the result', async () => {
    const fetchSpy = respond((url) => (url.endsWith('/history/email') ? { result: { ok: true, error: null, detail: '' } } : history))
    renderPage(withEmail(true))
    await screen.findByRole('heading', { name: 'BMW 320d' })
    fireEvent.click(screen.getByLabelText('Include notes'))
    fireEvent.click(screen.getByRole('button', { name: 'Send by email' }))
    expect(await screen.findByText('The PDF is on its way to marek@example.test.')).toBeInTheDocument()
    const call = fetchSpy.mock.calls.find(([u]) => urlOf(u).endsWith('/history/email'))
    expect(call?.[1]?.method).toBe('POST')
    expect(JSON.parse(call?.[1]?.body as string)).toEqual({ include_costs: true, include_notes: false, include_photo: false })
  })

  it('shows a send failure', async () => {
    respond((url) => (url.endsWith('/history/email') ? { result: { ok: false, error: 'email.unreachable', detail: 'refused' } } : history))
    renderPage(withEmail(true))
    await screen.findByRole('heading', { name: 'BMW 320d' })
    fireEvent.click(screen.getByRole('button', { name: 'Send by email' }))
    await waitFor(() => { expect(screen.getByText(/can't be reached/)).toBeInTheDocument() })
  })
})

describe('HistoryPrintPage service plan and parts (#28)', () => {
  it('lists the plan, tire sizes and the suspension of a motorcycle', async () => {
    respond(() => ({
      ...history,
      vehicle: { ...history.vehicle, vehicle_type: 'motorcycle', make: 'Yamaha', model: 'MT-07', fuel_type: 'petrol' },
      specs: { tire_size_front: '120/70 ZR17', tire_size_rear: '180/55 ZR17', spark_plug_type: 'NGK LMAR8A-9', spark_plug_count: 2, sag_front_mm: 35 },
      service_plan: [{ category_key: 'engine_oil', category_name: 'Engine Oil & Filter', interval_km: 10000, interval_months: 12, interval_hours: null, note: 'with filter' }],
    }))
    renderPage()
    expect(await screen.findByRole('heading', { name: 'Service plan' })).toBeInTheDocument()
    const table = screen.getByRole('table')
    expect(within(table).getAllByRole('columnheader').map((c) => c.textContent)).toEqual(['Service', 'Interval', 'Note'])
    const rows = within(table).getAllByRole('row').slice(1).map((r) => within(r).getAllByRole('cell').map((c) => c.textContent))
    expect(rows).toEqual([['Engine Oil & Filter', '10,000 km / 12 months', 'with filter']])
    expect(screen.queryByText(/whichever comes first/)).toBeNull()
    const spec = (label: string) => screen.getByText(label, { selector: 'dt' }).nextElementSibling?.textContent
    expect(spec('Tire sizes')).toBe('120/70 ZR17 / 180/55 ZR17')
    expect(spec('Spark plugs')).toBe('NGK LMAR8A-9 · 2 plugs')
    expect(spec('Sag')).toBe('35 mm / —')
  })

  it('leaves out the note column and shows a dash for a plan item without interval', async () => {
    respond(() => ({
      ...history,
      specs: { engine_oil_viscosity: '0W-30', engine_oil_spec: 'BMW LL-04', wheel_lug_torque_nm: 140 },
      spec_entries: [{ label: 'Coolant', value: 'G48: blue' }],
      service_plan: [
        { category_key: 'engine_oil', category_name: 'Engine Oil & Filter', interval_km: null, interval_months: 24, interval_hours: null, note: '' },
        { category_key: '', category_name: 'Wiper blades', interval_km: null, interval_months: null, interval_hours: null, note: '' },
      ],
    }))
    renderPage()
    const table = await screen.findByRole('table')
    expect(within(table).getAllByRole('columnheader').map((c) => c.textContent)).toEqual(['Service', 'Interval'])
    const rows = within(table).getAllByRole('row').slice(1).map((r) => within(r).getAllByRole('cell').map((c) => c.textContent))
    expect(rows).toEqual([['Engine Oil & Filter', '24 months'], ['Wiper blades', '—']])
    const spec = (label: string) => screen.getByText(label, { selector: 'dt' }).nextElementSibling?.textContent
    expect(spec('Engine oil')).toBe('0W-30 · BMW LL-04')
    expect(spec('Coolant')).toBe('G48: blue')
  })

  it('renders repair work log entries and total time when present', async () => {
    respond(() => ({
      ...history,
      repairs: [
        {
          id: 3,
          title: 'Valve cover gasket',
          started_on: '2026-10-01',
          completed_on: '2026-10-03',
          completion_odometer_km: 215000,
          completion_odometer_recorded: true,
          completion_meter_readings: [],
          symptom: 'Oil smell',
          root_cause: 'Hardened gasket',
          special_tools: '',
          fault_codes: [],
          torque_specs: [],
          parts: [],
          total_minutes: 150,
          work_log: [
            { logged_on: '2026-10-01', duration_minutes: 90, note: 'Removed coils and cover' },
            { logged_on: '2026-10-02', duration_minutes: null, note: 'Cleaned mating surface' },
            { logged_on: '2026-10-03', duration_minutes: 60 },
          ],
        },
      ],
    }))
    renderPage()
    expect(await screen.findByText(/Valve cover gasket/)).toBeInTheDocument()
    expect(screen.getByText('Time logged:')).toBeInTheDocument()
    expect(screen.getByText('2 h 30 min')).toBeInTheDocument()
    expect(screen.getByText('Work log:')).toBeInTheDocument()
    expect(screen.getByText(/Removed coils and cover/)).toBeInTheDocument()
    expect(screen.getByText(/Cleaned mating surface/)).toBeInTheDocument()
    expect(screen.getByText(/1 h 30 min/)).toBeInTheDocument()
    expect(screen.getByText('(1 h)')).toBeInTheDocument()
  })

  it('renders tyre sets and tyre swaps when present', async () => {
    respond(() => ({
      ...history,
      tyre_sets: [
        {
          id: 5,
          name: 'Summer 18"',
          season: 'summer',
          brand: 'Michelin',
          model: 'Pilot Sport 5',
          size_front: '225/40 R18',
          size_rear: '255/35 R18',
          dot_front: '1424',
          dot_rear: '1524',
          wheel_details: '8Jx18 ET45',
          storage_location: 'Garage rack',
          purchase_date: '2024-04-01',
          purchase_cost_cents: 68000,
          retired: false,
          mounted: true,
          mounted_axle: 'rear',
          distance_km: 12400,
          latest_tread: {
            measured_on: '2026-09-15',
            min_depth_mm: 5.8,
            front_left_mm: 6.2,
            front_right_mm: 6.1,
            rear_left_mm: 5.8,
            rear_right_mm: 5.9,
            front_mm: null,
            rear_mm: null,
          },
          notes: 'Balanced with black weights',
        },
      ],
      tyre_swaps: [
        {
          id: 9,
          mounted_set_id: 5,
          mounted_set_name: 'Summer 18"',
          unmounted_set_id: 6,
          unmounted_set_name: 'Winter 17"',
          axle: 'rear',
          swapped_on: '2026-04-10',
          odometer_km: 205000,
          meter_readings: [],
          notes: 'Torqued to 120 Nm',
        },
      ],
    }))
    renderPage()
    expect(await screen.findByRole('heading', { name: 'Tyre and wheel sets' })).toBeInTheDocument()
    expect(screen.getByText('Summer 18" · Michelin Pilot Sport 5 · Summer · Mounted · rear axle')).toBeInTheDocument()
    expect(screen.getByText(/680\.00/)).toBeInTheDocument()
    expect(screen.getByText(/225\/40 R18 \/ 255\/35 R18/)).toBeInTheDocument()
    expect(screen.getByText(/DOT 1424 \/ 1524/)).toBeInTheDocument()
    // The set is mounted, so its storage location stays out (#213).
    expect(screen.queryByText(/Garage rack/)).toBeNull()
    expect(screen.getByText(/12,400 km driven/)).toBeInTheDocument()
    expect(screen.getByText(/Latest tread \(2026-09-15\): FL 6\.2 mm · FR 6\.1 mm · RL 5\.8 mm · RR 5\.9 mm/)).toBeInTheDocument()
    expect(screen.getByText('Balanced with black weights')).toBeInTheDocument()
    expect(screen.getByRole('heading', { name: 'Tyre swaps' })).toBeInTheDocument()
    expect(screen.getByText('2026-04-10 · 205,000 km')).toBeInTheDocument()
    expect(screen.getByText('Mounted: Summer 18" · Unmounted: Winter 17" · Rear axle')).toBeInTheDocument()
    expect(screen.getByText('Torqued to 120 Nm')).toBeInTheDocument()
  })
})

describe('HistoryPrintPage spare wheel (#236)', () => {
  afterEach(() => { vi.restoreAllMocks() })

  it('renders the spare wheel with its cost and notes', async () => {
    respond(() => ({
      ...history,
      vehicle: { ...history.vehicle, odometer_unit: 'mi' },
      spare_wheel: {
        kind: 'space_saver', brand: 'Continental', model: 'sContact', size: 'T125/70 R16', dot: '1219', tread_mm: 4,
        wheel_type: 'steel', wheel_size: '4Jx16', location: 'trunk', pressure_bar: 4.2, max_speed_kmh: 80,
        purchase_date: null, purchase_cost_cents: 12000, last_checked_on: '2026-08-01', notes: 'Never used',
      },
    }))
    renderPage()
    expect(await screen.findByRole('heading', { name: 'Spare wheel' })).toBeInTheDocument()
    expect(screen.getByText('Space-saver spare · Continental sContact')).toBeInTheDocument()
    expect(screen.getByText(/120\.00/)).toBeInTheDocument()
    expect(screen.getByText(
      'Size: T125/70 R16 · DOT 1219 · Tread depth: 4 mm · Wheel: Steel wheel 4Jx16 · Location: Trunk well · Pressure: 4.2 bar · Max. 50 mph · Last checked: 2026-08-01',
    )).toBeInTheDocument()
    expect(screen.getByText('Never used')).toBeInTheDocument()
  })

  it('leaves the section out without a spare wheel', async () => {
    respond(() => history)
    renderPage()
    expect(await screen.findByRole('heading', { name: 'BMW 320d' })).toBeInTheDocument()
    expect(screen.queryByRole('heading', { name: 'Spare wheel' })).toBeNull()
  })
})

describe('HistoryPrintPage additional costs (#140)', () => {
  const log = {
    id: 11, service_date: '2026-05-02', odometer_km: 210000, odometer_recorded: true, meter_readings: [], notes: '', total_cents: 13000,
    items: [{ category: 'Engine Oil & Filter', name: 'Oil', brand: 'Liqui Moly', specification: '', quantity_ml: null, quantity_unit: null, oem_part_number: '', aftermarket_part_number: '', axle: null, cost_type: 'parts', cost_cents: 5000 }],
  }

  it('lists the additional costs with their label', async () => {
    respond(() => ({ ...history, service_logs: [{ ...log, extra_cost_cents: 8000, extra_cost_label: 'Disposal fee' }] }))
    renderPage()
    const line = await screen.findByText(/^Disposal fee/)
    expect(line.tagName).toBe('LI')
    expect(line).toHaveTextContent('Disposal fee — €80.00')
    // The item shows its name after the category (#227).
    expect(screen.getByText(/^Engine Oil & Filter – Oil · Liqui Moly/)).toBeInTheDocument()
  })

  it('falls back to "Other costs" and shows the line without items', async () => {
    respond(() => ({ ...history, service_logs: [{ ...log, items: [], extra_cost_cents: 8000, extra_cost_label: '  ' }] }))
    renderPage()
    expect(await screen.findByText(/^Other costs/)).toHaveTextContent('Other costs — €80.00')
  })

  it('shows no line without additional costs', async () => {
    respond(() => ({ ...history, service_logs: [log, { ...log, id: 12, extra_cost_cents: 0, extra_cost_label: 'Nothing' }] }))
    renderPage()
    expect(await screen.findAllByText(/Liqui Moly/)).toHaveLength(2)
    expect(screen.queryByText(/Other costs|Nothing/)).toBeNull()
  })
})
