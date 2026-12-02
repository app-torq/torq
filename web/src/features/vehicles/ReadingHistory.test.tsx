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
  toInput: (km) => String(km),
  parse: (text) => (/^\d+$/.test(text.trim()) ? Number(text) : null),
  current: 1520300,
}

const rows: HistoryRow[] = [
  { id: 3, reading_date: '2026-10-30', value: 1520300, source: 'quick_update' },
  { id: 2, reading_date: '2026-10-20', value: 1200, source: 'service_log', service_log_id: 9 },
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
    expect(within(rowAt(2)).getByText(/Corrected, was 100 km/)).toBeInTheDocument()
    expect(within(rowAt(3)).getByText('Deleted')).toBeInTheDocument()
    expect(within(rowAt(3)).queryByRole('button')).toBeNull()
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
    expect(bodyOf(init)).toEqual({ odometer_km: 152030, reading_date: '2026-10-30', confirm_decrease: true, confirm_large_jump: false })
  })
})
