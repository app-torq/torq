import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter, Route, Routes } from 'react-router'
import type { ReactNode } from 'react'
import type { Session } from '../../app/session'
import { qrMatrix, qrPath } from '../../lib/qr'
import type { ToolCompartment, ToolStorage, ToolUnit, ToolUnitDetail } from '../../lib/types'
import { renderWithApp, testSession } from '../../test/render'
import { LabelPrintPage, storageLabels } from './LabelPrintPage'
import { UnitPage } from './UnitPage'

function json(body: unknown, status = 200) {
  return new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } })
}

const unit: ToolUnit = {
  id: 7, location_id: 1, kind: 'toolbox', name: 'Red box', notes: '', columns: 2, rows: 3, position: 0,
  compartment_count: 2, tool_count: 0, created_at: 'x', updated_at: 'x',
}

function compartment(id: number, name: string, row: number): ToolCompartment {
  return { id, unit_id: 7, kind: 'drawer', name, notes: '', col: 0, row, col_span: 2, row_span: 1, tool_count: 0, created_at: 'x', updated_at: 'x' }
}

const compartments = [compartment(11, 'Drawer 1', 0), compartment(12, 'Drawer 2', 1)]

const storage: ToolStorage = {
  locations: [
    {
      id: 1, name: 'Garage', notes: '', position: 0, unit_count: 2, tool_count: 0, created_at: 'x', updated_at: 'x',
      units: [{ ...unit, compartments }, { ...unit, id: 8, name: 'Shelf', kind: 'shelving', compartments: [] }],
    },
  ],
  unstored_count: 0,
}

function mockApi(routes: Record<string, () => Response>) {
  return vi.spyOn(globalThis, 'fetch').mockImplementation((input) => {
    const url = (typeof input === 'string' ? input : input instanceof Request ? input.url : String(input)).replace('/api/v1', '')
    const answer = routes[url.split('?')[0] ?? url]
    return Promise.resolve(answer ? answer() : json({ error: { code: 'not_found' } }, 404))
  })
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

/** The path a QR code draws for value, to compare with the rendered code. */
function qrOf(value: string): string {
  return qrPath(qrMatrix(value))
}

function codeIn(el: HTMLElement): string | null | undefined {
  return el.querySelector('path')?.getAttribute('d')
}

beforeEach(() => { localStorage.clear() })
afterEach(() => { vi.restoreAllMocks() })

describe('storageLabels', () => {
  it('lists a location with its units and their compartments', () => {
    expect(storageLabels(storage, 'location', 1, false)?.map((l) => l.key)).toEqual(['location-1', 'unit-7', 'compartment-11', 'compartment-12', 'unit-8'])
    expect(storageLabels(storage, 'location', 1, true)?.map((l) => l.key)).toEqual(['location-1'])
    expect(storageLabels(storage, 'compartment', 12, false)).toEqual([{ key: 'compartment-12', level: 'compartment', id: 12, name: 'Drawer 2', place: ['Garage', 'Red box'] }])
    expect(storageLabels(storage, 'unit', 99, false)).toBeNull()
  })
})

describe('LabelPrintPage', () => {
  it('prints a sheet for a unit and its compartments', async () => {
    mockApi({ '/tool-storage': () => json(storage) })
    at('/tools/labels?unit=7', '/tools/labels', <LabelPrintPage />)

    const sheet = await screen.findByRole('list', { name: 'Labels' })
    const labels = within(sheet).getAllByRole('listitem')
    expect(labels.map((l) => l.getAttribute('aria-label'))).toEqual(['Red box', 'Drawer 1', 'Drawer 2'])
    const origin = window.location.origin
    expect(codeIn(within(sheet).getByRole('img', { name: 'QR code for Red box' }))).toBe(qrOf(`${origin}/tools/units/7`))
    expect(codeIn(within(sheet).getByRole('img', { name: 'QR code for Drawer 2' }))).toBe(qrOf(`${origin}/tools/compartments/12`))
    expect(screen.getByRole('link', { name: 'Back' })).toHaveAttribute('href', '/tools/units/7')

    // Leaving one out removes its label.
    await userEvent.click(screen.getByRole('checkbox', { name: 'Drawer 1' }))
    expect(within(sheet).getAllByRole('listitem').map((l) => l.getAttribute('aria-label'))).toEqual(['Red box', 'Drawer 2'])

    // The size sets the labels' width and is remembered.
    expect(within(sheet).getByRole('listitem', { name: 'Red box' })).toHaveClass('w-[4cm]')
    await userEvent.selectOptions(screen.getByLabelText('Label size'), 'large')
    expect(within(sheet).getByRole('listitem', { name: 'Red box' })).toHaveClass('w-[7cm]')
    expect(within(sheet).getByText('Garage › Red box')).toBeInTheDocument()
    await userEvent.selectOptions(screen.getByLabelText('Paper'), 'letter')
    expect(JSON.parse(localStorage.getItem('torq.toolLabels') ?? '{}')).toEqual({ size: 'large', paper: 'letter' })
    expect(document.querySelector('style')?.textContent).toContain('size: letter')
  })

  it('prints a single label without choices', async () => {
    mockApi({ '/tool-storage': () => json(storage) })
    at('/tools/labels?unit=7&mode=one', '/tools/labels', <LabelPrintPage />)

    const sheet = await screen.findByRole('list', { name: 'Labels' })
    expect(within(sheet).getAllByRole('listitem')).toHaveLength(1)
    expect(screen.queryByRole('checkbox')).toBeNull()
  })

  it('says a deleted storage level no longer exists', async () => {
    mockApi({ '/tool-storage': () => json(storage) })
    at('/tools/labels?compartment=99', '/tools/labels', <LabelPrintPage />)

    expect(await screen.findByRole('heading', { name: 'This storage no longer exists' })).toBeInTheDocument()
    expect(screen.queryByRole('list', { name: 'Labels' })).toBeNull()
  })
})

describe('print links', () => {
  it('are offered to users who only see the inventory', async () => {
    const detail: ToolUnitDetail = { unit, location: { id: 1, name: 'Garage' }, compartments, tools: [] }
    mockApi({ '/tool-units/7': () => json(detail) })
    const viewer: Session = { ...testSession, user: { ...testSession.user, role: 'member', permissions: ['tools.view'] } }
    at('/tools/units/7', '/tools/units/:id', <UnitPage />, viewer)

    expect(await screen.findByRole('link', { name: 'Print labels' })).toHaveAttribute('href', '/tools/labels?unit=7')
    expect(screen.getByRole('link', { name: 'Print label' })).toHaveAttribute('href', '/tools/labels?unit=7&mode=one')
  })
})
