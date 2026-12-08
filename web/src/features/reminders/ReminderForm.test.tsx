import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { api } from '../../lib/api'
import { vehiclePermissions } from '../../lib/permissions'
import type { DistanceUnit, ServiceCategory, ServicePlan, Vehicle } from '../../lib/types'
import { renderWithApp } from '../../test/render'
import { ReminderForm } from './ReminderForm'

function vehicle(unit: DistanceUnit): Vehicle {
  return {
    id: 7, vehicle_type: 'motorcycle', make: 'Yamaha', model: 'MT-07', chassis_code: '', model_year: 2018, engine_code: '',
    vin: null, license_plate: null, hsn: null, tsn: null, displacement_cc: null, power_kw: null, power_w: null, fuel_type: 'petrol',
    current_odometer_km: 21300, odometer_unit: unit, has_odometer: true, hour_meters: [], displacement_unit: null, power_unit: null,
    avatar_url: null, archived: false, reminder_counts: { due_soon: 0, overdue: 0 }, created_at: 'x', updated_at: 'x', permissions: [...vehiclePermissions],
  }
}

const category = (id: number, key: string, km: number | null, months: number | null): ServiceCategory => ({
  id, builtin_key: key, custom_name: null, is_fluid: false, default_interval_km: km, default_interval_months: months, archived: false, vehicle_type: null,
})

const plan: ServicePlan = {
  items: [{ id: 1, service_category_id: 6, interval_km: 12000, interval_months: null, interval_hours: null, note: '', category_applies: true, reminder: null, parts: null, last_done: null, next_due: null }],
}

function mockApi(unit: DistanceUnit) {
  vi.spyOn(api, 'get').mockImplementation((path: string) => {
    if (path === '/vehicles') return Promise.resolve({ items: [vehicle(unit)], total: 1 })
    if (path === '/service-categories') return Promise.resolve({ items: [category(6, 'air_filter', 30000, 24), category(3, 'brake_fluid', null, 24)], total: 2 })
    if (path === '/vehicles/7/service-plan') return Promise.resolve({ plan })
    return Promise.reject(new Error(`unexpected ${path}`))
  })
  return vi.spyOn(api, 'post').mockResolvedValue({})
}

afterEach(() => { vi.restoreAllMocks() })

describe('ReminderForm prefill', () => {
  it('takes the interval from the service plan instead of the category default', async () => {
    const user = userEvent.setup()
    const post = mockApi('km')
    renderWithApp(<ReminderForm reminder={null} vehicleId={7} onClose={() => undefined} />)
    const picker = await screen.findByRole('combobox', { name: 'Service category' })
    await screen.findByRole('option', { name: 'Air Filter' })
    await waitFor(() => { expect(vi.mocked(api.get)).toHaveBeenCalledWith('/vehicles/7/service-plan') })
    await user.selectOptions(picker, 'Air Filter')
    expect(screen.getAllByRole('textbox', { name: /^Every/ })[0]).toHaveValue('12000')
    expect(screen.getAllByRole('textbox', { name: /^Every/ })[1]).toHaveValue('')

    await user.click(within(screen.getByRole('dialog')).getByRole('button', { name: 'Save' }))
    await waitFor(() => { expect(post).toHaveBeenCalledTimes(1) })
    expect(post.mock.calls[0]?.[1]).toMatchObject({ service_category_id: 6, interval_km: 12000, interval_months: null })
  })

  it('uses the category default without a plan item', async () => {
    const user = userEvent.setup()
    mockApi('km')
    renderWithApp(<ReminderForm reminder={null} vehicleId={7} onClose={() => undefined} />)
    const picker = await screen.findByRole('combobox', { name: 'Service category' })
    await screen.findByRole('option', { name: 'Brake Fluid' })
    await user.selectOptions(picker, 'Brake Fluid')
    expect(screen.getAllByRole('textbox', { name: /^Every/ })[0]).toHaveValue('')
    expect(screen.getAllByRole('textbox', { name: /^Every/ })[1]).toHaveValue('24')
  })

  it('shows the plan distance in miles and saves its km unchanged', async () => {
    const user = userEvent.setup()
    const post = mockApi('mi')
    renderWithApp(<ReminderForm reminder={null} vehicleId={7} onClose={() => undefined} />)
    const picker = await screen.findByRole('combobox', { name: 'Service category' })
    await screen.findByRole('option', { name: 'Air Filter' })
    await waitFor(() => { expect(vi.mocked(api.get)).toHaveBeenCalledWith('/vehicles/7/service-plan') })
    await user.selectOptions(picker, 'Air Filter')
    expect(screen.getAllByRole('textbox', { name: /^Every/ })[0]).toHaveValue('7456')
    await user.click(within(screen.getByRole('dialog')).getByRole('button', { name: 'Save' }))
    await waitFor(() => { expect(post).toHaveBeenCalledTimes(1) })
    expect(post.mock.calls[0]?.[1]).toMatchObject({ interval_km: 12000 })
  })
})
