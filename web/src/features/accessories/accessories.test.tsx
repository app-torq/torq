import { afterEach, describe, expect, it, vi } from 'vitest'
import { screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter, Outlet, Route, Routes } from 'react-router'
import type { ReactNode } from 'react'
import type { Accessory, Permission, Vehicle } from '../../lib/types'
import { renderWithApp, testSession } from '../../test/render'
import { AccessoriesTab } from './AccessoriesTab'
import { AccessoryForm } from './AccessoryFormPage'

function vehicle(permissions: Permission[]): Vehicle {
  return {
    id: 4, vehicle_type: 'car', make: 'Land Rover', model: 'Defender', chassis_code: '', model_year: null, engine_code: '',
    vin: null, license_plate: null, hsn: null, tsn: null, displacement_cc: null, power_kw: null, power_w: null, fuel_type: null,
    current_odometer_km: 84000, odometer_unit: 'km', has_odometer: true, hour_meters: [], displacement_unit: null, power_unit: null,
    avatar_url: null, archived: false, reminder_counts: { due_soon: 0, overdue: 0 }, created_at: 'x', updated_at: 'x', permissions,
  }
}

function accessory(p: Partial<Accessory>): Accessory {
  return {
    id: 1, vehicle_id: 4, name: 'Tow bar', manufacturer: 'Westfalia', model: '', part_number: '', supplier: '', purchased_on: null,
    installed_on: '2026-03-15', removed_on: null, warranty_until: null, warranty_expired: false, installed_odometer_km: 84000,
    installed_hours: null, part_cost_cents: 45000, installation_cost_cents: 20000, total_cents: 65000, refund_cents: null,
    removed_odometer_km: null, removed_hours: null, notes: '', created_at: 'x', updated_at: 'x', ...p,
  }
}

function json(body: unknown, status = 200) {
  return new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } })
}

function inVehicle(v: Vehicle, ui: ReactNode, session = testSession) {
  return renderWithApp(
    <MemoryRouter>
      <Routes>
        <Route element={<Outlet context={v} />}>
          <Route path="*" element={ui} />
        </Route>
      </Routes>
    </MemoryRouter>,
    session,
  )
}

afterEach(() => { vi.restoreAllMocks() })

describe('AccessoriesTab', () => {
  it('groups fitted and removed accessories, shows the total and expired warranties', async () => {
    vi.spyOn(globalThis, 'fetch').mockResolvedValue(json({
      total_cents: 145000,
      items: [
        accessory({ warranty_until: '2028-03-15' }),
        accessory({ id: 2, name: 'Winter wheels', manufacturer: '', installed_on: '2025-04-01', removed_on: '2026-10-01', warranty_until: '2026-01-01', warranty_expired: true, total_cents: 80000 }),
      ],
    }))
    inVehicle(vehicle(['accessories.write']), <AccessoriesTab />)
    expect(await screen.findByTestId('accessories-total')).toHaveTextContent('1,450.00')
    const fitted = screen.getByRole('region', { name: 'Fitted' })
    expect(within(fitted).getByText('Tow bar')).toBeInTheDocument()
    expect(within(fitted).getByText('Warranty until 2028-03-15')).toBeInTheDocument()
    const removed = screen.getByRole('region', { name: 'Removed' })
    expect(within(removed).getByText('Winter wheels')).toBeInTheDocument()
    expect(within(removed).getByText('Warranty ended 2026-01-01')).toBeInTheDocument()
    expect(screen.getByRole('link', { name: /Add accessory/ })).toHaveAttribute('href', '/vehicles/4/accessories/new')
  })

  it('offers no add button without the permission and hides money without costs.view', async () => {
    vi.spyOn(globalThis, 'fetch').mockResolvedValue(json({ total_cents: 0, items: [accessory({ part_cost_cents: null, installation_cost_cents: null, total_cents: 0 })] }))
    const session = { ...testSession, user: { ...testSession.user, role: 'member' as const, permissions: ['accessories.view' as Permission] } }
    inVehicle(vehicle([]), <AccessoriesTab />, session)
    expect(await screen.findByText('Tow bar')).toBeInTheDocument()
    expect(screen.queryByTestId('accessories-total')).toBeNull()
    expect(screen.queryByRole('link', { name: /Add accessory/ })).toBeNull()
  })
})

describe('AccessoryForm', () => {
  it('sends metric values, cents and nulls for empty fields', async () => {
    const fetchSpy = vi.spyOn(globalThis, 'fetch').mockResolvedValue(json({ accessory: accessory({}) }, 201))
    inVehicle(vehicle(['accessories.write']), <AccessoryForm vehicle={vehicle(['accessories.write'])} />)
    await userEvent.type(screen.getByLabelText('Name'), 'Tow bar')
    await userEvent.clear(screen.getByLabelText('Fitted on'))
    await userEvent.type(screen.getByLabelText('Fitted on'), '2026-03-15')
    await userEvent.type(screen.getByLabelText(/Odometer when fitted/), '84000')
    await userEvent.type(screen.getByLabelText(/Part cost/), '450')
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))
    const post = fetchSpy.mock.calls.find(([, init]) => init?.method === 'POST')
    expect(post?.[0]).toBe('/api/v1/vehicles/4/accessories')
    expect(JSON.parse(post?.[1]?.body as string)).toMatchObject({
      name: 'Tow bar', installed_on: '2026-03-15', installed_odometer_km: 84000, part_cost_cents: 45000,
      installation_cost_cents: null, purchased_on: null, removed_on: null, warranty_until: null, installed_hours: null,
      refund_cents: null, removed_odometer_km: null, removed_hours: null,
    })
  })

  it('asks for the removal details once a removal date is set (#79)', async () => {
    const fetchSpy = vi.spyOn(globalThis, 'fetch').mockResolvedValue(json({ accessory: accessory({}) }))
    inVehicle(vehicle(['accessories.write']), <AccessoryForm vehicle={vehicle(['accessories.write'])} accessory={accessory({})} />)
    expect(screen.queryByLabelText(/Amount received back/)).toBeNull()
    await userEvent.type(screen.getByLabelText(/Removed on/), '2026-10-01')
    await userEvent.type(screen.getByLabelText(/Odometer when removed/), '91000')
    await userEvent.type(screen.getByLabelText(/Amount received back/), '150')
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))
    const put = fetchSpy.mock.calls.find(([, init]) => init?.method === 'PUT')
    expect(JSON.parse(put?.[1]?.body as string)).toMatchObject({ removed_on: '2026-10-01', removed_odometer_km: 91000, refund_cents: 15000 })
  })

  it('leaves the amount out for a role without costs, so the stored one stays', async () => {
    const fetchSpy = vi.spyOn(globalThis, 'fetch').mockResolvedValue(json({ accessory: accessory({}) }))
    const session = { ...testSession, user: { ...testSession.user, role: 'member' as const, permissions: (testSession.user.permissions ?? []).filter((p) => p !== 'costs.view') } }
    inVehicle(vehicle(['accessories.write']), <AccessoryForm vehicle={vehicle(['accessories.write'])} accessory={accessory({ removed_on: '2026-10-01' })} />, session)
    expect(screen.queryByLabelText(/Amount received back/)).toBeNull()
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))
    const put = fetchSpy.mock.calls.find(([, init]) => init?.method === 'PUT')
    expect(JSON.parse(put?.[1]?.body as string)).not.toHaveProperty('refund_cents')
  })
})
