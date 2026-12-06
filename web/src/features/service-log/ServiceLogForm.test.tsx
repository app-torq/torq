import { act, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter, Route, Routes } from 'react-router'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { api } from '../../lib/api'
import { vehiclePermissions } from '../../lib/permissions'
import type { ServiceCategory, ServiceItemDefaults, Vehicle } from '../../lib/types'
import { renderWithApp } from '../../test/render'
import { ServiceLogFormPage } from './ServiceLogForm'

const vehicle: Vehicle = {
  id: 7, vehicle_type: 'motorcycle', make: 'Yamaha', model: 'MT-07', chassis_code: '', model_year: 2018, engine_code: '',
  vin: null, license_plate: null, hsn: null, tsn: null, displacement_cc: null, power_kw: null, power_w: null, fuel_type: 'petrol',
  current_odometer_km: 21300, odometer_unit: 'km', has_odometer: true, hour_meters: [], displacement_unit: null, power_unit: null,
  avatar_url: null, archived: false, reminder_counts: { due_soon: 0, overdue: 0 }, created_at: 'x', updated_at: 'x', permissions: [...vehiclePermissions],
}

const category = (id: number, key: string): ServiceCategory => ({
  id, builtin_key: key, custom_name: null, is_fluid: false, default_interval_km: null, default_interval_months: null, archived: false, vehicle_type: null,
})

const defaults: ServiceItemDefaults[] = [{
  service_category_id: 6,
  plan: { brand: 'Hiflo', specification: '', quantity_ml: null, quantity_unit: null, oem_part_number: '', aftermarket_part_number: 'HF204' },
  last: null,
}]

afterEach(() => { vi.restoreAllMocks() })

describe('ServiceLogForm plan fill', () => {
  it('fills the plan parts when a category is chosen and undoes the fill', async () => {
    const user = userEvent.setup()
    let defaultsLoaded: Promise<unknown> = Promise.resolve()
    vi.spyOn(api, 'get').mockImplementation((path: string) => {
      if (path === '/vehicles') return Promise.resolve({ items: [vehicle], total: 1 })
      if (path === '/service-categories') return Promise.resolve({ items: [category(6, 'cabin_filter'), category(3, 'air_filter')], total: 2 })
      if (path === '/vehicles/7/service-item-defaults') return (defaultsLoaded = Promise.resolve({ items: defaults }))
      return Promise.reject(new Error(`unexpected ${path}`))
    })
    renderWithApp(
      <MemoryRouter initialEntries={['/service/new?vehicle=7']}>
        <Routes><Route path="/service/new" element={<ServiceLogFormPage />} /></Routes>
      </MemoryRouter>,
    )
    const picker = await screen.findByRole('combobox', { name: 'Category' })
    await screen.findByRole('option', { name: 'Cabin Filter' })
    await waitFor(() => { expect(vi.mocked(api.get)).toHaveBeenCalledWith('/vehicles/7/service-item-defaults', expect.anything()) })
    // The fill needs the defaults loaded, not just requested.
    await act(async () => { await defaultsLoaded })
    await user.type(screen.getByRole('textbox', { name: /^Specification used/ }), 'own')
    await user.selectOptions(picker, 'Cabin Filter')

    expect(await screen.findByText('Filled in from the service plan')).toBeInTheDocument()
    expect(screen.getByRole('textbox', { name: /^Brand/ })).toHaveValue('Hiflo')
    expect(screen.getByRole('textbox', { name: /^Aftermarket part number/ })).toHaveValue('HF204')
    expect(screen.getByRole('textbox', { name: /^Specification used/ })).toHaveValue('own')

    await user.click(screen.getByRole('button', { name: 'Undo' }))
    expect(screen.getByRole('textbox', { name: /^Brand/ })).toHaveValue('')
    expect(screen.getByRole('textbox', { name: /^Aftermarket part number/ })).toHaveValue('')
    expect(screen.getByRole('textbox', { name: /^Specification used/ })).toHaveValue('own')
    expect(screen.queryByText('Filled in from the service plan')).toBeNull()

    // A category without plan parts fills nothing.
    await user.selectOptions(picker, 'Air Filter')
    expect(screen.getByRole('textbox', { name: /^Brand/ })).toHaveValue('')
    expect(screen.queryByText('Filled in from the service plan')).toBeNull()
  })
})
