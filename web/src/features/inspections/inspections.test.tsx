import { afterEach, describe, expect, it, vi } from 'vitest'
import { screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter, Outlet, Route, Routes } from 'react-router'
import type { ReactNode } from 'react'
import type { Inspection, InspectionDefect, InspectionType, Permission, Reminder, Vehicle } from '../../lib/types'
import { renderWithApp } from '../../test/render'
import { visibleTabs } from '../vehicles/tabs'
import { VehicleFormPage } from '../vehicles/VehicleFormPage'
import { ReminderListPage } from '../reminders/ReminderListPage'
import { todayISO } from '../repairs/WorkLogSection'
import { InspectionFormDialog } from './InspectionFormDialog'
import { DefectItem } from './InspectionPage'
import { addMonths, dueState } from './shared'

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
    inspection_tracking: true,
    ...overrides,
  }
}

function makeType(overrides: Partial<InspectionType> = {}): InspectionType {
  return {
    id: 1, vehicle_id: 4, name: 'HU', interval_months: 24, lead_days: 30, latest_inspection_id: null, next_due_date: null,
    created_at: 'x', updated_at: 'x', ...overrides,
  }
}

function makeInspection(defects: InspectionDefect[]): Inspection {
  return {
    id: 7, vehicle_id: 4, inspection_type_id: 1, inspection_type_name: 'HU', inspection_date: '2026-11-02', odometer_km: 10900,
    result: 'passed_with_defects', next_due_date: '2028-11-02', notes: '', defects, attachments: [], created_at: 'x', updated_at: 'x',
  }
}

function json(body: unknown, status = 200) {
  return new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } })
}

function urlOf(input: unknown): string {
  return typeof input === 'string' ? input : input instanceof Request ? input.url : String(input)
}

function inVehicle(v: Vehicle, ui: ReactNode) {
  return renderWithApp(
    <MemoryRouter>
      <Routes>
        <Route element={<Outlet context={v} />}>
          <Route path="*" element={ui} />
        </Route>
      </Routes>
    </MemoryRouter>,
  )
}

afterEach(() => { vi.restoreAllMocks() })

describe('dates', () => {
  it('adds months like the server, clamped to the month end', () => {
    expect(addMonths('2026-11-02', 24)).toBe('2028-11-02')
    expect(addMonths('2025-01-31', 1)).toBe('2025-02-28')
    expect(addMonths('2027-08-31', 6)).toBe('2028-02-29')
    expect(addMonths('nope', 1)).toBeNull()
  })

  it('derives the due state from the next due date and lead days', () => {
    expect(dueState(makeType({ next_due_date: '2026-12-01' }), '2026-12-13')).toBe('overdue')
    expect(dueState(makeType({ next_due_date: '2027-01-10' }), '2026-12-13')).toBe('due_soon')
    expect(dueState(makeType({ next_due_date: '2027-03-10' }), '2026-12-13')).toBe('upcoming')
    expect(dueState(makeType(), '2026-12-13')).toBeNull()
  })
})

describe('vehicle tabs', () => {
  const names = (v: Vehicle, perms: Permission[]) => visibleTabs(v, (p) => perms.includes(p)).map((t) => t.to)

  it('shows the Inspections tab only with inspections on and inspections.view', () => {
    expect(names(makeVehicle([]), ['inspections.view'])).toEqual(['', 'specs', 'inspections'])
    expect(names(makeVehicle([], { inspection_tracking: false }), ['inspections.view'])).toEqual(['', 'specs'])
    expect(names(makeVehicle([]), [])).toEqual(['', 'specs'])
  })
})

describe('Edit vehicle inspections switch', () => {
  function renderForm(v: Vehicle) {
    const fetchSpy = vi.spyOn(globalThis, 'fetch').mockImplementation((input, init) => {
      const url = urlOf(input)
      if (url.endsWith('/vehicles/4') && (init?.method ?? 'GET') === 'GET') return Promise.resolve(json({ vehicle: v }))
      if (url.endsWith('/vehicles/4')) return Promise.resolve(json({ vehicle: v }))
      if (url.endsWith('/vehicles/4/inspection-tracking')) return Promise.resolve(json({ vehicle: { ...v, inspection_tracking: true } }))
      return Promise.resolve(json({ items: [] }))
    })
    renderWithApp(
      <MemoryRouter initialEntries={['/vehicles/4/edit']}>
        <Routes>
          <Route path="/vehicles/:id/edit" element={<VehicleFormPage />} />
          <Route path="/vehicles/:id" element={<p>vehicle page</p>} />
        </Routes>
      </MemoryRouter>,
    )
    return fetchSpy
  }

  it('is disabled and shows the state without inspection_tracking.manage', async () => {
    renderForm(makeVehicle(['vehicles.edit'], { inspection_tracking: true }))
    const box = await screen.findByLabelText('Inspections')
    expect(box).toBeChecked()
    expect(box).toBeDisabled()
    expect(screen.getByText("Your role can't switch inspections for this vehicle.")).toBeInTheDocument()
  })

  it('switches inspections through their endpoint after saving', async () => {
    const fetchSpy = renderForm(makeVehicle(['vehicles.edit', 'inspection_tracking.manage'], { inspection_tracking: false }))
    const box = await screen.findByLabelText('Inspections')
    expect(box).not.toBeChecked()
    expect(box).toBeEnabled()
    await userEvent.click(box)
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))
    await screen.findByText('vehicle page')
    const call = (fetchSpy.mock.calls as [string, RequestInit | undefined][]).find(([u]) => urlOf(u).endsWith('/inspection-tracking'))
    expect(call?.[1]?.method).toBe('PUT')
    expect(JSON.parse(call?.[1]?.body as string)).toEqual({ enabled: true })
  })

  it('leaves inspections alone when the switch is unchanged', async () => {
    const fetchSpy = renderForm(makeVehicle(['vehicles.edit', 'inspection_tracking.manage'], { inspection_tracking: false }))
    await screen.findByLabelText('Inspections')
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))
    await screen.findByText('vehicle page')
    expect(fetchSpy.mock.calls.some(([u]) => urlOf(u).endsWith('/inspection-tracking'))).toBe(false)
  })
})

describe('InspectionFormDialog', () => {
  const types = [makeType(), makeType({ id: 2, name: 'AU', interval_months: 12 })]

  it('prefills the next due date from date and type until it is changed', async () => {
    const fetchSpy = vi.spyOn(globalThis, 'fetch').mockResolvedValue(json({ inspection: makeInspection([]) }, 201))
    const v = makeVehicle(['inspections.write'])
    inVehicle(v, <InspectionFormDialog onClose={() => undefined} vehicle={v} types={types} />)

    const nextDue = screen.getByLabelText(/^Next due/)
    expect(nextDue).toHaveValue(addMonths(todayISO(), 24))

    const date = screen.getByLabelText(/^Date/)
    await userEvent.clear(date)
    await userEvent.type(date, '2025-01-31')
    expect(nextDue).toHaveValue('2027-01-31')

    await userEvent.selectOptions(screen.getByLabelText('Inspection type'), '2')
    expect(nextDue).toHaveValue('2026-01-31')

    await userEvent.clear(nextDue)
    await userEvent.type(nextDue, '2025-02-28')
    await userEvent.selectOptions(screen.getByLabelText('Inspection type'), '1')
    expect(nextDue).toHaveValue('2025-02-28')

    await userEvent.click(screen.getByRole('radio', { name: 'Failed' }))
    await userEvent.click(screen.getByRole('button', { name: 'Add defect' }))
    await userEvent.type(screen.getByLabelText('Defect 1'), 'Brake hose cracked')
    await userEvent.click(screen.getByRole('button', { name: 'Add defect' }))
    await userEvent.type(screen.getByLabelText('Odometer', { exact: false }), '10900')
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))

    await vi.waitFor(() => { expect(fetchSpy).toHaveBeenCalled() })
    const [url, init] = fetchSpy.mock.calls[0] as [string, RequestInit]
    expect(url).toBe('/api/v1/vehicles/4/inspections')
    expect(JSON.parse(init.body as string)).toMatchObject({
      inspection_type_id: 1, inspection_date: '2025-01-31', odometer_km: 10900, result: 'failed', next_due_date: '2025-02-28',
      defects: [{ description: 'Brake hose cracked' }],
    })
  })

  it('shows the server error on the next due date', async () => {
    vi.spyOn(globalThis, 'fetch').mockResolvedValue(json({ error: { code: 'validation.failed', fields: { next_due_date: 'inspections.next_due_before_inspection' } } }, 422))
    const v = makeVehicle(['inspections.write'])
    inVehicle(v, <InspectionFormDialog onClose={() => undefined} vehicle={v} types={types} />)
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))
    expect(await screen.findByText('The next due date cannot be before the inspection date.')).toBeInTheDocument()
  })
})

describe('DefectItem', () => {
  const defect: InspectionDefect = { id: 3, description: 'Left low beam misaligned', repair_id: null, repair: null }

  it('offers a repair project only with repairs.write', () => {
    const v = makeVehicle(['inspections.write'])
    inVehicle(v, <ul><DefectItem vehicle={v} inspection={makeInspection([defect])} defect={defect} /></ul>)
    expect(screen.getByText('Left low beam misaligned')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Create repair project' })).toBeNull()
  })

  it('creates the project and shows the linked one', async () => {
    const linked: InspectionDefect = { ...defect, repair_id: 9, repair: { id: 9, title: 'Left low beam misaligned', status: 'planned' } }
    const fetchSpy = vi.spyOn(globalThis, 'fetch').mockResolvedValue(json({ repair: {}, inspection: makeInspection([linked]) }, 201))
    const v = makeVehicle(['inspections.write', 'repairs.write'])
    const { unmount } = inVehicle(v, <ul><DefectItem vehicle={v} inspection={makeInspection([defect])} defect={defect} /></ul>)
    await userEvent.click(screen.getByRole('button', { name: 'Create repair project' }))
    await vi.waitFor(() => { expect(fetchSpy).toHaveBeenCalled() })
    expect(fetchSpy.mock.calls[0]?.[0]).toBe('/api/v1/inspection-defects/3/repair')

    unmount()
    inVehicle(v, <ul><DefectItem vehicle={v} inspection={makeInspection([linked])} defect={linked} /></ul>)
    const link = screen.getByRole('link', { name: /Left low beam misaligned/ })
    expect(link).toHaveAttribute('href', '/repairs/9')
    expect(within(link).getByText('Planned')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Create repair project' })).toBeNull()
  })
})

describe('inspection reminders', () => {
  const base: Reminder = {
    id: 3, vehicle_id: 4, service_category_id: null, inspection_type_id: null, title: 'Check wipers', interval_km: null, interval_months: 12, interval_days: null,
    lead_km: null, lead_days: 30, start_date: '2026-01-01', start_odometer_km: 0, last_done_unknown: false,
    baseline: { date: '2026-01-01', odometer_km: 0, hours: null, source: 'start' }, next_due_km: null, next_due_date: '2027-01-01',
    remaining_km: null, remaining_days: 19, state: 'due_soon', state_trigger: 'time', paused: false, hour_meter_id: null,
    interval_hours: null, lead_hours: null, start_hours: null, last_done_hours: null, next_due_hours: null, remaining_hours: null,
  }
  const inspection: Reminder = {
    ...base, id: 5, title: 'HU', inspection_type_id: 1, interval_months: null, baseline: { ...base.baseline, source: 'inspection' },
  }

  it('hides done, edit and delete and links to the Inspections tab', async () => {
    const v = makeVehicle(['reminders.write', 'inspections.write'])
    vi.spyOn(globalThis, 'fetch').mockImplementation((input) => {
      const url = urlOf(input)
      if (url.startsWith('/api/v1/reminders')) return Promise.resolve(json({ items: [base, inspection] }))
      if (url.startsWith('/api/v1/vehicles')) return Promise.resolve(json({ items: [v] }))
      return Promise.resolve(json({ items: [] }))
    })
    renderWithApp(<MemoryRouter><ReminderListPage /></MemoryRouter>)

    const items = await screen.findAllByRole('listitem')
    const plain = items.find((li) => within(li).queryByText('Check wipers'))
    const hu = items.find((li) => within(li).queryByText('HU'))
    if (!plain || !hu) throw new Error('expected both reminders')
    expect(within(plain).getByRole('button', { name: 'Mark done' })).toBeInTheDocument()
    expect(within(plain).getByRole('button', { name: 'Edit' })).toBeInTheDocument()

    expect(within(hu).queryByRole('button', { name: 'Mark done' })).toBeNull()
    expect(within(hu).queryByRole('button', { name: 'Edit' })).toBeNull()
    expect(within(hu).queryByRole('button', { name: 'Delete' })).toBeNull()
    expect(within(hu).getByRole('button', { name: 'Pause' })).toBeInTheDocument()
    expect(within(hu).getByRole('link', { name: 'Record inspection' })).toHaveAttribute('href', '/vehicles/4/inspections')
  })
})
