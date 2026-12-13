import { afterEach, describe, expect, it, vi } from 'vitest'
import { screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter, Route, Routes } from 'react-router'
import type { ReactNode } from 'react'
import type { Session } from '../../app/session'
import type { Tool, ToolCompartment, ToolStorage, ToolUnit, ToolUnitDetail } from '../../lib/types'
import { renderWithApp, testSession } from '../../test/render'
import { ToolFormDialog } from './ToolFormDialog'
import { ToolsPage } from './ToolsPage'
import { emptyCells } from './UnitGrid'
import { UnitPage } from './UnitPage'

function json(body: unknown, status = 200) {
  return new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } })
}

function urlOf(input: unknown): string {
  return typeof input === 'string' ? input : input instanceof Request ? input.url : String(input)
}

function makeUnit(overrides: Partial<ToolUnit> = {}): ToolUnit {
  return {
    id: 7, location_id: 1, kind: 'toolbox', name: 'Red box', notes: '', columns: 2, rows: 3, position: 0,
    compartment_count: 2, tool_count: 1, created_at: 'x', updated_at: 'x', ...overrides,
  }
}

function makeCompartment(overrides: Partial<ToolCompartment> = {}): ToolCompartment {
  return {
    id: 11, unit_id: 7, kind: 'drawer', name: 'Drawer 1', notes: '', col: 0, row: 0, col_span: 2, row_span: 1,
    tool_count: 0, created_at: 'x', updated_at: 'x', ...overrides,
  }
}

function makeTool(overrides: Partial<Tool> = {}): Tool {
  return {
    id: 5, name: '10 mm socket', category: 'Sockets', power_source: 'manual', size_mm: 10, standard: 'metric', brand: '',
    model_number: '', voltage_v: null, material: '', notes: '', unit_id: null, compartment_id: 12,
    place: { location: { id: 1, name: 'Garage' }, unit: { id: 7, name: 'Red box', kind: 'toolbox' }, compartment: { id: 12, name: 'Drawer 3', kind: 'drawer' } },
    status: 'available', status_person: '', status_date: null, created_at: 'x', updated_at: 'x', ...overrides,
  }
}

const unitDetail: ToolUnitDetail = {
  unit: makeUnit(),
  location: { id: 1, name: 'Garage' },
  compartments: [
    makeCompartment(),
    makeCompartment({ id: 12, name: 'Drawer 3', col: 1, row: 1, col_span: 1, row_span: 2, tool_count: 4 }),
  ],
  tools: [makeTool({ id: 6, name: 'Pegboard hammer', size_mm: null, unit_id: 7, compartment_id: null, status: 'lent', status_person: 'Tom' })],
}

const storage: ToolStorage = {
  locations: [
    {
      id: 1, name: 'Garage', notes: '', position: 0, unit_count: 1, tool_count: 1, created_at: 'x', updated_at: 'x',
      units: [{ ...makeUnit(), compartments: unitDetail.compartments }],
    },
  ],
  unstored_count: 2,
}

/** Answers GETs from routes; other requests with body. */
function mockApi(routes: Record<string, () => Response>, body: () => Response = () => json({ tool: makeTool() }, 201)) {
  return vi.spyOn(globalThis, 'fetch').mockImplementation((input, init) => {
    const url = urlOf(input).replace('/api/v1', '')
    if ((init?.method ?? 'GET') !== 'GET') return Promise.resolve(body())
    const path = url.split('?')[0] ?? url
    const answer = routes[path]
    return Promise.resolve(answer ? answer() : json({}, 404))
  })
}

function sentBody(fetchSpy: { mock: { calls: unknown[][] } }, method: string): Record<string, unknown> {
  const call = (fetchSpy.mock.calls as [string, RequestInit | undefined][]).find(([, init]) => init?.method === method)
  if (!call) throw new Error(`no ${method} request`)
  return JSON.parse(call[1]?.body as string) as Record<string, unknown>
}

function at(path: string, pattern: string, ui: ReactNode, session: Session = testSession) {
  return renderWithApp(
    <MemoryRouter initialEntries={[path]}>
      <Routes>
        <Route path={pattern} element={ui} />
      </Routes>
    </MemoryRouter>,
    session,
  )
}

/** A garage member who sees the inventory but may not change it. */
const viewer: Session = { ...testSession, user: { ...testSession.user, role: 'member', permissions: ['tools.view'] } }

afterEach(() => { vi.restoreAllMocks() })

describe('UnitGrid', () => {
  it('lists the cells no compartment covers', () => {
    expect(emptyCells(2, 3, unitDetail.compartments)).toEqual([{ col: 0, row: 1 }, { col: 0, row: 2 }])
  })
})

describe('UnitPage', () => {
  it('places each compartment on its cells and offers the empty ones', async () => {
    mockApi({ '/tool-units/7': () => json(unitDetail), '/tool-storage': () => json(storage) })
    at('/tools/units/7', '/tools/units/:id', <UnitPage />)

    const grid = await screen.findByRole('group', { name: 'Red box' })
    expect(grid.style.gridTemplateColumns).toBe('repeat(2, minmax(0, 1fr))')
    const first = within(grid).getByRole('link', { name: /Drawer 1/ })
    expect(first).toHaveAttribute('href', '/tools/compartments/11')
    expect(first.style.gridColumn).toBe('1 / span 2')
    expect(first.style.gridRow).toBe('1 / span 1')
    const third = within(grid).getByRole('link', { name: /Drawer 3/ })
    expect(third.style.gridColumn).toBe('2 / span 1')
    expect(third.style.gridRow).toBe('2 / span 2')
    expect(within(third).getByText('4 tools')).toBeInTheDocument()

    const nav = screen.getByRole('navigation', { name: 'Breadcrumb' })
    expect(within(nav).getByRole('link', { name: 'Garage' })).toHaveAttribute('href', '/tools/locations/1')
    expect(within(screen.getByRole('list', { name: 'Tools on the unit' })).getByText('Lent to Tom')).toBeInTheDocument()

    // An empty cell opens "Add compartment" at that cell, counted from 1.
    await userEvent.click(within(grid).getByRole('button', { name: 'Add compartment at column 1, row 3' }))
    const dialog = await screen.findByRole('dialog')
    expect(within(dialog).getByLabelText('Column')).toHaveValue('1')
    expect(within(dialog).getByLabelText('Row')).toHaveValue('3')
  })

  it('sends 0-based cells for a new compartment', async () => {
    const fetchSpy = mockApi({ '/tool-units/7': () => json(unitDetail), '/tool-storage': () => json(storage) }, () => json({ compartment: makeCompartment() }, 201))
    at('/tools/units/7', '/tools/units/:id', <UnitPage />)

    const grid = await screen.findByRole('group', { name: 'Red box' })
    await userEvent.click(within(grid).getByRole('button', { name: 'Add compartment at column 1, row 2' }))
    const dialog = await screen.findByRole('dialog')
    await userEvent.type(within(dialog).getByLabelText('Name'), 'Drawer 2')
    await userEvent.click(within(dialog).getByRole('button', { name: 'Save' }))
    await vi.waitFor(() => { expect(fetchSpy.mock.calls.some(([, init]) => init?.method === 'POST')).toBe(true) })
    expect(sentBody(fetchSpy, 'POST')).toEqual({ unit_id: 7, kind: 'drawer', name: 'Drawer 2', notes: '', col: 0, row: 1, col_span: 1, row_span: 1 })
  })

  it('shows no write actions without tools.write', async () => {
    mockApi({ '/tool-units/7': () => json(unitDetail) })
    at('/tools/units/7', '/tools/units/:id', <UnitPage />, viewer)

    const grid = await screen.findByRole('group', { name: 'Red box' })
    expect(within(grid).queryAllByRole('button')).toHaveLength(0)
    expect(screen.queryByRole('button', { name: 'Edit' })).toBeNull()
    expect(screen.queryByRole('button', { name: 'Delete' })).toBeNull()
    expect(screen.queryByRole('button', { name: 'Add tool here' })).toBeNull()
  })

  it('says a deleted unit no longer exists', async () => {
    mockApi({ '/tool-units/9': () => json({ error: { code: 'not_found' } }, 404) })
    at('/tools/units/9', '/tools/units/:id', <UnitPage />)

    expect(await screen.findByRole('heading', { name: 'This storage no longer exists' })).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Go to Tools' })).toHaveAttribute('href', '/tools')
  })
})

describe('ToolsPage', () => {
  it('shows locations with their units and the tools not stored', async () => {
    mockApi({ '/tool-storage': () => json(storage) })
    at('/tools', '/tools', <ToolsPage />)

    const garage = await screen.findByRole('region', { name: 'Garage' })
    expect(within(garage).getByRole('link', { name: /Red box/ })).toHaveAttribute('href', '/tools/units/7')
    expect(within(garage).getByText('2 compartments · 1 tool')).toBeInTheDocument()
    expect(screen.getByRole('link', { name: '2 tools not stored' })).toHaveAttribute('href', '/tools?stored=false')
  })

  it('searches and lists each tool with its place and status', async () => {
    const fetchSpy = mockApi({
      '/tool-storage': () => json(storage),
      '/tools': () => json({ tools: [makeTool({ status: 'lent', status_person: 'Tom', size_mm: 9.525, standard: 'sae' })] }),
    })
    at('/tools', '/tools', <ToolsPage />)

    await userEvent.type(screen.getByRole('searchbox', { name: 'Search tools' }), 'socket')
    const results = await screen.findByRole('list', { name: 'Search tools' })
    expect(within(results).getByText('3/8″')).toBeInTheDocument()
    expect(within(results).getByText('Lent to Tom')).toBeInTheDocument()
    expect(within(results).getByRole('link', { name: 'Drawer 3' })).toHaveAttribute('href', '/tools/compartments/12')
    expect(fetchSpy.mock.calls.some(([input]) => urlOf(input) === '/api/v1/tools?q=socket')).toBe(true)

    await userEvent.click(screen.getByRole('button', { name: 'Missing' }))
    await vi.waitFor(() => { expect(fetchSpy.mock.calls.some(([input]) => urlOf(input) === '/api/v1/tools?q=socket&status=missing')).toBe(true) })
  })

  it('offers to add a location to an empty inventory', async () => {
    mockApi({ '/tool-storage': () => json({ locations: [], unstored_count: 0 }) })
    at('/tools', '/tools', <ToolsPage />)

    expect(await screen.findByText('No tools or storage yet. Start with a location such as your garage.')).toBeInTheDocument()
    expect(screen.getAllByRole('button', { name: 'Add location' }).length).toBeGreaterThan(0)
  })
})

describe('ToolFormDialog', () => {
  const routes = { '/tool-storage': () => json(storage), '/tool-categories': () => json({ categories: ['Sockets'] }) }

  it('files a new tool in the chosen compartment', async () => {
    const fetchSpy = mockApi(routes)
    at('/', '/', <ToolFormDialog open onClose={() => undefined} />)

    await userEvent.type(screen.getByLabelText('Name'), '3/8″ ratchet')
    await userEvent.selectOptions(screen.getByLabelText('Standard'), 'sae')
    await userEvent.type(screen.getByLabelText(/^Size \(/), '3/8')
    await userEvent.selectOptions(await screen.findByLabelText('Location'), 'Garage')
    await userEvent.selectOptions(screen.getByLabelText('Unit'), 'Red box')
    await userEvent.selectOptions(screen.getByLabelText('Compartment'), 'Drawer 3')
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))

    await vi.waitFor(() => { expect(fetchSpy.mock.calls.some(([, init]) => init?.method === 'POST')).toBe(true) })
    expect(sentBody(fetchSpy, 'POST')).toMatchObject({
      name: '3/8″ ratchet', standard: 'sae', size_mm: 9.525, unit_id: null, compartment_id: 12, status: 'available', status_person: '', status_date: null,
    })
  })

  it('stores a tool on a unit, or nowhere', async () => {
    const fetchSpy = mockApi(routes)
    at('/', '/', <ToolFormDialog open onClose={() => undefined} place={{ locationId: 1, unitId: 7 }} />)

    await userEvent.type(screen.getByLabelText('Name'), 'Hammer')
    expect(await screen.findByLabelText('Compartment')).toHaveValue('')
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))
    await vi.waitFor(() => { expect(fetchSpy.mock.calls.some(([, init]) => init?.method === 'POST')).toBe(true) })
    expect(sentBody(fetchSpy, 'POST')).toMatchObject({ unit_id: 7, compartment_id: null })
  })

  it('needs a person for a lent tool', async () => {
    const fetchSpy = mockApi(routes)
    at('/', '/', <ToolFormDialog open onClose={() => undefined} />)

    await userEvent.type(screen.getByLabelText('Name'), 'Torque wrench')
    expect(screen.queryByLabelText('Person')).toBeNull()
    await userEvent.selectOptions(screen.getByLabelText('Status'), 'lent')
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))
    expect(await screen.findByText('Required.')).toBeInTheDocument()
    expect(fetchSpy.mock.calls.some(([, init]) => init?.method === 'POST')).toBe(false)

    await userEvent.type(screen.getByLabelText('Person'), 'Tom')
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))
    await vi.waitFor(() => { expect(fetchSpy.mock.calls.some(([, init]) => init?.method === 'POST')).toBe(true) })
    expect(sentBody(fetchSpy, 'POST')).toMatchObject({ status: 'lent', status_person: 'Tom', status_date: null })
  })

  it('keeps an untouched size and clears the person when the tool is back', async () => {
    const fetchSpy = mockApi(routes, () => json({ tool: makeTool() }))
    const tool = makeTool({ size_mm: 9.5251, standard: 'sae', status: 'lent', status_person: 'Tom', status_date: '2026-12-01' })
    at('/', '/', <ToolFormDialog open onClose={() => undefined} tool={tool} />)

    expect(screen.getByLabelText(/^Size \(/)).toHaveValue('3/8')
    await userEvent.selectOptions(screen.getByLabelText('Status'), 'available')
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))
    await vi.waitFor(() => { expect(fetchSpy.mock.calls.some(([, init]) => init?.method === 'PUT')).toBe(true) })
    expect(sentBody(fetchSpy, 'PUT')).toMatchObject({ size_mm: 9.5251, compartment_id: 12, unit_id: null, status: 'available', status_person: '', status_date: null })
    expect(fetchSpy.mock.calls.find(([, init]) => init?.method === 'PUT')?.[0]).toBe('/api/v1/tools/5')
  })
})
