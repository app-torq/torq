import { afterEach, describe, expect, it, vi } from 'vitest'
import { screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter, Outlet, Route, Routes } from 'react-router'
import type { ReactNode } from 'react'
import type { ConditionFinding, ConditionMeasurements, ConditionReport, ConditionReportSummary, Permission, Vehicle } from '../../lib/types'
import { renderWithApp, testSession } from '../../test/render'
import { visibleTabs } from '../vehicles/tabs'
import { RepairOriginLine } from '../repairs/RepairDetailPage'
import { ComparePage } from './ComparePage'
import { ConditionPage } from './ConditionPage'
import { FindingItem } from './FindingItem'
import { ReportFormDialog } from './ReportFormDialog'

function makeVehicle(permissions: Permission[], overrides: Partial<Vehicle> = {}): Vehicle {
  return {
    id: 4, vehicle_type: 'car', make: 'Volkswagen', model: 'Golf', chassis_code: '', model_year: 2021, engine_code: '',
    vin: null, license_plate: null, hsn: null, tsn: null, displacement_cc: null, power_kw: null, power_w: null, fuel_type: null,
    current_odometer_km: 11000, odometer_unit: 'km', has_odometer: true, hour_meters: [], displacement_unit: null, power_unit: null,
    avatar_url: null, archived: false, reminder_counts: { due_soon: 0, overdue: 0 }, created_at: 'x', updated_at: 'x', permissions,
    ...overrides,
  }
}

const measurements: ConditionMeasurements = {
  tread_front_left_mm: 6.5, tread_front_right_mm: null, tread_rear_left_mm: null, tread_rear_right_mm: null, tread_front_mm: null,
  tread_rear_mm: null, pad_front_mm: null, pad_rear_mm: null, disc_front_mm: null, disc_rear_mm: null,
}

function summary(overrides: Partial<ConditionReportSummary> = {}): ConditionReportSummary {
  return {
    id: 1, vehicle_id: 4, report_date: '2026-11-01', odometer_km: 10500, title: '', notes: '', measurements,
    ratings: { good: 0, fair: 0, poor: 0, not_checked: 6 }, findings: 0, open_findings: 0, created_at: 'x', updated_at: 'x',
    areas: [], ...overrides,
  }
}

function makeFinding(overrides: Partial<ConditionFinding> = {}): ConditionFinding {
  return {
    id: 7, area: 'underbody_rust', description: 'Rust at rear wheel arch, left', fixed: false, repair_id: null, repair: null,
    attachments: [], created_at: 'x', updated_at: 'x', ...overrides,
  }
}

function json(body: unknown, status = 200) {
  return new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } })
}

const inches = { ...testSession, user: { ...testSession.user, length_unit: 'in' as const } }

function inVehicle(v: Vehicle, ui: ReactNode, session = testSession, entry = '/') {
  return renderWithApp(
    <MemoryRouter initialEntries={[entry]}>
      <Routes>
        <Route element={<Outlet context={v} />}>
          <Route path="*" element={ui} />
        </Route>
      </Routes>
    </MemoryRouter>,
    session,
  )
}

function sent(fetchSpy: { mock: { calls: unknown[][] } }, method: string): [string, Record<string, unknown>] {
  const call = (fetchSpy.mock.calls as [string, RequestInit | undefined][]).find(([, init]) => init?.method === method)
  if (!call) throw new Error(`no ${method} request`)
  return [call[0], JSON.parse(call[1]?.body as string) as Record<string, unknown>]
}

afterEach(() => { vi.restoreAllMocks() })

describe('ConditionPage', () => {
  it('lists reports with date, odometer, title, rating counts and open findings', async () => {
    vi.spyOn(globalThis, 'fetch').mockImplementation((input) => {
      const url = typeof input === 'string' ? input : input instanceof Request ? input.url : String(input)
      if (url.endsWith('/vehicles/4/condition-reports')) {
        return Promise.resolve(json({
          condition_reports: [
            summary({ id: 2, report_date: '2026-12-01', odometer_km: 11000, title: 'Before winter', ratings: { good: 3, fair: 2, poor: 1, not_checked: 0 }, findings: 3, open_findings: 2 }),
            summary(),
          ],
        }))
      }
      if (url.endsWith('/vehicles/4/damage-marks')) {
        return Promise.resolve(json({ items: [{ id: 1, fixed: false }, { id: 2, fixed: false }, { id: 3, fixed: true }] }))
      }
      return Promise.resolve(json({}))
    })
    inVehicle(makeVehicle(['condition_reports.write']), <ConditionPage />)

    const list = await screen.findByRole('list', { name: 'Condition reports' })
    const [newest, older] = within(list).getAllByRole('listitem')
    if (!newest || !older) throw new Error('expected two reports')
    expect(within(newest).getByText('2026-12-01')).toBeInTheDocument()
    expect(within(newest).getByText('11,000 km')).toBeInTheDocument()
    expect(within(newest).getByText('Before winter')).toBeInTheDocument()
    expect(within(newest).getByText('3 good')).toBeInTheDocument()
    expect(within(newest).getByText('2 fair')).toBeInTheDocument()
    expect(within(newest).getByText('1 poor')).toBeInTheDocument()
    expect(within(newest).getByText('2 open findings')).toBeInTheDocument()
    expect(within(newest).getByRole('link')).toHaveAttribute('href', '/vehicles/4/condition/2')
    expect(within(older).getByText('Nothing checked yet')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'New report' })).toBeInTheDocument()
    const map = screen.getByRole('link', { name: /Damage map/ })
    expect(map).toHaveAttribute('href', '/vehicles/4/condition/damage-map')
    expect(await within(map).findByText('2 open marks')).toBeInTheDocument()
  })

  it('shows the empty state without a create button for readers', async () => {
    vi.spyOn(globalThis, 'fetch').mockImplementation(() => Promise.resolve(json({ condition_reports: [] })))
    inVehicle(makeVehicle([]), <ConditionPage />)
    expect(await screen.findByText('No condition reports yet.')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'New report' })).toBeNull()
  })
})

describe('ReportFormDialog', () => {
  it('sends all six areas and the current odometer on create', async () => {
    const fetchSpy = vi.spyOn(globalThis, 'fetch').mockResolvedValue(json({ condition_report: { id: 5 } }, 201))
    const v = makeVehicle(['condition_reports.write'])
    inVehicle(v, <ReportFormDialog open onClose={() => undefined} vehicle={v} />)

    expect(screen.getByLabelText(/^Odometer/)).toHaveValue('11000')
    await userEvent.click(within(screen.getByRole('radiogroup', { name: 'Rating of Underbody and rust' })).getByRole('radio', { name: 'Poor' }))
    await userEvent.type(screen.getByLabelText('Note on Underbody and rust'), 'Rust at the sills')
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))

    await vi.waitFor(() => { expect(fetchSpy.mock.calls.some(([, init]) => init?.method === 'POST')).toBe(true) })
    const [url, body] = sent(fetchSpy, 'POST')
    expect(url).toBe('/api/v1/vehicles/4/condition-reports')
    expect(body.odometer_km).toBe(11000)
    expect(body.measurements).toBeUndefined()
    const areas = body.areas as { area: string; rating: string; note: string }[]
    expect(areas.map((a) => a.area)).toEqual(['body_paint', 'interior', 'underbody_rust', 'leaks', 'tyres', 'brakes'])
    expect(areas[2]).toEqual({ area: 'underbody_rust', rating: 'poor', note: 'Rust at the sills' })
    expect(areas[0]?.rating).toBe('not_checked')
  })

  it('sends the stored measurements back on edit', async () => {
    const fetchSpy = vi.spyOn(globalThis, 'fetch').mockResolvedValue(json({ condition_report: { id: 5 } }))
    const v = makeVehicle(['condition_reports.write'])
    const report: ConditionReport = {
      ...summary({ id: 5, odometer_km: 10500 }),
      areas: (['body_paint', 'interior', 'underbody_rust', 'leaks', 'tyres', 'brakes'] as const).map((a, i) => ({
        id: i + 1, area: a, rating: a === 'tyres' ? 'fair' : 'good', note: '', attachments: [], findings: [],
      })),
    }
    inVehicle(v, <ReportFormDialog open onClose={() => undefined} vehicle={v} report={report} />)
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))

    await vi.waitFor(() => { expect(fetchSpy.mock.calls.some(([, init]) => init?.method === 'PUT')).toBe(true) })
    const [url, body] = sent(fetchSpy, 'PUT')
    expect(url).toBe('/api/v1/condition-reports/5')
    expect(body.measurements).toEqual(measurements)
    expect(body.odometer_km).toBe(10500)
    expect((body.areas as { rating: string }[]).map((a) => a.rating)).toEqual(['good', 'good', 'good', 'good', 'fair', 'good'])
  })
})

describe('ReportFormDialog measurements', () => {
  const noMeasurements: ConditionMeasurements = { ...measurements, tread_front_left_mm: null }

  function fullReport(m: ConditionMeasurements): ConditionReport {
    return {
      ...summary({ id: 5, measurements: m }),
      areas: (['body_paint', 'interior', 'underbody_rust', 'leaks', 'tyres', 'brakes'] as const).map((a, i) => ({
        id: i + 1, area: a, rating: 'not_checked', note: '', attachments: [], findings: [],
      })),
    }
  }

  it('sends only the given values in mm on create, typed in inches', async () => {
    const fetchSpy = vi.spyOn(globalThis, 'fetch').mockResolvedValue(json({ condition_report: { id: 5 } }, 201))
    const v = makeVehicle(['condition_reports.write'])
    inVehicle(v, <ReportFormDialog open onClose={() => undefined} vehicle={v} />, inches)

    await userEvent.type(screen.getByLabelText('Tread depth, Front left'), '0.25')
    await userEvent.type(screen.getByLabelText('Disc thickness, Rear'), '0.866')
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))

    await vi.waitFor(() => { expect(fetchSpy.mock.calls.some(([, init]) => init?.method === 'POST')).toBe(true) })
    expect(sent(fetchSpy, 'POST')[1].measurements).toEqual({ tread_front_left_mm: 6.35, disc_rear_mm: 21.9964 })
  })

  it('keeps untouched values unchanged on edit and converts the edited one', async () => {
    const fetchSpy = vi.spyOn(globalThis, 'fetch').mockResolvedValue(json({ condition_report: { id: 5 } }))
    const v = makeVehicle(['condition_reports.write'])
    const stored = { ...noMeasurements, tread_front_left_mm: 6.5, tread_front_mm: 3.3, pad_front_mm: 9.8 }
    inVehicle(v, <ReportFormDialog open onClose={() => undefined} vehicle={v} report={fullReport(stored)} />, inches)

    expect(screen.getByLabelText('Tread depth, Front left')).toHaveValue('0.26')
    const pad = screen.getByLabelText('Pad thickness, Front')
    expect(pad).toHaveValue('0.386')
    await userEvent.clear(pad)
    await userEvent.type(pad, '0.3')
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))

    await vi.waitFor(() => { expect(fetchSpy.mock.calls.some(([, init]) => init?.method === 'PUT')).toBe(true) })
    // The motorcycle value isn't offered for a car and stays as stored.
    expect(sent(fetchSpy, 'PUT')[1].measurements).toEqual({ ...stored, pad_front_mm: 7.62 })
  })

  it('offers front and rear tread for motorcycles', () => {
    vi.spyOn(globalThis, 'fetch').mockResolvedValue(json({}))
    const v = makeVehicle(['condition_reports.write'], { vehicle_type: 'motorcycle' })
    inVehicle(v, <ReportFormDialog open onClose={() => undefined} vehicle={v} />)
    expect(screen.getByLabelText('Tread depth, Front')).toBeInTheDocument()
    expect(screen.getByLabelText('Tread depth, Rear')).toBeInTheDocument()
    expect(screen.queryByLabelText('Tread depth, Front left')).toBeNull()
  })

  it('shows the server range error under the field', async () => {
    vi.spyOn(globalThis, 'fetch').mockResolvedValue(json({ error: { code: 'validation.failed', fields: { 'measurements.disc_front_mm': 'validation.range' } } }, 400))
    const v = makeVehicle(['condition_reports.write'])
    inVehicle(v, <ReportFormDialog open onClose={() => undefined} vehicle={v} />)
    await userEvent.type(screen.getByLabelText('Disc thickness, Front'), '120')
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))
    expect(await screen.findByText('Out of the allowed range.')).toBeInTheDocument()
  })
})

describe('WearChart and Compare on the Condition tab', () => {
  function withReports(list: ConditionReportSummary[]) {
    vi.spyOn(globalThis, 'fetch').mockImplementation(() => Promise.resolve(json({ condition_reports: list })))
    inVehicle(makeVehicle(['condition_reports.write']), <ConditionPage />)
  }

  it('asks for a second measured report and offers no comparison with one report', async () => {
    withReports([summary()])
    expect(await screen.findByText('Measure in at least two reports to see wear over time.')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Compare' })).toBeNull()
  })

  it('charts a series measured in two reports and offers Compare', async () => {
    withReports([summary({ id: 2, report_date: '2026-12-01', measurements: { ...measurements, tread_front_left_mm: 5 } }), summary()])
    expect(await screen.findByRole('group', { name: 'Tread depth over time' })).toBeInTheDocument()
    expect(within(screen.getByRole('list', { name: 'Legend of Tread depth over time' })).getByText('Front left')).toBeInTheDocument()
    expect(screen.queryByText('Measure in at least two reports to see wear over time.')).toBeNull()
    expect(screen.getByRole('button', { name: 'Compare' })).toBeInTheDocument()
  })
})

describe('ComparePage', () => {
  it('shows the older report first, rating changes, new findings and the distance', async () => {
    const area = (a: ConditionReport['areas'][number]['area'], rating: ConditionReport['areas'][number]['rating'], findings: ConditionFinding[] = []) => ({
      id: Math.random(), area: a, rating, note: '', attachments: [], findings,
    })
    const older: ConditionReport = {
      ...summary({ id: 1, report_date: '2026-03-01', odometer_km: 10000 }),
      areas: [area('body_paint', 'good', [makeFinding({ id: 1, description: 'Scratch' })])],
    }
    const newer: ConditionReport = {
      ...summary({ id: 2, report_date: '2026-11-01', odometer_km: 12500, measurements: { ...measurements, tread_front_left_mm: 4 } }),
      areas: [area('body_paint', 'poor', [makeFinding({ id: 2, description: 'scratch', fixed: true }), makeFinding({ id: 3, description: 'Dent' })])],
    }
    vi.spyOn(globalThis, 'fetch').mockImplementation((input) => {
      const url = typeof input === 'string' ? input : input instanceof Request ? input.url : String(input)
      return Promise.resolve(json({ condition_report: url.endsWith('/condition-reports/1') ? older : newer }))
    })
    inVehicle(makeVehicle([]), <ComparePage />, testSession, '/vehicles/4/condition/compare?a=2&b=1')

    const region = await screen.findByRole('region', { name: 'Body and paint' })
    const [left, right] = within(region).getAllByRole('group')
    if (!left || !right) throw new Error('expected two sides')
    expect(left).toHaveAccessibleName('Older · 2026-03-01')
    expect(right).toHaveAccessibleName('Newer · 2026-11-01')
    expect(screen.getByText('Worse')).toBeInTheDocument()
    expect(within(left).queryByText('New')).toBeNull()
    expect(within(right).getAllByText('New')).toHaveLength(1)
    expect(within(right).getByText('Dent').parentElement).toHaveTextContent('New')
    expect(screen.getByText('Distance driven: 2,500 km')).toBeInTheDocument()
    const row = screen.getByRole('row', { name: /Tread depth, Front left/ })
    expect(row).toHaveTextContent('6.5 mm')
    expect(row).toHaveTextContent('4 mm')
    expect(row).toHaveTextContent('−2.5 mm')
  })
})

describe('FindingItem', () => {
  function renderFinding(perms: Permission[], finding = makeFinding()) {
    const v = makeVehicle(perms)
    return inVehicle(v, <ul><FindingItem vehicle={v} reportId={5} finding={finding} /></ul>)
  }

  it('hides Create repair project without repairs.write', () => {
    vi.spyOn(globalThis, 'fetch').mockResolvedValue(json({}))
    renderFinding(['condition_reports.write'])
    expect(screen.getByText('Rust at rear wheel arch, left')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Create repair project' })).toBeNull()
  })

  it('creates a repair project with repairs.write', async () => {
    const fetchSpy = vi.spyOn(globalThis, 'fetch').mockResolvedValue(json({ repair: { id: 12 }, finding: makeFinding({ repair_id: 12 }) }, 201))
    renderFinding(['condition_reports.write', 'repairs.write'])
    await userEvent.click(screen.getByRole('button', { name: 'Create repair project' }))
    await vi.waitFor(() => { expect(fetchSpy.mock.calls.some(([, init]) => init?.method === 'POST')).toBe(true) })
    expect(sent(fetchSpy, 'POST')[0]).toBe('/api/v1/condition-findings/7/repair')
  })

  it('links a linked project with its status and groups photos before and after', () => {
    vi.spyOn(globalThis, 'fetch').mockResolvedValue(json({}))
    const photo = (id: number, phase: 'before' | 'after') => ({
      id, original_name: `p${String(id)}.jpg`, mime_type: 'image/jpeg', size_bytes: 1000, caption: '', url: `/api/v1/attachments/${String(id)}`, phase, created_at: 'x',
    })
    renderFinding(['condition_reports.write', 'repairs.write'], makeFinding({
      repair_id: 12, repair: { id: 12, title: 'Fix rust', status: 'in_progress' }, attachments: [photo(1, 'before'), photo(2, 'after')],
    }))
    expect(screen.getByRole('link', { name: /Fix rust/ })).toHaveAttribute('href', '/repairs/12')
    expect(screen.getByText('In progress')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Create repair project' })).toBeNull()
    expect(within(screen.getByRole('region', { name: 'Before' })).getByAltText('p1.jpg')).toBeInTheDocument()
    expect(within(screen.getByRole('region', { name: 'After' })).getByAltText('p2.jpg')).toBeInTheDocument()
  })
})

describe('RepairOriginLine', () => {
  it('links a project to the condition report it came from', () => {
    renderWithApp(
      <MemoryRouter>
        <RepairOriginLine origin={{ kind: 'condition_finding', condition_report_id: 5, report_date: '2026-11-01', area: 'underbody_rust' }} vehicleId={4} />
      </MemoryRouter>,
    )
    expect(screen.getByRole('link', { name: 'From condition report of 2026-11-01 · Underbody and rust' })).toHaveAttribute('href', '/vehicles/4/condition/5')
  })

  it('links a project to the inspections of its vehicle', () => {
    renderWithApp(
      <MemoryRouter>
        <RepairOriginLine origin={{ kind: 'inspection_defect', inspection_id: 3, inspection_date: '2026-10-01', inspection_type_name: 'MOT' }} vehicleId={4} />
      </MemoryRouter>,
    )
    expect(screen.getByRole('link', { name: 'From inspection MOT of 2026-10-01' })).toHaveAttribute('href', '/vehicles/4/inspections')
  })
})

describe('vehicle tabs', () => {
  it('shows the Condition tab with condition_reports.view', () => {
    const names = (perms: Permission[]) => visibleTabs(makeVehicle([]), (p) => perms.includes(p)).map((t) => t.to)
    expect(names(['repairs.view', 'condition_reports.view'])).toEqual(['', 'specs', 'repairs', 'condition'])
    expect(names(['repairs.view'])).toEqual(['', 'specs', 'repairs'])
  })
})
