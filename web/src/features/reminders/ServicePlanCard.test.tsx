import { screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter } from 'react-router'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { api } from '../../lib/api'
import { vehiclePermissions } from '../../lib/permissions'
import type { ServiceCategory, ServicePlan, Vehicle } from '../../lib/types'
import { renderWithApp } from '../../test/render'
import { ServicePlanCard } from './ServicePlanCard'

const vehicle: Vehicle = {
  id: 7, vehicle_type: 'motorcycle', make: 'Yamaha', model: 'MT-07', chassis_code: '', model_year: 2018, engine_code: '',
  vin: null, license_plate: null, hsn: null, tsn: null, displacement_cc: null, power_kw: null, power_w: null, fuel_type: 'petrol',
  current_odometer_km: 21300, odometer_unit: 'km', has_odometer: true, hour_meters: [], displacement_unit: null, power_unit: null,
  avatar_url: null, archived: false, reminder_counts: { due_soon: 0, overdue: 0 }, created_at: 'x', updated_at: 'x', permissions: [...vehiclePermissions],
}

const category = (id: number, key: string): ServiceCategory => ({
  id, builtin_key: key, custom_name: null, is_fluid: false, default_interval_km: null, default_interval_months: null, archived: false, vehicle_type: null,
})

const plan: ServicePlan = {
  items: [
    {
      id: 1, service_category_id: 1, interval_km: 15000, interval_months: 24, interval_hours: null, note: '', category_applies: true, reminder: null, parts: null,
      last_done: { service_log_id: 9, date: '2025-03-12', odometer_km: 18100, hours: null },
      next_due: { odometer_km: 33100, date: '2027-03-12', hours: null, remaining_km: 11800, remaining_days: 459, remaining_hours: null, state: 'upcoming' },
    },
    {
      id: 2, service_category_id: 3, interval_km: null, interval_months: 24, interval_hours: null, note: '', category_applies: true, reminder: null, parts: null,
      last_done: null, next_due: null,
    },
    {
      id: 3, service_category_id: 6, interval_km: 12000, interval_months: null, interval_hours: null, note: '', category_applies: true, reminder: null, parts: null,
      last_done: { service_log_id: 4, date: '2024-01-05', odometer_km: 8400, hours: null },
      next_due: { odometer_km: 20400, date: null, hours: null, remaining_km: -900, remaining_days: null, remaining_hours: null, state: 'overdue' },
    },
  ],
}

function mockApi() {
  vi.spyOn(api, 'get').mockImplementation((path: string) => {
    if (path === '/vehicles') return Promise.resolve({ items: [vehicle], total: 1 })
    if (path === '/service-categories') return Promise.resolve({ items: [category(1, 'engine_oil'), category(3, 'brake_fluid'), category(6, 'air_filter')], total: 3 })
    if (path === '/vehicles/7/service-plan') return Promise.resolve({ plan })
    return Promise.reject(new Error(`unexpected ${path}`))
  })
}

const render = () => renderWithApp(<MemoryRouter><ServicePlanCard vehicleId={7} canEdit={false} /></MemoryRouter>)
// Formatted numbers use a narrow no-break space before the unit.
const text = (el: HTMLElement | undefined) => (el?.textContent ?? '').replace(/\s/g, ' ')

beforeEach(() => { localStorage.clear() })
afterEach(() => { vi.restoreAllMocks(); localStorage.clear() })

describe('ServicePlanCard', () => {
  it('is collapsed by default and expands to the plan at a glance', async () => {
    const user = userEvent.setup()
    mockApi()
    render()
    const toggle = await screen.findByRole('button', { name: 'Show plan' })
    expect(toggle).toHaveAttribute('aria-expanded', 'false')
    expect(screen.queryByRole('list')).not.toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Open plan' })).toBeInTheDocument()

    await user.click(toggle)
    const hide = screen.getByRole('button', { name: 'Hide plan' })
    expect(hide).toHaveAttribute('aria-expanded', 'true')
    const list = screen.getByRole('list', { name: 'Service plan' })
    expect(hide).toHaveAttribute('aria-controls', list.id)
    expect(localStorage.getItem('torq.servicePlanCard.expanded')).toBe('1')

    const rows = within(list).getAllByRole('listitem')
    expect(rows).toHaveLength(3)
    expect(text(rows[0])).toContain('Engine Oil')
    expect(text(rows[0])).toContain('Every 15,000 km or 24 months, whichever comes first')
    expect(text(rows[0])).toContain('Last done 2025-03-12 at 18,100 km')
    expect(text(rows[0])).toContain('11,800 km left')

    expect(text(rows[1])).toContain('Brake Fluid')
    expect(text(rows[1])).toContain('Never done')
    expect(text(rows[1])).not.toContain('left')

    expect(text(rows[2])).toContain('Overdue')
    expect(text(rows[2])).toContain('900 km over')

    await user.click(hide)
    expect(screen.queryByRole('list')).not.toBeInTheDocument()
    expect(localStorage.getItem('torq.servicePlanCard.expanded')).toBeNull()
  })

  it('restores the expanded state from localStorage', async () => {
    localStorage.setItem('torq.servicePlanCard.expanded', '1')
    mockApi()
    render()
    expect(await screen.findByRole('button', { name: 'Hide plan' })).toHaveAttribute('aria-expanded', 'true')
    expect(screen.getByRole('list', { name: 'Service plan' })).toBeInTheDocument()
  })
})
