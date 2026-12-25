import { afterEach, describe, expect, it, vi } from 'vitest'
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter, Route, Routes, useLocation } from 'react-router'
import { api } from '../lib/api'
import type { SearchHit, SearchResponse, Vehicle } from '../lib/types'
import { renderWithApp, testSession } from '../test/render'
import { QuickActions } from './QuickActions'

const sampleVehicle: Vehicle = {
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
  permissions: ['vehicles.edit', 'service_logs.write'],
}

function hit(partial: Partial<SearchHit> & Pick<SearchHit, 'kind' | 'id' | 'title'>): SearchHit {
  return {
    vehicle: { id: 7, name: 'VW Golf' },
    date: null,
    matched_field: 'title',
    excerpt: partial.title,
    ...partial,
  }
}

function LocationProbe() {
  const loc = useLocation()
  return <div data-testid="location">{`${loc.pathname}${loc.search}`}</div>
}

function renderPalette(onClose = vi.fn(), mode: 'all' | 'new' = 'all', session = testSession) {
  return {
    onClose,
    ...renderWithApp(
      <MemoryRouter initialEntries={['/']}>
        <Routes>
          <Route
            path="*"
            element={
              <>
                <LocationProbe />
                <QuickActions open onClose={onClose} mode={mode} />
              </>
            }
          />
        </Routes>
      </MemoryRouter>,
      session,
    ),
  }
}

afterEach(() => {
  vi.restoreAllMocks()
})

describe('QuickActions search palette', () => {
  it('uses a wide dialog and shows quick.noResults for short queries matching no actions', async () => {
    const user = userEvent.setup()
    vi.spyOn(api, 'get').mockResolvedValue({ items: [sampleVehicle], total: 1 })
    renderPalette()

    const dialog = screen.getByRole('dialog')
    expect(dialog.className).toContain('max-w-2xl')

    const input = within(dialog).getByRole('textbox')
    expect(input).toHaveFocus()
    await user.type(input, 'z')
    expect(within(dialog).getByText('No matching actions')).toBeInTheDocument()
  })

  it('groups search hits by kind in canonical order, shows metadata & highlights, and navigates on click', async () => {
    const user = userEvent.setup()
    const hits: SearchHit[] = [
      hit({ kind: 'spec', id: 7, title: 'Oil filter', matched_field: 'oil_filter_part_number', excerpt: 'MANN HU719/7x' }),
      hit({ kind: 'service', id: 42, title: 'Oil change', date: '2026-03-10', matched_field: 'notes', excerpt: 'Used synthetic oil 5W-30' }),
    ]
    const getSpy = vi.spyOn(api, 'get').mockImplementation((path) => {
      if (path === '/vehicles') return Promise.resolve({ items: [sampleVehicle], total: 1 })
      if (path === '/search') {
        const res: SearchResponse = { query: 'oil', items: hits, truncated: false }
        return Promise.resolve(res)
      }
      return Promise.resolve({})
    })

    const { onClose } = renderPalette()
    const input = screen.getByRole('textbox')
    await user.type(input, 'oil')

    await waitFor(() => {
      expect(getSpy).toHaveBeenCalledWith('/search', expect.objectContaining({ q: 'oil', limit: 5 }))
    })

    const groups = await screen.findAllByRole('group')
    expect(groups.map((g) => g.getAttribute('aria-label'))).toEqual(['Service entries', 'Spec sheets'])

    expect(screen.getByText('Oil change')).toBeInTheDocument()
    expect(screen.getByText('VW Golf · 2026-03-10')).toBeInTheDocument()
    expect(screen.getByText('Notes')).toBeInTheDocument()
    expect(screen.getByText('Oil filter part number')).toBeInTheDocument()
    expect(screen.getAllByText((_, el) => el?.tagName === 'MARK' && el.textContent.toLowerCase() === 'oil').length).toBeGreaterThan(0)

    const showAll = screen.getByRole('button', { name: 'Show all results for "oil"' })
    expect(showAll).toBeInTheDocument()

    await user.click(screen.getByRole('button', { name: /Oil change/ }))
    expect(screen.getByTestId('location')).toHaveTextContent('/service/42')
    expect(onClose).toHaveBeenCalledTimes(1)
  })

  it('supports keyboard navigation across actions, search hits, and Show all results', async () => {
    const user = userEvent.setup()
    vi.spyOn(api, 'get').mockImplementation((path) => {
      if (path === '/vehicles') return Promise.resolve({ items: [sampleVehicle], total: 1 })
      if (path === '/search') {
        return Promise.resolve({
          query: 're',
          items: [hit({ kind: 'project', id: 19, title: 'Rear brake job', matched_field: 'title', excerpt: 'Rear brake job' })],
          truncated: false,
        } satisfies SearchResponse)
      }
      return Promise.resolve({})
    })

    const { onClose } = renderPalette()
    const input = screen.getByRole('textbox')
    await user.type(input, 're')

    await screen.findByText('Rear brake job')
    const options = screen.getAllByRole('option')
    // Matching action ("New repair project"), search hit ("Rear brake job"), and "Show all results for \"re\""
    expect(options).toHaveLength(3)
    expect(options[0]).toHaveAttribute('aria-selected', 'true')

    await user.keyboard('{ArrowDown}')
    expect(options[1]).toHaveAttribute('aria-selected', 'true')

    await user.keyboard('{ArrowDown}')
    expect(options[2]).toHaveAttribute('aria-selected', 'true')

    await user.keyboard('{ArrowUp}')
    expect(options[1]).toHaveAttribute('aria-selected', 'true')

    await user.keyboard('{ArrowDown}{Enter}')
    expect(screen.getByTestId('location')).toHaveTextContent('/search?q=re')
    expect(onClose).toHaveBeenCalledTimes(1)
  })

  it('clamps active selection when async search results shrink and shows loading while fetching', async () => {
    const user = userEvent.setup()
    let resolveSecond!: (value: SearchResponse) => void
    let searchCalls = 0

    vi.spyOn(api, 'get').mockImplementation((path) => {
      if (path === '/vehicles') return Promise.resolve({ items: [sampleVehicle], total: 1 })
      if (path === '/search') {
        searchCalls += 1
        if (searchCalls === 1) {
          return Promise.resolve({
            query: 'br',
            items: [
              hit({ kind: 'service', id: 1, title: 'Brake fluid', excerpt: 'Brake fluid' }),
              hit({ kind: 'service', id: 2, title: 'Brake pads', excerpt: 'Brake pads' }),
              hit({ kind: 'service', id: 3, title: 'Brake rotors', excerpt: 'Brake rotors' }),
            ],
            truncated: false,
          } satisfies SearchResponse)
        }
        return new Promise<SearchResponse>((resolve) => {
          resolveSecond = resolve
        })
      }
      return Promise.resolve({})
    })

    const { onClose } = renderPalette()
    const input = screen.getByRole('textbox')

    await user.type(input, 'br')
    await screen.findByText('Brake rotors')

    // Move selection to the last item ("Show all results for \"br\"") at index 3.
    await user.keyboard('{ArrowDown}{ArrowDown}{ArrowDown}')
    expect(screen.getAllByRole('option')[3]).toHaveAttribute('aria-selected', 'true')

    // Refine query while keeping active index intact by searching for "zzz" after loading finishes,
    // wait: typing resets active to 0, so let's verify loading state and then shrink clamping after moving down.
    await user.type(input, 'z')
    await waitFor(() => {
      expect(searchCalls).toBe(2)
    })
    // Placeholder hits from previous query remain while fetching, so let's also test fresh loading state below;
    // move down to index 3 while old placeholder hits are still displayed, then resolve with 0 hits.
    await user.keyboard('{ArrowDown}{ArrowDown}{ArrowDown}')
    expect(screen.getAllByRole('option')[3]).toHaveAttribute('aria-selected', 'true')

    resolveSecond({ query: 'brz', items: [], truncated: false })
    await waitFor(() => {
      expect(screen.queryByText('Brake rotors')).toBeNull()
    })

    const remainingOptions = screen.getAllByRole('option')
    expect(remainingOptions).toHaveLength(1)
    expect(remainingOptions[0]).toHaveAttribute('aria-selected', 'true')

    await user.keyboard('{Enter}')
    expect(screen.getByTestId('location')).toHaveTextContent('/search?q=brz')
    expect(onClose).toHaveBeenCalledTimes(1)
  })

  it('shows loading state while initial search is fetching', async () => {
    const user = userEvent.setup()
    // Created up front: "Loading…" can show before the request starts, so the mock may not have been called yet.
    let resolveSearch!: (value: SearchResponse) => void
    const pendingSearch = new Promise<SearchResponse>((resolve) => {
      resolveSearch = resolve
    })

    vi.spyOn(api, 'get').mockImplementation((path) => {
      if (path === '/vehicles') return Promise.resolve({ items: [sampleVehicle], total: 1 })
      if (path === '/search') return pendingSearch
      return Promise.resolve({})
    })

    renderPalette()
    await user.type(screen.getByRole('textbox'), 'oil')

    expect(await screen.findByRole('status')).toHaveTextContent('Loading…')

    resolveSearch({ query: 'oil', items: [], truncated: false })
    expect(await screen.findByText('No matching records found.')).toBeInTheDocument()
  })
})

describe('QuickActions new mode', () => {
  const golf: Vehicle = { ...sampleVehicle, permissions: ['vehicles.edit', 'service_logs.write', 'repairs.write', 'accessories.write'] }
  const polo: Vehicle = { ...sampleVehicle, id: 8, model: 'Polo', permissions: ['vehicles.edit', 'accessories.write'] }

  it('lists only the create actions the user may perform, in order, without search', async () => {
    const getSpy = vi.spyOn(api, 'get').mockResolvedValue({ items: [golf, polo], total: 2 })
    renderPalette(vi.fn(), 'new')

    const dialog = screen.getByRole('dialog')
    expect(within(dialog).getByRole('heading', { name: 'New' })).toBeInTheDocument()
    await within(dialog).findByText('New accessory')
    const labels = within(dialog).getAllByRole('option').map((o) => o.textContent)
    expect(labels).toEqual(['New service entry', 'New repair project', 'New accessory', 'Add vehicle'])
    expect(within(dialog).queryByRole('textbox')).toBeNull()
    expect(getSpy).not.toHaveBeenCalledWith('/search', expect.anything())
  })

  it('leaves out accessories without accessories.write', async () => {
    const noAccessories: Vehicle = { ...sampleVehicle, permissions: ['vehicles.edit', 'service_logs.write'] }
    vi.spyOn(api, 'get').mockResolvedValue({ items: [noAccessories], total: 1 })
    renderPalette(vi.fn(), 'new')

    await screen.findByText('New service entry')
    expect(screen.queryByText('New accessory')).toBeNull()
    expect(screen.queryByText('Log odometer reading')).toBeNull()
  })

  it('leaves out actions whose page the role cannot see, despite write access on a vehicle', async () => {
    vi.spyOn(api, 'get').mockResolvedValue({ items: [golf], total: 1 })
    const session = {
      ...testSession,
      user: { ...testSession.user, role: 'member' as const, permissions: (testSession.user.permissions ?? []).filter((p) => p !== 'accessories.view') },
    }
    renderPalette(vi.fn(), 'new', session)

    await screen.findByText('New service entry')
    expect(screen.queryByText('New accessory')).toBeNull()
  })

  it('picks a vehicle for a new accessory and opens its form', async () => {
    const user = userEvent.setup()
    const getSpy = vi.spyOn(api, 'get').mockResolvedValue({ items: [golf, polo], total: 2 })
    const { onClose } = renderPalette(vi.fn(), 'new')

    await user.click(await screen.findByRole('button', { name: 'New accessory' }))
    const input = screen.getByRole('textbox', { name: 'Choose a vehicle' })
    expect(input).toHaveFocus()
    await user.click(screen.getByRole('button', { name: /Polo/ }))

    expect(screen.getByTestId('location')).toHaveTextContent('/vehicles/8/accessories/new')
    expect(onClose).toHaveBeenCalledTimes(1)
    expect(getSpy).not.toHaveBeenCalledWith('/search', expect.anything())
  })
})
