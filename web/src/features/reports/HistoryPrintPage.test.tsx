import { afterEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, screen, waitFor } from '@testing-library/react'
import { MemoryRouter, Route, Routes } from 'react-router'
import { renderWithApp, testSession } from '../../test/render'
import type { Session } from '../../app/session'
import type { VehicleHistory } from '../../lib/types'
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

function respond(handler: (url: string, init?: RequestInit) => unknown) {
  return vi.spyOn(globalThis, 'fetch').mockImplementation((input, init) => {
    const body = handler(urlOf(input), init)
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
    expect(link.getAttribute('href')).toBe('/api/v1/vehicles/7/history?include_costs=false&include_notes=true&format=pdf')
    // Without email set up there is nothing to send.
    expect(screen.queryByRole('button', { name: 'Send by email' })).toBeNull()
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
    expect(JSON.parse(call?.[1]?.body as string)).toEqual({ include_costs: true, include_notes: false })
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
    expect(screen.getByText(/Engine Oil & Filter: Every 10,000 km or 12 months, whichever comes first — with filter/)).toBeInTheDocument()
    expect(screen.getByText('Tire sizes: 120/70 ZR17 / 180/55 ZR17')).toBeInTheDocument()
    expect(screen.getByText('Spark plugs: NGK LMAR8A-9 · 2 plugs')).toBeInTheDocument()
    expect(screen.getByText('Sag: 35 mm / —')).toBeInTheDocument()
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
})
