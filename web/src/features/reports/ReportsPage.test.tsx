import { afterEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, screen, waitFor, within } from '@testing-library/react'
import { MemoryRouter } from 'react-router'
import { vehiclePermissions } from '../../lib/permissions'
import type { CostReport, HourMeterReading, OdometerReading, Vehicle } from '../../lib/types'
import { renderWithApp } from '../../test/render'
import { ReportsPage } from './ReportsPage'

const golf: Vehicle = {
  id: 4, vehicle_type: 'car', make: 'Volkswagen', model: 'Golf', chassis_code: '', model_year: null, engine_code: '',
  vin: null, license_plate: null, hsn: null, tsn: null, displacement_cc: null, power_kw: null, power_w: null, fuel_type: null,
  current_odometer_km: 120000, odometer_unit: 'km', has_odometer: true, hour_meters: [], displacement_unit: null, power_unit: null,
  avatar_url: null, archived: false, reminder_counts: { due_soon: 0, overdue: 0 }, created_at: 'x', updated_at: 'x', permissions: vehiclePermissions,
}
const vehicles: Vehicle[] = [golf]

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

afterEach(() => {
  vi.restoreAllMocks()
  localStorage.clear()
})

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
    expect(screen.queryByText('Fuel')).not.toBeInTheDocument()
  })

  it('shows a fuel line when the report has fuel_cents', async () => {
    const withFuel: CostReport = { ...report, total_cents: 112345, by_source: { ...report.by_source, fuel_cents: 12345 } }
    vi.spyOn(globalThis, 'fetch').mockImplementation((input) => {
      const url = typeof input === 'string' ? input : input instanceof URL ? input.href : input.url
      const body = url.includes('/vehicles') ? { items: vehicles, total: 1 } : withFuel
      return Promise.resolve(new Response(JSON.stringify(body), { status: 200, headers: { 'Content-Type': 'application/json' } }))
    })
    renderWithApp(<MemoryRouter><ReportsPage /></MemoryRouter>)
    expect(await screen.findByText('Fuel')).toBeInTheDocument()
    expect(screen.getAllByText(/123\.45/).length).toBeGreaterThan(0)
  })
})

const year = new Date().getFullYear()

function odometer(id: number, date: string, km: number, deleted?: string): OdometerReading {
  return { id, reading_date: date, odometer_km: km, source: 'quick_update', ...(deleted ? { deleted_at: deleted } : {}) }
}

function hours(id: number, date: string, h: number): HourMeterReading {
  return { id, reading_date: date, hours: h, source: 'quick_update', created_at: `${date}T10:00:00Z` }
}

/** Routes the page's requests: vehicles, odometer readings, hour meter readings and the cost report. */
function mockApi(opts: { vehicles?: Vehicle[]; odometer?: OdometerReading[]; hours?: HourMeterReading[] } = {}) {
  const json = (body: unknown) => Promise.resolve(new Response(JSON.stringify(body), { status: 200, headers: { 'Content-Type': 'application/json' } }))
  return vi.spyOn(globalThis, 'fetch').mockImplementation((input) => {
    const url = typeof input === 'string' ? input : input instanceof URL ? input.href : input.url
    if (url.includes('/odometer-readings')) { const items = opts.odometer ?? []; return json({ items, total: items.length }) }
    if (url.includes('/hour-meters/')) { const items = opts.hours ?? []; return json({ items, total: items.length }) }
    if (url.includes('/vehicles')) { const items = opts.vehicles ?? vehicles; return json({ items, total: items.length }) }
    return json(report)
  })
}

const readings = [
  odometer(1, `${year}-01-10`, 100000),
  odometer(2, `${year}-03-10`, 101000),
  odometer(3, `${year}-02-10`, 999999, `${year}-02-11T00:00:00Z`),
]

const liveRegion = () => document.querySelector('[aria-live="polite"]')

describe('ReportsPage reading charts', () => {
  it('draws the distance chart with a legend and no hours chart without hour meters', async () => {
    mockApi({ odometer: readings })
    renderWithApp(<MemoryRouter><ReportsPage /></MemoryRouter>)
    const chart = await screen.findByRole('group', { name: 'Distance chart' })
    expect(within(screen.getByRole('list', { name: 'Legend' })).getByText('Volkswagen Golf')).toBeInTheDocument()
    expect(screen.queryByRole('group', { name: 'Operating hours chart' })).not.toBeInTheDocument()
    // The deleted reading is left out: two markers.
    expect(chart.querySelectorAll('g[data-series="Volkswagen Golf"] circle')).toHaveLength(2)
    // 1,000 km from 10 January to 10 March: about 500 km a month.
    fireEvent.click(screen.getByLabelText('Trend line'))
    expect(screen.getByText(/^≈ \d{3} km\/month$/)).toBeInTheDocument()
  })

  it('draws an hours chart for a vehicle with an hour meter', async () => {
    const withMeter: Vehicle[] = [{ ...golf, hour_meters: [{ id: 7, name: 'Engine', current_hours: 120 }] }]
    mockApi({ vehicles: withMeter, odometer: readings, hours: [hours(1, `${year}-01-10`, 100), hours(2, `${year}-02-10`, 120.5)] })
    renderWithApp(<MemoryRouter><ReportsPage /></MemoryRouter>)
    const chart = await screen.findByRole('group', { name: 'Operating hours chart' })
    expect(chart.querySelectorAll('circle')).toHaveLength(2)
  })

  it('hints that readings are missing when a list hits the limit', async () => {
    const many = Array.from({ length: 500 }, (_, i) => odometer(i + 1, `${year}-01-${String((i % 28) + 1).padStart(2, '0')}`, 100000 + i))
    mockApi({ odometer: many })
    renderWithApp(<MemoryRouter><ReportsPage /></MemoryRouter>)
    expect(await screen.findByText(/more readings in this period than can be shown/)).toBeInTheDocument()
  })

  it('shows miles for a vehicle tracked in miles and announces the reading on arrow keys', async () => {
    const miles: Vehicle[] = [{ ...golf, odometer_unit: 'mi' }]
    mockApi({ vehicles: miles, odometer: [odometer(1, `${year}-01-10`, 16093.44), odometer(2, `${year}-03-10`, 17702.784)] })
    renderWithApp(<MemoryRouter><ReportsPage /></MemoryRouter>)
    await screen.findByRole('option', { name: 'Volkswagen Golf' })
    fireEvent.change(screen.getByLabelText('Vehicle'), { target: { value: '4' } })
    const chart = await screen.findByRole('group', { name: 'Distance chart' })
    expect(within(chart).getByText('mi')).toBeInTheDocument()
    fireEvent.keyDown(chart, { key: 'ArrowRight' })
    expect(liveRegion()).toHaveTextContent(`Volkswagen Golf, ${year}-01-10: 10,000 mi, 0 mi since the start of the period`)
    fireEvent.keyDown(chart, { key: 'ArrowRight' })
    expect(liveRegion()).toHaveTextContent(`Volkswagen Golf, ${year}-03-10: 11,000 mi, 1,000 mi since the start of the period`)
  })

  it('switches to bars per period', async () => {
    mockApi({ odometer: readings })
    renderWithApp(<MemoryRouter><ReportsPage /></MemoryRouter>)
    await screen.findByRole('group', { name: 'Distance chart' })
    fireEvent.click(screen.getByRole('button', { name: 'Per period' }))
    const chart = screen.getByRole('group', { name: 'Distance chart' })
    expect(chart.querySelectorAll('rect[data-bar]').length).toBeGreaterThan(0)
    expect(screen.queryByLabelText('Trend line')).not.toBeInTheDocument()
    fireEvent.keyDown(chart, { key: 'Home' })
    expect(liveRegion()).toHaveTextContent(/Volkswagen Golf: \d/)
  })

  it('labels a week bar with its first day', async () => {
    mockApi({ odometer: readings })
    renderWithApp(<MemoryRouter><ReportsPage /></MemoryRouter>)
    await screen.findByRole('group', { name: 'Distance chart' })
    fireEvent.change(screen.getByLabelText('Interval'), { target: { value: 'week' } })
    fireEvent.click(screen.getByRole('button', { name: 'Per period' }))
    const chart = screen.getByRole('group', { name: 'Distance chart' })
    // This year starts on its 1 January, the first bucket's clipped start.
    fireEvent.keyDown(chart, { key: 'Home' })
    expect(liveRegion()).toHaveTextContent(`Week of ${String(year)}-01-01:`)
    fireEvent.keyDown(chart, { key: 'ArrowRight' })
    expect(liveRegion()).toHaveTextContent(/Week of \d{4}-01-\d{2}:/)
  })

  it('places the charts after the cost breakdown', async () => {
    mockApi({ odometer: readings })
    renderWithApp(<MemoryRouter><ReportsPage /></MemoryRouter>)
    const charts = await screen.findByRole('region', { name: 'Distance and operating hours over time' })
    const table = await screen.findByText('By vehicle')
    expect(table.compareDocumentPosition(charts) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
  })

  it('collapses the charts and remembers it', async () => {
    mockApi({ odometer: readings })
    const view = renderWithApp(<MemoryRouter><ReportsPage /></MemoryRouter>)
    await screen.findByRole('group', { name: 'Distance chart' })
    const toggle = screen.getByRole('button', { name: 'Distance and operating hours over time' })
    expect(toggle).toHaveAttribute('aria-expanded', 'true')
    fireEvent.click(toggle)
    expect(toggle).toHaveAttribute('aria-expanded', 'false')
    expect(screen.queryByRole('group', { name: 'Distance chart' })).not.toBeInTheDocument()
    expect(screen.queryByLabelText('Interval')).not.toBeInTheDocument()

    view.unmount()
    renderWithApp(<MemoryRouter><ReportsPage /></MemoryRouter>)
    const again = await screen.findByRole('button', { name: 'Distance and operating hours over time' })
    expect(again).toHaveAttribute('aria-expanded', 'false')
    fireEvent.click(again)
    expect(await screen.findByRole('group', { name: 'Distance chart' })).toBeInTheDocument()
  })

  it('requests no readings while the charts are collapsed', async () => {
    localStorage.setItem('torq.readingCharts.collapsed', '1')
    const fetch = mockApi({ odometer: readings })
    renderWithApp(<MemoryRouter><ReportsPage /></MemoryRouter>)
    expect(await screen.findByRole('button', { name: 'Distance and operating hours over time' })).toHaveAttribute('aria-expanded', 'false')
    await screen.findByText('By vehicle')
    const urls = fetch.mock.calls.map(([input]) => (typeof input === 'string' ? input : input instanceof URL ? input.href : input.url))
    expect(urls.some((u) => u.includes('/odometer-readings'))).toBe(false)
  })

  it('shows an empty chart without readings', async () => {
    mockApi({ odometer: [] })
    renderWithApp(<MemoryRouter><ReportsPage /></MemoryRouter>)
    expect(await screen.findByText('No readings in this period.')).toBeInTheDocument()
  })
})

describe('ReportsPage archived vehicles', () => {
  const corrado: Vehicle = { ...golf, id: 5, model: 'Corrado', archived: true }
  const line = report.by_vehicle?.[0]
  const both: CostReport = { ...report, by_vehicle: line ? [line, { ...line, vehicle_id: 5 }] : [] }

  /** Answers like the API: the archived vehicle is left out with archived=false. */
  function mockGarage() {
    const json = (body: unknown) => Promise.resolve(new Response(JSON.stringify(body), { status: 200, headers: { 'Content-Type': 'application/json' } }))
    const spy = vi.spyOn(globalThis, 'fetch').mockImplementation((input) => {
      const url = requestUrl(input)
      if (url.includes('/odometer-readings')) return json({ items: readings, total: readings.length })
      if (url.includes('/vehicles')) return json({ items: [golf, corrado], total: 2 })
      return json(url.includes('archived=false') ? report : both)
    })
    return () => spy.mock.calls.map(([input]) => requestUrl(input)).filter((u) => u.includes('/reports/costs'))
  }
  const requestUrl = (input: RequestInfo | URL) => (typeof input === 'string' ? input : input instanceof URL ? input.href : input.url)

  it('has no checkbox without archived vehicles', async () => {
    mockApi()
    renderWithApp(<MemoryRouter><ReportsPage /></MemoryRouter>)
    await screen.findByRole('option', { name: 'Volkswagen Golf' })
    expect(screen.queryByRole('checkbox', { name: 'Include archived vehicles' })).not.toBeInTheDocument()
  })

  it('includes and marks archived vehicles by default', async () => {
    const costRequests = mockGarage()
    renderWithApp(<MemoryRouter><ReportsPage /></MemoryRouter>)
    expect(await screen.findByRole('checkbox', { name: 'Include archived vehicles' })).toBeChecked()
    expect(screen.getByRole('option', { name: 'Volkswagen Corrado (archived)' })).toBeInTheDocument()
    expect(screen.getByRole('option', { name: 'Volkswagen Golf' })).toBeInTheDocument()
    const row = await screen.findByRole('row', { name: /Volkswagen Corrado/ })
    expect(within(row).getByText('Archived')).toBeInTheDocument()
    expect(within(screen.getByRole('row', { name: /Volkswagen Golf/ })).queryByText('Archived')).not.toBeInTheDocument()
    expect(within(await screen.findByRole('list', { name: 'Legend' })).getByText('Volkswagen Corrado')).toBeInTheDocument()
    expect(costRequests()).toHaveLength(1)
    expect(costRequests()[0]).not.toContain('archived')
  })

  it('leaves archived vehicles out when unchecked', async () => {
    const costRequests = mockGarage()
    renderWithApp(<MemoryRouter><ReportsPage /></MemoryRouter>)
    const checkbox = await screen.findByRole('checkbox', { name: 'Include archived vehicles' })
    const select = screen.getByLabelText('Vehicle')
    fireEvent.change(select, { target: { value: '5' } })
    expect(select).toHaveValue('5')

    fireEvent.click(checkbox)
    expect(checkbox).not.toBeChecked()
    expect(select).toHaveValue('')
    expect(screen.queryByRole('option', { name: /Corrado/ })).not.toBeInTheDocument()
    expect(await screen.findByRole('row', { name: /Volkswagen Golf/ })).toBeInTheDocument()
    expect(screen.queryByRole('row', { name: /Corrado/ })).not.toBeInTheDocument()
    expect(within(await screen.findByRole('list', { name: 'Legend' })).queryByText('Volkswagen Corrado')).not.toBeInTheDocument()
    expect(costRequests().at(-1)).toContain('archived=false')

    // A single vehicle needs no filter.
    fireEvent.change(select, { target: { value: '4' } })
    await waitFor(() => { expect(costRequests().at(-1)).toContain('vehicle_id=4') })
    expect(costRequests().at(-1)).not.toContain('archived')
  })
})
