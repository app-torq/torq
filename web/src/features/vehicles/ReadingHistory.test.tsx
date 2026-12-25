import { afterEach, describe, expect, it, vi } from 'vitest'
import { screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter } from 'react-router'
import { renderWithApp } from '../../test/render'
import { ReadingHistory, type HistoryRow, type ReadingKind } from './ReadingHistory'

const kind: ReadingKind = {
  path: '/vehicles/4/odometer-readings',
  field: 'odometer_km',
  codePrefix: 'odometer',
  unitLabel: 'km',
  decimal: false,
  format: (km) => `${String(km)} km`,
  distance: (km, previous) => (previous === undefined || km < previous ? null : `${String(km - previous)} km`),
  toInput: (km) => String(km),
  parse: (text) => (/^\d+$/.test(text.trim()) ? Number(text) : null),
  current: 1520300,
}

const rows: HistoryRow[] = [
  { id: 3, reading_date: '2026-10-30', value: 1520300, source: 'quick_update' },
  { id: 2, reading_date: '2026-10-20', value: 1200, source: 'service_log', service_log_id: 9, note: 'Checked at the MOT' },
  { id: 1, reading_date: '2026-10-01', value: 1000, source: 'initial', corrected_at: '2026-10-02T10:00:00Z', original_value: 100, original_reading_date: '2026-09-30' },
  { id: 0, reading_date: '2026-09-01', value: 900, source: 'quick_update', deleted_at: '2026-10-02T10:00:00Z' },
]

function rowAt(i: number): HTMLElement {
  const row = screen.getAllByRole('row')[i]
  if (!row) throw new Error(`no row ${String(i)}`)
  return row
}

function bodyOf(init: RequestInit | undefined): unknown {
  return JSON.parse(typeof init?.body === 'string' ? init.body : '{}')
}

function json(body: unknown, status = 200) {
  return new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } })
}

afterEach(() => { vi.restoreAllMocks() })

describe('ReadingHistory', () => {
  it('offers actions only on editable rows and links readings of a record', () => {
    renderWithApp(<MemoryRouter><ReadingHistory rows={rows} kind={kind} editable /></MemoryRouter>)
    expect(within(rowAt(0)).getByRole('button', { name: 'Correct reading' })).toBeInTheDocument()
    expect(within(rowAt(1)).queryByRole('button')).toBeNull()
    expect(within(rowAt(1)).getByRole('link')).toHaveAttribute('href', '/service/9')
    // A note shows on its own line below its reading.
    expect(within(rowAt(2)).getByText('Checked at the MOT')).toBeInTheDocument()
    expect(within(rowAt(4)).getByText('Deleted')).toBeInTheDocument()
    expect(within(rowAt(4)).queryByRole('button')).toBeNull()
  })

  it('shows the distance since the reading before in its own cell', () => {
    const withPrevious: HistoryRow[] = [
      { id: 5, reading_date: '2026-10-05', value: 900, previous_value: 1350, source: 'quick_update' },
      { id: 4, reading_date: '2026-10-04', value: 1350, previous_value: 1350, source: 'quick_update' },
      { id: 3, reading_date: '2026-10-03', value: 1350, previous_value: 1000, source: 'quick_update' },
      { id: 2, reading_date: '2026-10-02', value: 1200, previous_value: 1000, source: 'quick_update', deleted_at: '2026-10-02T10:00:00Z' },
      { id: 1, reading_date: '2026-10-01', value: 1000, source: 'initial' },
    ]
    renderWithApp(<MemoryRouter><ReadingHistory rows={withPrevious} kind={kind} editable /></MemoryRouter>)
    const distances = [0, 1, 2, 3, 4].map((i) => within(rowAt(i)).getAllByRole('cell')[2]?.textContent)
    expect(distances).toEqual(['', '+0 km', '+350 km', '', ''])
    expect(within(rowAt(2)).getByRole('cell', { name: '350 km since the reading before' })).toHaveAttribute('title', '350 km since the reading before')
    expect(within(rowAt(2)).getByRole('cell', { name: '1350 km' })).toHaveTextContent(/^1350 km$/)
  })

  it('keeps a correction compact and shows the original value on request', async () => {
    renderWithApp(<MemoryRouter><ReadingHistory rows={rows} kind={kind} editable /></MemoryRouter>)
    const badge = within(rowAt(3)).getByRole('button', { name: 'Corrected' })
    expect(badge).toHaveAttribute('aria-expanded', 'false')
    expect(screen.queryByText(/Was 100 km/)).toBeNull()
    await userEvent.click(badge)
    expect(badge).toHaveAttribute('aria-expanded', 'true')
    expect(within(rowAt(4)).getByText(/Was 100 km on 2026-09-30, corrected on 2026-10-02/)).toBeInTheDocument()
  })

  it('warns when a correction goes below the reading before and sends a note', async () => {
    const fetchSpy = vi.spyOn(globalThis, 'fetch').mockImplementation((_, init) => {
      const body = bodyOf(init) as { confirm_decrease: boolean }
      return Promise.resolve(body.confirm_decrease
        ? json({ vehicle: {}, reminders: [] })
        : json({ error: { code: 'odometer.decrease_requires_confirmation', params: { current_km: 1520300, previous_km: 1200, previous_date: '2026-10-20' } } }, 409))
    })
    renderWithApp(<MemoryRouter><ReadingHistory rows={rows} kind={kind} editable /></MemoryRouter>)
    await userEvent.click(within(rowAt(0)).getByRole('button', { name: 'Correct reading' }))
    const value = screen.getByLabelText('Value')
    await userEvent.clear(value)
    await userEvent.type(value, '50')
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))
    expect(await screen.findByText(/50 km is below the reading before it, 1200 km on 2026-10-20/)).toBeInTheDocument()
    await userEvent.type(screen.getByLabelText(/Note/), 'Replaced the instrument cluster')
    await userEvent.click(screen.getByRole('button', { name: 'Confirm' }))
    await vi.waitFor(() => { expect(fetchSpy).toHaveBeenCalledTimes(2) })
    expect(bodyOf(fetchSpy.mock.calls[1]?.[1])).toMatchObject({ odometer_km: 50, note: 'Replaced the instrument cluster', confirm_decrease: true })
  })

  it('hides the actions without edit rights', () => {
    renderWithApp(<MemoryRouter><ReadingHistory rows={rows} kind={kind} editable={false} /></MemoryRouter>)
    expect(screen.queryByRole('button', { name: 'Correct reading' })).toBeNull()
  })

  it('asks before lowering the current reading and resends with the confirmation', async () => {
    const fetchSpy = vi.spyOn(globalThis, 'fetch').mockImplementation((_, init) => {
      const body = bodyOf(init) as { confirm_decrease: boolean }
      return Promise.resolve(body.confirm_decrease
        ? json({ vehicle: {}, reminders: [] })
        : json({ error: { code: 'odometer.decrease_requires_confirmation', params: { current_km: 1520300 } } }, 409))
    })
    renderWithApp(<MemoryRouter><ReadingHistory rows={rows} kind={kind} editable /></MemoryRouter>)
    await userEvent.click(within(rowAt(0)).getByRole('button', { name: 'Correct reading' }))
    const value = screen.getByLabelText('Value')
    await userEvent.clear(value)
    await userEvent.type(value, '152030')
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))
    expect(await screen.findByText('This change lowers the current reading from 1520300 km. Continue?')).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Confirm' }))
    await vi.waitFor(() => { expect(fetchSpy).toHaveBeenCalledTimes(2) })
    const [url, init] = fetchSpy.mock.calls[1] ?? []
    expect(url).toBe('/api/v1/vehicles/4/odometer-readings/3')
    expect(init?.method).toBe('PATCH')
    expect(bodyOf(init)).toEqual({ odometer_km: 152030, reading_date: '2026-10-30', note: '', confirm_decrease: true, confirm_large_jump: false })
  })

  it('labels and links readings of a condition report and an inspection', () => {
    const recordRows: HistoryRow[] = [
      { id: 6, reading_date: '2026-11-02', value: 1600, source: 'inspection', inspection_id: 3 },
      { id: 5, reading_date: '2026-11-01', value: 1500, source: 'condition_report', condition_report_id: 8 },
    ]
    renderWithApp(<MemoryRouter><ReadingHistory rows={recordRows} kind={kind} editable /></MemoryRouter>)
    expect(within(rowAt(0)).getByText('Inspection')).toBeInTheDocument()
    expect(within(rowAt(0)).getByRole('link')).toHaveAttribute('href', '/vehicles/4/inspections')
    expect(within(rowAt(1)).getByText('Condition report')).toBeInTheDocument()
    expect(within(rowAt(1)).getByRole('link')).toHaveAttribute('href', '/vehicles/4/condition/8')
    expect(within(rowAt(1)).queryByRole('button')).toBeNull()
  })
})
