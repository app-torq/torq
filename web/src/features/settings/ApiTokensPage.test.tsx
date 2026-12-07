import { afterEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithApp, testSession } from '../../test/render'
import type { APIToken, Vehicle } from '../../lib/types'
import { ApiTokensPage } from './ApiTokensPage'

function jsonResponse(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  })
}

function makeVehicle(overrides: Partial<Vehicle> & Pick<Vehicle, 'id' | 'make' | 'model'>): Vehicle {
  return {
    vehicle_type: 'car',
    chassis_code: '',
    model_year: 2020,
    engine_code: '',
    vin: null,
    license_plate: null,
    hsn: null,
    tsn: null,
    displacement_cc: null,
    power_kw: null,
    power_w: null,
    fuel_type: null,
    current_odometer_km: 10000,
    odometer_unit: 'km',
    has_odometer: true,
    hour_meters: [],
    displacement_unit: null,
    power_unit: null,
    avatar_url: null,
    archived: false,
    reminder_counts: { due_soon: 0, overdue: 0 },
    created_at: '2026-01-01T00:00:00Z',
    updated_at: '2026-01-01T00:00:00Z',
    permissions: [],
    ...overrides,
  }
}

function makeToken(overrides: Partial<APIToken> & Pick<APIToken, 'id' | 'name'>): APIToken {
  return {
    prefix: 'torq_pat_abc1234',
    scopes: ['readings:write'],
    all_vehicles: true,
    vehicle_ids: [],
    expires_at: null,
    created_at: '2026-11-01T10:00:00Z',
    last_used_at: null,
    last_used_ip: '',
    ...overrides,
  }
}

afterEach(() => {
  vi.restoreAllMocks()
})

describe('ApiTokensPage', () => {
  it('shows only a notice in demo mode and never fetches tokens', () => {
    const fetchSpy = vi.spyOn(globalThis, 'fetch')
    renderWithApp(<ApiTokensPage />, {
      ...testSession,
      instance: { ...testSession.instance, demo_mode: true },
    })
    expect(screen.getByRole('status')).toHaveTextContent('not available in the demo')
    expect(screen.queryByRole('button', { name: /create token/i })).toBeNull()
    expect(screen.queryByRole('table')).toBeNull()
    expect(fetchSpy).not.toHaveBeenCalled()
  })

  it('renders empty state when the user has no tokens', async () => {
    vi.spyOn(globalThis, 'fetch').mockResolvedValue(jsonResponse({ items: [], total: 0 }))
    renderWithApp(<ApiTokensPage />)
    expect(await screen.findByText('No API tokens yet.')).toBeInTheDocument()
  })

  it('renders token metadata including scopes, vehicle scope, last used, and expired badge', async () => {
    const tokens: APIToken[] = [
      makeToken({
        id: 1,
        name: 'Home Assistant',
        prefix: 'torq_pat_ha12345',
        scopes: ['readings:write', 'vehicles:read'],
        all_vehicles: true,
        last_used_at: '2026-11-30T10:00:00Z',
        last_used_ip: '192.168.1.42',
        expires_at: null,
      }),
      makeToken({
        id: 2,
        name: 'Old Script',
        prefix: 'torq_pat_old9999',
        scopes: ['reminders:read'],
        all_vehicles: false,
        vehicle_ids: [10, 99],
        last_used_at: null,
        expires_at: '2020-01-01T23:59:59Z',
      }),
      makeToken({
        id: 3,
        name: 'Unassigned Scope',
        prefix: 'torq_pat_none000',
        scopes: ['vehicles:read'],
        all_vehicles: false,
        vehicle_ids: [],
        expires_at: '2099-01-01T23:59:59Z',
      }),
    ]
    const vehicles: Vehicle[] = [
      makeVehicle({ id: 10, make: 'BMW', model: 'E46' }),
    ]

    vi.spyOn(globalThis, 'fetch').mockImplementation((input) => {
      const url = typeof input === 'string' ? input : input instanceof Request ? input.url : ''
      if (url.endsWith('/api/v1/me/api-tokens')) return Promise.resolve(jsonResponse({ items: tokens, total: tokens.length }))
      if (url.includes('/api/v1/vehicles')) return Promise.resolve(jsonResponse({ items: vehicles, total: vehicles.length }))
      return Promise.resolve(jsonResponse({}, 404))
    })

    renderWithApp(<ApiTokensPage />)

    expect(await screen.findByText('Home Assistant')).toBeInTheDocument()
    expect(screen.getByText('torq_pat_ha12345…')).toBeInTheDocument()
    expect(screen.getByText('All vehicles')).toBeInTheDocument()
    expect(screen.getByText('192.168.1.42')).toBeInTheDocument()
    expect(screen.getByText('Never')).toBeInTheDocument()

    expect(screen.getByText('Old Script')).toBeInTheDocument()
    expect(screen.getByText('torq_pat_old9999…')).toBeInTheDocument()
    expect(screen.getAllByText('Never used')).toHaveLength(2)
    expect(screen.getByText('Expired')).toBeInTheDocument()
    expect(await screen.findByText('BMW E46, #99')).toBeInTheDocument()

    expect(screen.getByText('Unassigned Scope')).toBeInTheDocument()
    expect(screen.getByText('No vehicles')).toBeInTheDocument()
    expect(screen.getByText('2099-01-01')).toBeInTheDocument()
    expect(screen.getAllByText('Write readings')).toHaveLength(1)
    expect(screen.getAllByText('Read reminders')).toHaveLength(1)
    expect(screen.getAllByText('Read vehicles')).toHaveLength(2)
  })

  it('creates a scoped token, displays the secret once, copies it, and dismisses the banner', async () => {
    const user = userEvent.setup()
    const writeText = vi.fn().mockResolvedValue(undefined)
    Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true })

    let tokens: APIToken[] = []
    const vehicles: Vehicle[] = [
      makeVehicle({ id: 5, make: 'Porsche', model: '944', archived: false }),
      makeVehicle({ id: 6, make: 'Honda', model: 'CBR', archived: true }),
    ]
    let postedBody: unknown = null

    vi.spyOn(globalThis, 'fetch').mockImplementation((input, init) => {
      const url = typeof input === 'string' ? input : input instanceof Request ? input.url : ''
      const method = init?.method ?? 'GET'
      if (url.endsWith('/api/v1/me/api-tokens') && method === 'GET') {
        return Promise.resolve(jsonResponse({ items: tokens, total: tokens.length }))
      }
      if (url.includes('/api/v1/vehicles') && method === 'GET') {
        return Promise.resolve(jsonResponse({ items: vehicles, total: vehicles.length }))
      }
      if (url.endsWith('/api/v1/me/api-tokens') && method === 'POST') {
        postedBody = typeof init?.body === 'string' ? JSON.parse(init.body) : null
        const createdToken = makeToken({
          id: 42,
          name: 'Garage Sync',
          prefix: 'torq_pat_xyz7890',
          scopes: ['readings:write', 'vehicles:read'],
          all_vehicles: false,
          vehicle_ids: [5],
          expires_at: '2027-06-15T23:59:59Z',
        })
        tokens = [createdToken]
        return Promise.resolve(jsonResponse({
          api_token: createdToken,
          token: 'torq_pat_xyz7890_secret_value',
        }, 201))
      }
      return Promise.resolve(jsonResponse({}, 404))
    })

    renderWithApp(<ApiTokensPage />)
    await screen.findByText('No API tokens yet.')

    await user.click(screen.getByRole('button', { name: /create token/i }))
    const dialog = screen.getByRole('dialog')

    await user.type(within(dialog).getByLabelText(/name/i), 'Garage Sync')
    await user.click(within(dialog).getByLabelText(/write readings/i))
    await user.click(within(dialog).getByLabelText(/read vehicles/i))
    await user.click(within(dialog).getByLabelText(/selected vehicles/i))

    expect(await within(dialog).findByText('Porsche 944')).toBeInTheDocument()
    expect(within(dialog).getByText('Honda CBR')).toBeInTheDocument()
    expect(within(dialog).getByText('Archived')).toBeInTheDocument()

    await user.click(within(dialog).getByLabelText('Porsche 944'))
    await user.selectOptions(within(dialog).getByLabelText(/expiration/i), 'custom')
    const dateInput = within(dialog).getByLabelText(/expiration date/i)
    fireEvent.change(dateInput, { target: { value: '2027-06-15' } })

    await user.click(within(dialog).getByRole('button', { name: 'Create' }))

    await waitFor(() => {
      expect(postedBody).toEqual({
        name: 'Garage Sync',
        scopes: ['readings:write', 'vehicles:read'],
        all_vehicles: false,
        vehicle_ids: [5],
        expires_at: '2027-06-15T23:59:59Z',
      })
    })

    expect(await screen.findByText('torq_pat_xyz7890_secret_value')).toBeInTheDocument()
    expect(screen.getByText(/you won’t be able to see it again/i)).toBeInTheDocument()

    await user.click(screen.getByRole('button', { name: /copy/i }))
    expect(writeText).toHaveBeenCalledWith('torq_pat_xyz7890_secret_value')
    expect(await screen.findByRole('button', { name: /copied/i })).toBeInTheDocument()

    await user.click(screen.getByRole('button', { name: /done/i }))
    expect(screen.queryByText('torq_pat_xyz7890_secret_value')).toBeNull()
    expect(await screen.findByText('Garage Sync')).toBeInTheDocument()
  })

  it('revokes a token after confirming in the dialog', async () => {
    const user = userEvent.setup()
    let tokens: APIToken[] = [
      makeToken({ id: 7, name: 'CI Runner', prefix: 'torq_pat_ci12345' }),
    ]
    const deletedUrls: string[] = []

    vi.spyOn(globalThis, 'fetch').mockImplementation((input, init) => {
      const url = typeof input === 'string' ? input : input instanceof Request ? input.url : ''
      const method = init?.method ?? 'GET'
      if (url.endsWith('/api/v1/me/api-tokens') && method === 'GET') {
        return Promise.resolve(jsonResponse({ items: tokens, total: tokens.length }))
      }
      if (url.endsWith('/api/v1/me/api-tokens/7') && method === 'DELETE') {
        deletedUrls.push(url)
        tokens = []
        return Promise.resolve(new Response(null, { status: 204 }))
      }
      return Promise.resolve(jsonResponse({}, 404))
    })

    renderWithApp(<ApiTokensPage />)
    expect(await screen.findByText('CI Runner')).toBeInTheDocument()

    await user.click(screen.getByRole('button', { name: 'Revoke' }))
    const confirm = screen.getByRole('dialog')
    expect(within(confirm).getByText(/revoke ci runner\?/i)).toBeInTheDocument()

    await user.click(within(confirm).getByRole('button', { name: 'Revoke' }))

    await waitFor(() => {
      expect(deletedUrls).toHaveLength(1)
    })
    expect(await screen.findByText('No API tokens yet.')).toBeInTheDocument()
  })
})
