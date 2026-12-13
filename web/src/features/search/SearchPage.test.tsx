import { afterEach, describe, expect, it, vi } from 'vitest'
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter, Route, Routes, useLocation } from 'react-router'
import { ApiError, api } from '../../lib/api'
import type { SearchResponse, Vehicle } from '../../lib/types'
import { renderWithApp, testSession } from '../../test/render'
import { SearchPage } from './SearchPage'

const vehicles: Vehicle[] = [
  {
    id: 7,
    vehicle_type: 'car',
    make: 'VW',
    model: 'Golf',
    chassis_code: 'Mk5',
    model_year: 2008,
    engine_code: 'BWA',
    vin: null,
    license_plate: null,
    hsn: null,
    tsn: null,
    displacement_cc: null,
    power_kw: null,
    power_w: null,
    fuel_type: null,
    current_odometer_km: 145000,
    odometer_unit: 'km',
    has_odometer: true,
    hour_meters: [],
    displacement_unit: null,
    power_unit: null,
    avatar_url: null,
    archived: false,
    reminder_counts: { due_soon: 0, overdue: 0 },
    created_at: '2026-01-01',
    updated_at: '2026-01-01',
    permissions: [],
  },
  {
    id: 9,
    vehicle_type: 'motorcycle',
    make: 'BMW',
    model: 'R1200GS',
    chassis_code: '',
    model_year: 2015,
    engine_code: '',
    vin: null,
    license_plate: null,
    hsn: null,
    tsn: null,
    displacement_cc: null,
    power_kw: null,
    power_w: null,
    fuel_type: null,
    current_odometer_km: 42000,
    odometer_unit: 'km',
    has_odometer: true,
    hour_meters: [],
    displacement_unit: null,
    power_unit: null,
    avatar_url: null,
    archived: true,
    reminder_counts: { due_soon: 0, overdue: 0 },
    created_at: '2026-01-01',
    updated_at: '2026-01-01',
    permissions: [],
  },
]

function LocationProbe() {
  const loc = useLocation()
  return <div data-testid="search-url">{`${loc.pathname}${loc.search}`}</div>
}

function renderSearch(initialEntry = '/search', session = testSession) {
  return renderWithApp(
    <MemoryRouter initialEntries={[initialEntry]}>
      <Routes>
        <Route
          path="/search"
          element={
            <>
              <LocationProbe />
              <SearchPage />
            </>
          }
        />
      </Routes>
    </MemoryRouter>,
    session,
  )
}

afterEach(() => {
  vi.restoreAllMocks()
})

describe('SearchPage', () => {
  it('auto-focuses empty input, shows minChars prompt, and searches after debounce', async () => {
    const user = userEvent.setup()
    const getSpy = vi.spyOn(api, 'get').mockImplementation((path) => {
      if (path === '/vehicles') return Promise.resolve({ items: vehicles, total: 2 })
      if (path === '/search') {
        return Promise.resolve({
          query: 'brake',
          items: [
            {
              kind: 'service',
              id: 42,
              vehicle: { id: 7, name: 'VW Golf' },
              date: '2026-04-01',
              title: 'Brake fluid flush',
              matched_field: 'notes',
              excerpt: 'Flushed brake lines with DOT 4',
            },
          ],
          truncated: true,
        } satisfies SearchResponse)
      }
      return Promise.resolve({})
    })

    renderSearch('/search')

    const input = screen.getByRole('textbox')
    expect(input).toHaveFocus()
    expect(screen.getByText('Type at least 2 characters to search.')).toBeInTheDocument()
    expect(getSpy).not.toHaveBeenCalledWith('/search', expect.anything())

    await user.type(input, 'brake')

    await waitFor(() => {
      expect(getSpy).toHaveBeenCalledWith('/search', {
        q: 'brake',
        vehicle_id: undefined,
        kinds: 'vehicle,service,project,accessory,spec,library',
        limit: 50,
      })
      expect(screen.getByTestId('search-url')).toHaveTextContent('/search?q=brake')
    })
    expect(await screen.findByText('1 match')).toBeInTheDocument()
    expect(screen.getByText(/Showing the top matches per category/)).toBeInTheDocument()

    const link = screen.getByRole('link', { name: /Brake fluid flush/ })
    expect(link).toHaveAttribute('href', '/service/42')
    expect(within(link).getByText('VW Golf')).toBeInTheDocument()
    expect(within(link).getByText('2026-04-01')).toBeInTheDocument()
    expect(within(link).getByText('Notes')).toBeInTheDocument()
    expect(within(link).getByText((_, el) => el?.tagName === 'MARK' && el.textContent === 'brake')).toBeInTheDocument()

    await user.click(screen.getByRole('button', { name: 'Clear' }))
    expect(input).toHaveValue('')
    expect(screen.getByTestId('search-url')).toHaveTextContent('/search')
    expect(screen.getByText('Type at least 2 characters to search.')).toBeInTheDocument()
  })

  it('syncs vehicle_id and kinds with URL params and restores them on mount', async () => {
    const user = userEvent.setup()
    const getSpy = vi.spyOn(api, 'get').mockImplementation((path) => {
      if (path === '/vehicles') return Promise.resolve({ items: vehicles, total: 2 })
      if (path === '/search') return Promise.resolve({ query: 'oil', items: [], truncated: false } satisfies SearchResponse)
      return Promise.resolve({})
    })

    renderSearch('/search?q=oil&vehicle_id=9&kinds=service,spec')

    const input = screen.getByRole('textbox')
    expect(input).toHaveValue('oil')
    expect(input).not.toHaveFocus()

    await waitFor(() => {
      expect(getSpy).toHaveBeenCalledWith('/search', {
        q: 'oil',
        vehicle_id: 9,
        kinds: 'service,spec',
        limit: 50,
      })
    })

    expect(await screen.findByText('No matching records found.')).toBeInTheDocument()
    const vehicleSelect = screen.getByRole('combobox', { name: 'Vehicle' })
    expect(vehicleSelect).toHaveValue('9')

    await user.click(screen.getByRole('button', { name: 'Repair projects' }))
    expect(screen.getByTestId('search-url')).toHaveTextContent('/search?q=oil&vehicle_id=9&kinds=service%2Cproject%2Cspec')

    await user.selectOptions(vehicleSelect, '')
    expect(screen.getByTestId('search-url')).toHaveTextContent('/search?q=oil&kinds=service%2Cproject%2Cspec')

    await user.click(screen.getByRole('button', { name: 'All categories' }))
    expect(screen.getByTestId('search-url')).toHaveTextContent('/search?q=oil')
  })

  it('hides kind chips the user has no view permission for and shows error banner on failure', async () => {
    vi.spyOn(api, 'get').mockImplementation((path) => {
      if (path === '/vehicles') return Promise.resolve({ items: vehicles, total: 2 })
      if (path === '/search') return Promise.reject(new ApiError(500, { code: 'internal' }))
      return Promise.resolve({})
    })

    const restrictedSession = {
      ...testSession,
      user: {
        ...testSession.user,
        role: 'member' as const,
        permissions: ['service_logs.view' as const],
      },
    }

    renderSearch('/search?q=oil&kinds=service,project,accessory', restrictedSession)

    expect(screen.getByRole('button', { name: 'Vehicles' })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Service entries' })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Spec sheets' })).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Repair projects' })).toBeNull()
    expect(screen.queryByRole('button', { name: 'Accessories' })).toBeNull()

    expect(await screen.findByRole('alert')).toBeInTheDocument()
  })

  it('asks for library hits only with library.view', async () => {
    const getSpy = vi.spyOn(api, 'get').mockImplementation((path) => {
      if (path === '/vehicles') return Promise.resolve({ items: vehicles, total: 2 })
      if (path === '/search') return Promise.resolve({ query: 'oil', items: [], truncated: false } satisfies SearchResponse)
      return Promise.resolve({})
    })
    const noLibrary = {
      ...testSession,
      user: { ...testSession.user, role: 'member' as const, permissions: ['service_logs.view' as const] },
    }

    renderSearch('/search?q=oil', noLibrary)

    await waitFor(() => {
      expect(getSpy).toHaveBeenCalledWith('/search', { q: 'oil', vehicle_id: undefined, kinds: undefined, limit: 50 })
    })
    expect(screen.queryByRole('button', { name: 'Library' })).toBeNull()
  })

  it('shows library hits with their page, caption match and general documents', async () => {
    const user = userEvent.setup()
    const getSpy = vi.spyOn(api, 'get').mockImplementation((path) => {
      if (path === '/vehicles') return Promise.resolve({ items: vehicles, total: 2 })
      if (path === '/search') {
        return Promise.resolve({
          query: 'trailer',
          items: [
            {
              kind: 'library',
              id: 3,
              vehicle: null,
              date: null,
              title: 'Wiring diagrams',
              matched_field: 'caption',
              excerpt: 'rear light wiring, trailer socket',
              page: 88,
            },
            {
              kind: 'library',
              id: 4,
              vehicle: { id: 7, name: 'VW Golf' },
              date: null,
              title: 'Golf workshop manual',
              matched_field: 'text',
              excerpt: 'trailer hitch torque 120 Nm',
              page: 412,
            },
          ],
          truncated: false,
        } satisfies SearchResponse)
      }
      return Promise.resolve({})
    })

    renderSearch('/search?q=trailer')

    const general = await screen.findByRole('link', { name: /Wiring diagrams/ })
    expect(general).toHaveAttribute('href', '/library/3?page=88&q=trailer')
    expect(within(general).getByText('Library')).toBeInTheDocument()
    expect(within(general).getByText('Page 88')).toBeInTheDocument()
    expect(within(general).getByText('Caption')).toBeInTheDocument()
    expect(within(general).getByText('All vehicles')).toBeInTheDocument()

    const manual = screen.getByRole('link', { name: /Golf workshop manual/ })
    expect(manual).toHaveAttribute('href', '/library/4?page=412&q=trailer')
    expect(within(manual).getByText('Page 412')).toBeInTheDocument()
    expect(within(manual).queryByText('Caption')).toBeNull()
    expect(within(manual).getByText('VW Golf')).toBeInTheDocument()

    await user.click(screen.getByRole('button', { name: 'Library' }))
    await waitFor(() => {
      expect(getSpy).toHaveBeenCalledWith('/search', { q: 'trailer', vehicle_id: undefined, kinds: 'library', limit: 50 })
    })
  })
})
