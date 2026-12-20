import { afterEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter, Outlet, Route, Routes } from 'react-router'
import type { ReactNode } from 'react'
import type { ConditionFinding, ConditionFindingRef, DamageMark, Permission, Vehicle } from '../../lib/types'
import { renderWithApp } from '../../test/render'
import { DamageMapPage, relativePosition } from './DamageMapPage'
import { FindingItem } from './FindingItem'

function makeVehicle(permissions: Permission[]): Vehicle {
  return {
    id: 4, vehicle_type: 'car', make: 'Volkswagen', model: 'Golf', chassis_code: '', model_year: 2021, engine_code: '',
    vin: null, license_plate: null, hsn: null, tsn: null, displacement_cc: null, power_kw: null, power_w: null, fuel_type: null,
    current_odometer_km: 11000, odometer_unit: 'km', has_odometer: true, hour_meters: [], displacement_unit: null, power_unit: null,
    avatar_url: null, archived: false, reminder_counts: { due_soon: 0, overdue: 0 }, created_at: 'x', updated_at: 'x', permissions,
  }
}

const writer: Permission[] = ['condition_reports.view', 'condition_reports.write', 'condition_reports.delete']

function findingRef(overrides: Partial<ConditionFindingRef> = {}): ConditionFindingRef {
  return {
    id: 7, report_id: 5, report_date: '2026-12-01', report_title: 'Before winter', area: 'underbody_rust',
    description: 'Rust starting at rear wheel arch, left', fixed: false, repair_log_id: null, ...overrides,
  }
}

function mark(overrides: Partial<DamageMark> = {}): DamageMark {
  return {
    id: 1, vehicle_id: 4, view: 'left', x: 0.8, y: 0.6, kind: 'rust', note: 'Rust bubble, 1 cm', fixed: false,
    finding_id: null, finding: null, attachments: [], created_at: '2026-12-10T10:00:00Z', updated_at: '2026-12-10T10:00:00Z', ...overrides,
  }
}

const sample: DamageMark[] = [
  mark({ id: 3, view: 'top', kind: 'damage', note: 'Dent in the roof', x: 0.5, y: 0.5 }),
  mark({ id: 2, view: 'left', kind: 'leak', note: 'Oil drip', fixed: true }),
  mark({ id: 1 }),
]

function json(body: unknown, status = 200) {
  return new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } })
}

function urlOf(input: unknown): string {
  return typeof input === 'string' ? input : input instanceof Request ? input.url : String(input)
}

/** Answers the map's GETs and echoes writes as a saved mark. */
function mockApi(marks: DamageMark[], findings: ConditionFindingRef[] = [findingRef()]) {
  return vi.spyOn(globalThis, 'fetch').mockImplementation((input, init) => {
    const url = urlOf(input)
    if (init?.method === 'POST' || init?.method === 'PUT') {
      const body = JSON.parse(init.body as string) as Partial<DamageMark>
      return Promise.resolve(json({ damage_mark: mark({ id: 99, ...body }) }, init.method === 'POST' ? 201 : 200))
    }
    if (url.endsWith('/vehicles/4/damage-marks')) return Promise.resolve(json({ items: marks }))
    if (url.endsWith('/vehicles/4/condition-findings')) return Promise.resolve(json({ items: findings }))
    return Promise.resolve(json({}))
  })
}

function sent(fetchSpy: { mock: { calls: unknown[][] } }, method: string): [string, Record<string, unknown>] {
  const call = (fetchSpy.mock.calls as [string, RequestInit | undefined][]).find(([, init]) => init?.method === method)
  if (!call) throw new Error(`no ${method} request`)
  return [call[0], JSON.parse(call[1]?.body as string) as Record<string, unknown>]
}

function onMap(perms: Permission[], entry = '/vehicles/4/condition/damage-map', ui: ReactNode = <DamageMapPage />) {
  return renderWithApp(
    <MemoryRouter initialEntries={[entry]}>
      <Routes>
        <Route element={<Outlet context={makeVehicle(perms)} />}>
          <Route path="*" element={ui} />
        </Route>
      </Routes>
    </MemoryRouter>,
  )
}

function viewRadio(name: RegExp) {
  return within(screen.getByRole('radiogroup', { name: 'View' })).getByRole('radio', { name })
}

function tapFrame(clientX: number, clientY: number) {
  const frame = screen.getByTestId('damage-map-frame')
  vi.spyOn(frame, 'getBoundingClientRect').mockReturnValue({ left: 10, top: 20, width: 400, height: 200, right: 410, bottom: 220, x: 10, y: 20, toJSON: () => ({}) })
  fireEvent.click(frame, { clientX, clientY })
}

afterEach(() => { vi.restoreAllMocks() })

describe('relativePosition', () => {
  it('maps a pointer to 0–1 within the frame and clamps outside it', () => {
    const rect = { left: 10, top: 20, width: 400, height: 200 }
    expect(relativePosition({ clientX: 110, clientY: 70 }, rect)).toEqual({ x: 0.25, y: 0.25 })
    expect(relativePosition({ clientX: 0, clientY: 500 }, rect)).toEqual({ x: 0, y: 1 })
  })
})

describe('DamageMapPage', () => {
  it('shows open counts per view, draws the marks of the chosen view and hides fixed ones', async () => {
    mockApi(sample)
    onMap(writer)

    expect(await screen.findByRole('radio', { name: 'Top, 1 open mark' })).toHaveAttribute('aria-checked', 'true')
    expect(viewRadio(/^Left side/)).toHaveAccessibleName('Left side, 1 open mark')
    expect(viewRadio(/^Rear/)).toHaveAccessibleName('Rear, 0 open marks')
    expect(within(screen.getByRole('list', { name: 'Marks on Top' })).getByRole('button', { name: 'Damage: Dent in the roof' })).toBeInTheDocument()

    await userEvent.click(viewRadio(/^Left side/))
    const left = screen.getByRole('list', { name: 'Marks on Left side' })
    const rust = within(left).getByRole('button', { name: 'Rust: Rust bubble, 1 cm' })
    expect(rust.parentElement).toHaveStyle({ left: '80%', top: '60%' })
    expect(within(left).queryByRole('button', { name: /Oil drip/ })).toBeNull()
    const list = screen.getByRole('list', { name: 'Marks' })
    expect(within(list).getAllByRole('listitem')).toHaveLength(2)

    await userEvent.click(screen.getByRole('checkbox', { name: 'Show fixed' }))
    expect(within(left).getByRole('button', { name: 'Leak: Oil drip (fixed)' })).toHaveClass('opacity-40')
    expect(within(list).getAllByRole('listitem')).toHaveLength(3)
  })

  it('filters by kind', async () => {
    mockApi(sample)
    onMap(writer)
    const list = await screen.findByRole('list', { name: 'Marks' })
    await userEvent.click(within(screen.getByRole('radiogroup', { name: 'Kind' })).getByRole('radio', { name: 'Damage' }))
    const rows = within(list).getAllByRole('listitem')
    expect(rows).toHaveLength(1)
    expect(rows[0]).toHaveTextContent('Dent in the roof')
    await userEvent.click(within(screen.getByRole('radiogroup', { name: 'Kind' })).getByRole('radio', { name: 'Leak' }))
    expect(screen.getByText('No marks match the filter.')).toBeInTheDocument()
  })

  it('opens a mark from the list on its view', async () => {
    mockApi(sample)
    onMap(writer)
    await userEvent.click(within(await screen.findByRole('list', { name: 'Marks' })).getByText('Rust bubble, 1 cm'))
    expect(viewRadio(/^Left side/)).toHaveAttribute('aria-checked', 'true')
    const dialog = await screen.findByRole('dialog')
    expect(within(dialog).getByRole('heading', { name: 'Mark · Left side' })).toBeInTheDocument()
    expect(within(dialog).getByLabelText(/^Note/)).toHaveValue('Rust bubble, 1 cm')
    expect(within(dialog).getByRole('button', { name: 'Move' })).toBeInTheDocument()
    expect(within(dialog).getByRole('button', { name: 'Delete mark' })).toBeInTheDocument()
  })

  it('creates a mark where the outline is tapped', async () => {
    const fetchSpy = mockApi([])
    onMap(writer)
    expect(await screen.findByText('No marks yet.')).toBeInTheDocument()
    expect(screen.getByText('Tap the outline where you found something to add a mark.')).toBeInTheDocument()

    tapFrame(110, 70)
    const dialog = await screen.findByRole('dialog')
    expect(within(dialog).getByRole('heading', { name: 'New mark · Top' })).toBeInTheDocument()
    await userEvent.click(within(dialog).getByRole('button', { name: 'Save' }))
    expect(within(dialog).getByText('Required.')).toBeInTheDocument()

    await userEvent.click(within(dialog).getByRole('radio', { name: 'Leak' }))
    await userEvent.type(within(dialog).getByLabelText(/^Note/), 'Drip under the sump')
    await userEvent.click(within(dialog).getByRole('button', { name: 'Save' }))

    await vi.waitFor(() => { expect(fetchSpy.mock.calls.some(([, init]) => init?.method === 'POST')).toBe(true) })
    const [url, body] = sent(fetchSpy, 'POST')
    expect(url).toBe('/api/v1/vehicles/4/damage-marks')
    expect(body).toEqual({ view: 'top', x: 0.25, y: 0.25, kind: 'leak', note: 'Drip under the sump', fixed: false, finding_id: null })
  })

  it('places a mark for a finding from ?finding=', async () => {
    const fetchSpy = mockApi([])
    onMap(writer, '/vehicles/4/condition/damage-map?finding=7')
    expect(await screen.findByText('Tap the outline to mark this finding: Rust starting at rear wheel arch, left')).toBeInTheDocument()

    tapFrame(410, 220)
    const dialog = await screen.findByRole('dialog')
    expect(within(dialog).getByLabelText(/^Note/)).toHaveValue('Rust starting at rear wheel arch, left')
    expect(within(dialog).getByLabelText(/^Condition report finding/)).toHaveValue('7')
    expect(within(dialog).getByRole('radio', { name: 'Rust' })).toHaveAttribute('aria-checked', 'true')
    expect(within(dialog).getByRole('link', { name: 'Open the report' })).toHaveAttribute('href', '/vehicles/4/condition/5')
    await userEvent.click(within(dialog).getByRole('button', { name: 'Save' }))

    await vi.waitFor(() => { expect(fetchSpy.mock.calls.some(([, init]) => init?.method === 'POST')).toBe(true) })
    expect(sent(fetchSpy, 'POST')[1]).toMatchObject({ x: 1, y: 1, kind: 'rust', finding_id: 7 })
  })

  it('opens ?mark= with its linked finding and repair project', async () => {
    const linked = findingRef({ fixed: true, repair_log_id: 12 })
    mockApi([mark({ finding_id: 7, finding: linked })], [linked])
    onMap(writer, '/vehicles/4/condition/damage-map?mark=1')
    const dialog = await screen.findByRole('dialog')
    expect(viewRadio(/^Left side/)).toHaveAttribute('aria-checked', 'true')
    expect(within(dialog).getByLabelText(/^Condition report finding/)).toHaveValue('7')
    expect(within(dialog).getByRole('link', { name: 'Open the repair project' })).toHaveAttribute('href', '/repairs/12')
    expect(within(dialog).getByRole('link', { name: 'Open the report' }).parentElement).toHaveTextContent('Fixed')
  })

  it('is read-only without write permission', async () => {
    const fetchSpy = mockApi(sample)
    onMap(['condition_reports.view'])
    await screen.findByRole('list', { name: 'Marks' })
    expect(screen.queryByText('Tap the outline where you found something to add a mark.')).toBeNull()

    tapFrame(110, 70)
    expect(screen.queryByRole('dialog')).toBeNull()

    await userEvent.click(screen.getByRole('button', { name: 'Damage: Dent in the roof' }))
    const dialog = await screen.findByRole('dialog')
    expect(within(dialog).getByText('Dent in the roof')).toBeInTheDocument()
    expect(within(dialog).queryByRole('button', { name: 'Save' })).toBeNull()
    expect(within(dialog).queryByRole('button', { name: 'Move' })).toBeNull()
    expect(within(dialog).queryByRole('button', { name: 'Delete mark' })).toBeNull()
    expect(fetchSpy.mock.calls.some(([input]) => urlOf(input).includes('condition-findings'))).toBe(false)
  })
})

describe('FindingItem on the damage map', () => {
  const finding: ConditionFinding = {
    id: 7, area: 'underbody_rust', description: 'Rust at rear wheel arch, left', fixed: false, repair_id: null, repair: null,
    attachments: [], created_at: 'x', updated_at: 'x',
  }

  it('links to its mark and offers to mark it with write permission', () => {
    vi.spyOn(globalThis, 'fetch').mockResolvedValue(json({}))
    onMap(writer, '/', <ul><FindingItem vehicle={makeVehicle(writer)} reportId={5} finding={finding} damageMarkId={3} /></ul>)
    expect(screen.getByRole('link', { name: 'On the damage map' })).toHaveAttribute('href', '/vehicles/4/condition/damage-map?mark=3')
    expect(screen.getByRole('link', { name: 'Mark on damage map' })).toHaveAttribute('href', '/vehicles/4/condition/damage-map?finding=7')
  })

  it('shows neither link to readers of an unmarked finding', () => {
    vi.spyOn(globalThis, 'fetch').mockResolvedValue(json({}))
    onMap(['condition_reports.view'], '/', <ul><FindingItem vehicle={makeVehicle(['condition_reports.view'])} reportId={5} finding={finding} /></ul>)
    expect(screen.queryByRole('link', { name: 'On the damage map' })).toBeNull()
    expect(screen.queryByRole('link', { name: 'Mark on damage map' })).toBeNull()
  })
})
