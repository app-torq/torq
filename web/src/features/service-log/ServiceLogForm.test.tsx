import { act, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter, Route, Routes } from 'react-router'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { api } from '../../lib/api'
import { vehiclePermissions } from '../../lib/permissions'
import type { ServiceCategory, ServiceItemDefaults, ServiceItemLast, ServiceLog, Vehicle } from '../../lib/types'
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
  last_by_axle: { front: null, rear: null, both: null },
  last_by_name: [],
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

describe('ServiceLogForm axle (#117)', () => {
  const categories = [
    category(1, 'engine_oil'),
    category(10, 'brake_pads_rotors'),
    category(20, 'tyres'),
  ]

  function setupMocks() {
    vi.spyOn(api, 'get').mockImplementation((path: string) => {
      if (path === '/vehicles') return Promise.resolve({ items: [vehicle], total: 1 })
      if (path === '/service-categories') return Promise.resolve({ items: categories, total: categories.length })
      if (path === '/vehicles/7/service-item-defaults') return Promise.resolve({ items: [] })
      return Promise.reject(new Error(`unexpected ${path}`))
    })
    return vi.spyOn(api, 'post').mockResolvedValue({ service_log: { id: 99 } })
  }

  function renderForm() {
    return renderWithApp(
      <MemoryRouter initialEntries={['/service/new?vehicle=7']}>
        <Routes>
          <Route path="/service/new" element={<ServiceLogFormPage />} />
          <Route path="/service/:id" element={<div>saved</div>} />
        </Routes>
      </MemoryRouter>,
    )
  }

  it('defaults axle to Front & rear for Tires and submits axle: both', async () => {
    const user = userEvent.setup()
    const postSpy = setupMocks()
    renderForm()

    const picker = await screen.findByRole('combobox', { name: 'Category' })
    await screen.findByRole('option', { name: 'Tires' })
    await user.type(screen.getByRole('textbox', { name: /Odometer/ }), '21500')
    await user.selectOptions(picker, 'Tires')

    const axle = screen.getByRole('combobox', { name: 'Axle' })
    expect(axle).toHaveValue('both')
    expect(screen.getByRole('button', { name: 'Split front / rear' })).toBeInTheDocument()

    await user.click(screen.getByRole('button', { name: 'Save' }))
    await screen.findByText('saved')

    expect(postSpy).toHaveBeenCalledWith('/service-logs', expect.objectContaining({
      items: [expect.objectContaining({ category_id: 20, axle: 'both' })],
    }))
  })

  it('submits axle: front when switched to Front on Brake Pads/Rotors', async () => {
    const user = userEvent.setup()
    const postSpy = setupMocks()
    renderForm()

    const picker = await screen.findByRole('combobox', { name: 'Category' })
    await screen.findByRole('option', { name: 'Brake Pads/Rotors' })
    await user.type(screen.getByRole('textbox', { name: /Odometer/ }), '21500')
    await user.selectOptions(picker, 'Brake Pads/Rotors')

    const axle = screen.getByRole('combobox', { name: 'Axle' })
    expect(axle).toHaveValue('both')
    await user.selectOptions(axle, 'front')
    expect(axle).toHaveValue('front')

    await user.click(screen.getByRole('button', { name: 'Save' }))
    await screen.findByText('saved')

    expect(postSpy).toHaveBeenCalledWith('/service-logs', expect.objectContaining({
      items: [expect.objectContaining({ category_id: 10, axle: 'front' })],
    }))
  })

  it('splits into Front and Rear items and submits distinct values for each', async () => {
    const user = userEvent.setup()
    const postSpy = setupMocks()
    renderForm()

    const picker = await screen.findByRole('combobox', { name: 'Category' })
    await screen.findByRole('option', { name: 'Tires' })
    await user.type(screen.getByRole('textbox', { name: /Odometer/ }), '21500')
    await user.selectOptions(picker, 'Tires')

    await user.click(screen.getByRole('button', { name: 'Split front / rear' }))

    const axleSelects = screen.getAllByRole('combobox', { name: 'Axle' })
    expect(axleSelects).toHaveLength(2)
    expect(axleSelects[0]).toHaveValue('front')
    expect(axleSelects[1]).toHaveValue('rear')
    expect(screen.queryByRole('button', { name: 'Split front / rear' })).toBeNull()

    const pair = (els: HTMLElement[]): [HTMLElement, HTMLElement] => {
      expect(els).toHaveLength(2)
      const [first, second] = els
      if (!first || !second) throw new Error('expected two elements')
      return [first, second]
    }
    const [frontBrand, rearBrand] = pair(screen.getAllByRole('textbox', { name: /^Brand/ }))
    const [frontSpec, rearSpec] = pair(screen.getAllByRole('textbox', { name: /^Specification used/ }))
    const [frontCost, rearCost] = pair(screen.getAllByRole('textbox', { name: /^Cost/ }))

    await user.type(frontBrand, 'Michelin')
    await user.type(frontSpec, '120/70 ZR17')
    await user.type(frontCost, '140')

    await user.type(rearBrand, 'Pirelli')
    await user.type(rearSpec, '180/55 ZR17')
    await user.type(rearCost, '185')

    await user.click(screen.getByRole('button', { name: 'Save' }))
    await screen.findByText('saved')

    expect(postSpy).toHaveBeenCalledWith('/service-logs', expect.objectContaining({
      items: [
        expect.objectContaining({ category_id: 20, axle: 'front', brand: 'Michelin', specification: '120/70 ZR17', cost_cents: 14000 }),
        expect.objectContaining({ category_id: 20, axle: 'rear', brand: 'Pirelli', specification: '180/55 ZR17', cost_cents: 18500 }),
      ],
    }))
  })

  it('hides the Axle selector and submits axle: null for non-axle categories', async () => {
    const user = userEvent.setup()
    const postSpy = setupMocks()
    renderForm()

    const picker = await screen.findByRole('combobox', { name: 'Category' })
    await screen.findByRole('option', { name: 'Engine Oil & Filter' })
    await user.type(screen.getByRole('textbox', { name: /Odometer/ }), '21500')
    await user.selectOptions(picker, 'Tires')
    expect(screen.getByRole('combobox', { name: 'Axle' })).toBeInTheDocument()

    await user.selectOptions(picker, '1')
    expect(screen.queryByRole('combobox', { name: 'Axle' })).toBeNull()

    await user.click(screen.getByRole('button', { name: 'Save' }))
    await screen.findByText('saved')

    expect(postSpy).toHaveBeenCalledWith('/service-logs', expect.objectContaining({
      items: [expect.objectContaining({ category_id: 1, axle: null })],
    }))
  })
})

describe('ServiceLogForm brake pads and rotors (#211)', () => {
  const PADS = 11
  const ROTORS = 12
  const categories = [category(1, 'engine_oil'), category(PADS, 'brake_pads'), category(ROTORS, 'brake_rotors')]
  const last = (brand: string, axle: ServiceItemLast['axle']): ServiceItemLast => ({
    brand, specification: '', quantity_ml: null, quantity_unit: null, oem_part_number: '', aftermarket_part_number: '',
    service_log_id: 3, service_date: '2026-05-01', odometer_km: 20000, odometer_recorded: true, axle, name: '',
  })

  function setup(items: ServiceItemDefaults[] = []) {
    vi.spyOn(api, 'get').mockImplementation((path: string) => {
      if (path === '/vehicles') return Promise.resolve({ items: [vehicle], total: 1 })
      if (path === '/service-categories') return Promise.resolve({ items: categories, total: categories.length })
      if (path === '/vehicles/7/service-item-defaults') return Promise.resolve({ items })
      return Promise.reject(new Error(`unexpected ${path}`))
    })
    renderWithApp(
      <MemoryRouter initialEntries={['/service/new?vehicle=7']}>
        <Routes><Route path="/service/new" element={<ServiceLogFormPage />} /></Routes>
      </MemoryRouter>,
    )
  }
  const pickers = () => screen.getAllByRole('combobox', { name: 'Category' })
  const values = (els: HTMLElement[]) => els.map((el) => (el as HTMLSelectElement).value)
  const categoryValues = () => values(pickers())
  const axleValues = () => values(screen.queryAllByRole('combobox', { name: 'Axle' }))
  const nth = <T,>(list: T[], i: number): T => {
    const el = list[i]
    if (el === undefined) throw new Error(`no element ${String(i)}`)
    return el
  }
  async function ready() {
    await screen.findByRole('option', { name: 'Brake Rotors' })
    await waitFor(() => { expect(vi.mocked(api.get)).toHaveBeenCalledWith('/vehicles/7/service-item-defaults', expect.anything()) })
  }

  it('adds a pads item for the rotors\' axle that follows the rotors', async () => {
    const user = userEvent.setup()
    setup()
    await ready()
    await user.selectOptions(nth(pickers(), 0), 'Brake Rotors')
    expect(categoryValues()).toEqual([String(ROTORS), String(PADS)])
    expect(axleValues()).toEqual(['both', 'both'])

    await user.selectOptions(nth(screen.getAllByRole('combobox', { name: 'Axle' }), 0), 'front')
    expect(axleValues()).toEqual(['front', 'front'])

    // Changing the pads' own axle ends the link.
    await user.selectOptions(nth(screen.getAllByRole('combobox', { name: 'Axle' }), 1), 'rear')
    await user.selectOptions(nth(screen.getAllByRole('combobox', { name: 'Axle' }), 0), 'both')
    expect(axleValues()).toEqual(['both', 'rear'])
  })

  it('splits the linked pads with the rotors', async () => {
    const user = userEvent.setup()
    setup()
    await ready()
    await user.selectOptions(nth(pickers(), 0), 'Brake Rotors')
    await user.click(nth(screen.getAllByRole('button', { name: 'Split front / rear' }), 0))
    expect(categoryValues()).toEqual([String(ROTORS), String(ROTORS), String(PADS), String(PADS)])
    expect(axleValues()).toEqual(['front', 'rear', 'front', 'rear'])
    // The rear pads follow the rear rotors.
    await user.click(nth(screen.getAllByRole('button', { name: 'Remove item' }), 0))
    await user.click(nth(screen.getAllByRole('button', { name: 'Remove item' }), 1))
    expect(categoryValues()).toEqual([String(ROTORS), String(PADS)])
    await user.selectOptions(nth(screen.getAllByRole('combobox', { name: 'Axle' }), 0), 'front')
    expect(axleValues()).toEqual(['front', 'front'])
  })

  it('adds no pads when the entry has pads for the axle, or for pads alone', async () => {
    const user = userEvent.setup()
    setup()
    await ready()
    await user.selectOptions(nth(pickers(), 0), 'Brake Pads')
    expect(categoryValues()).toEqual([String(PADS)])
    await user.click(screen.getByRole('button', { name: 'Add item' }))
    await user.selectOptions(nth(pickers(), 1), 'Brake Rotors')
    expect(categoryValues()).toEqual([String(PADS), String(ROTORS)])
  })

  it('removes the added pads without bringing them back', async () => {
    const user = userEvent.setup()
    setup()
    await ready()
    await user.selectOptions(nth(pickers(), 0), 'Brake Rotors')
    await user.click(nth(screen.getAllByRole('button', { name: 'Remove item' }), 1))
    expect(categoryValues()).toEqual([String(ROTORS)])
    await user.selectOptions(screen.getByRole('combobox', { name: 'Axle' }), 'front')
    expect(categoryValues()).toEqual([String(ROTORS)])
  })

  it('offers the parts used last time on the item\'s axle', async () => {
    const user = userEvent.setup()
    setup([{
      service_category_id: PADS, plan: null, last: last('TRW', 'rear'),
      last_by_axle: { front: last('Brembo', 'front'), rear: last('TRW', 'rear'), both: null },
      last_by_name: [],
    }])
    await ready()
    await user.selectOptions(nth(pickers(), 0), 'Brake Pads')
    expect(screen.queryByRole('button', { name: /^Same as last time/ })).toBeNull()
    await user.selectOptions(screen.getByRole('combobox', { name: 'Axle' }), 'front')
    await user.click(await screen.findByRole('button', { name: /^Same as last time.*Brembo/ }))
    expect(screen.getByRole('textbox', { name: /^Brand/ })).toHaveValue('Brembo')
    await user.selectOptions(screen.getByRole('combobox', { name: 'Axle' }), 'rear')
    expect(screen.getByRole('button', { name: /^Same as last time.*TRW/ })).toBeInTheDocument()
  })

  it('keeps an old entry\'s archived Brake Pads/Rotors with its axle', async () => {
    const log: ServiceLog = {
      id: 5, vehicle_id: 7, service_date: '2025-04-01', odometer_km: 20000, odometer_recorded: true, meter_readings: [], notes: '',
      extra_cost_cents: 0, extra_cost_label: '', total_cents: 0, created_at: 'x', updated_at: 'x',
      items: [{ id: 50, category_id: 10, name: '', brand: 'ATE', specification: '', quantity_ml: null, quantity_unit: null, oem_part_number: '', aftermarket_part_number: '', cost_cents: null, cost_type: 'parts', axle: 'front' }],
    }
    const all = [...categories, { ...category(10, 'brake_pads_rotors'), archived: true }]
    vi.spyOn(api, 'get').mockImplementation((path: string) => {
      if (path === '/vehicles') return Promise.resolve({ items: [vehicle], total: 1 })
      if (path === '/service-categories') return Promise.resolve({ items: all, total: all.length })
      if (path === '/service-logs/5') return Promise.resolve({ service_log: log })
      if (path === '/vehicles/7/service-item-defaults') return Promise.resolve({ items: [] })
      return Promise.reject(new Error(`unexpected ${path}`))
    })
    renderWithApp(
      <MemoryRouter initialEntries={['/service/5/edit']}>
        <Routes><Route path="/service/:id/edit" element={<ServiceLogFormPage />} /></Routes>
      </MemoryRouter>,
    )
    await screen.findByRole('option', { name: 'Brake Pads/Rotors' })
    expect(categoryValues()).toEqual(['10'])
    expect(axleValues()).toEqual(['front'])
  })
})

describe('ServiceLogForm named items (#227)', () => {
  const OIL = 1
  const categories = [category(OIL, 'engine_oil'), category(20, 'tyres')]
  const last = (brand: string, name: string): ServiceItemLast => ({
    brand, specification: '', quantity_ml: null, quantity_unit: null, oem_part_number: '', aftermarket_part_number: '',
    service_log_id: 3, service_date: '2026-05-01', odometer_km: 20000, odometer_recorded: true, axle: null, name,
  })
  const oilDefaults: ServiceItemDefaults[] = [{
    service_category_id: OIL,
    plan: { brand: 'Motul', specification: '', quantity_ml: null, quantity_unit: null, oem_part_number: '', aftermarket_part_number: '' },
    last: last('Mann', 'Oil filter'),
    last_by_axle: { front: null, rear: null, both: null },
    last_by_name: [last('Mann', 'Oil filter'), last('Castrol', 'Oil')],
  }]
  const nth = <T,>(list: T[], i: number): T => {
    const el = list[i]
    if (el === undefined) throw new Error(`no element ${String(i)}`)
    return el
  }
  const pickers = () => screen.getAllByRole('combobox', { name: 'Category' })
  const names = () => screen.getAllByRole('textbox', { name: /^Name/ })
  const brands = () => screen.getAllByRole('textbox', { name: /^Brand/ })

  function setupNew() {
    let defaultsLoaded: Promise<unknown> = Promise.resolve()
    vi.spyOn(api, 'get').mockImplementation((path: string) => {
      if (path === '/vehicles') return Promise.resolve({ items: [vehicle], total: 1 })
      if (path === '/service-categories') return Promise.resolve({ items: categories, total: categories.length })
      if (path === '/vehicles/7/service-item-defaults') return (defaultsLoaded = Promise.resolve({ items: oilDefaults }))
      return Promise.reject(new Error(`unexpected ${path}`))
    })
    const postSpy = vi.spyOn(api, 'post').mockResolvedValue({ service_log: { id: 99 } })
    renderWithApp(
      <MemoryRouter initialEntries={['/service/new?vehicle=7']}>
        <Routes>
          <Route path="/service/new" element={<ServiceLogFormPage />} />
          <Route path="/service/:id" element={<div>saved</div>} />
        </Routes>
      </MemoryRouter>,
    )
    return { postSpy, loaded: async () => {
      await screen.findByRole('option', { name: 'Engine Oil & Filter' })
      await waitFor(() => { expect(vi.mocked(api.get)).toHaveBeenCalledWith('/vehicles/7/service-item-defaults', expect.anything()) })
      await act(async () => { await defaultsLoaded })
    } }
  }

  it('saves two named items of one category; only the first gets the plan', async () => {
    const user = userEvent.setup()
    const { postSpy, loaded } = setupNew()
    await loaded()
    await user.type(screen.getByRole('textbox', { name: /Odometer/ }), '21500')
    await user.selectOptions(nth(pickers(), 0), String(OIL))
    expect(nth(brands(), 0)).toHaveValue('Motul')
    await user.type(nth(names(), 0), 'Oil')
    await user.click(screen.getByRole('button', { name: 'Add item' }))
    // The category stays on offer for the second item.
    await user.selectOptions(nth(pickers(), 1), String(OIL))
    expect(nth(brands(), 1)).toHaveValue('')
    await user.type(nth(names(), 1), 'Oil filter')

    await user.click(screen.getByRole('button', { name: 'Save' }))
    await screen.findByText('saved')
    expect(postSpy).toHaveBeenCalledWith('/service-logs', expect.objectContaining({
      items: [
        expect.objectContaining({ category_id: OIL, name: 'Oil', brand: 'Motul' }),
        expect.objectContaining({ category_id: OIL, name: 'Oil filter', brand: '' }),
      ],
    }))
  })

  it('offers the last item of the same name', async () => {
    const user = userEvent.setup()
    const { loaded } = setupNew()
    await loaded()
    await user.selectOptions(nth(pickers(), 0), String(OIL))
    await user.type(nth(names(), 0), 'oil')
    await user.click(await screen.findByRole('button', { name: /^Same as last time.*Castrol/ }))
    await user.clear(nth(names(), 0))
    await user.type(nth(names(), 0), 'Drain plug gasket')
    expect(screen.queryByRole('button', { name: /^Same as last time/ })).toBeNull()
  })

  it('flags a name used twice in one category without sending the entry', async () => {
    const user = userEvent.setup()
    const { postSpy, loaded } = setupNew()
    await loaded()
    await user.type(screen.getByRole('textbox', { name: /Odometer/ }), '21500')
    await user.selectOptions(nth(pickers(), 0), String(OIL))
    await user.type(nth(names(), 0), 'Oil')
    await user.click(screen.getByRole('button', { name: 'Add item' }))
    await user.selectOptions(nth(pickers(), 1), String(OIL))
    await user.type(nth(names(), 1), ' oil ')

    await user.click(screen.getByRole('button', { name: 'Save' }))
    expect(await screen.findByText(/Another item of this category has this name/)).toBeInTheDocument()
    expect(nth(names(), 1)).toHaveAttribute('aria-invalid', 'true')
    expect(nth(names(), 0)).toHaveAttribute('aria-invalid', 'false')
    expect(postSpy).not.toHaveBeenCalled()
  })

  it('loads the stored names and sends them back', async () => {
    const user = userEvent.setup()
    const item = { brand: '', specification: '', quantity_ml: null, quantity_unit: null, oem_part_number: '', aftermarket_part_number: '', cost_cents: null, cost_type: 'parts' as const, axle: null }
    const log: ServiceLog = {
      id: 5, vehicle_id: 7, service_date: '2025-04-01', odometer_km: 20000, odometer_recorded: true, meter_readings: [], notes: '',
      extra_cost_cents: 0, extra_cost_label: '', total_cents: 0, created_at: 'x', updated_at: 'x',
      items: [{ ...item, id: 50, category_id: OIL, name: 'Oil' }, { ...item, id: 51, category_id: OIL, name: 'Oil filter' }],
    }
    vi.spyOn(api, 'get').mockImplementation((path: string) => {
      if (path === '/vehicles') return Promise.resolve({ items: [vehicle], total: 1 })
      if (path === '/service-categories') return Promise.resolve({ items: categories, total: categories.length })
      if (path === '/service-logs/5') return Promise.resolve({ service_log: log })
      if (path === '/vehicles/7/service-item-defaults') return Promise.resolve({ items: [] })
      return Promise.reject(new Error(`unexpected ${path}`))
    })
    const putSpy = vi.spyOn(api, 'put').mockResolvedValue({ service_log: { id: 5 } })
    renderWithApp(
      <MemoryRouter initialEntries={['/service/5/edit']}>
        <Routes>
          <Route path="/service/:id/edit" element={<ServiceLogFormPage />} />
          <Route path="/service/:id" element={<div>saved</div>} />
        </Routes>
      </MemoryRouter>,
    )
    await screen.findAllByRole('option', { name: 'Engine Oil & Filter' })
    expect(names().map((el) => (el as HTMLInputElement).value)).toEqual(['Oil', 'Oil filter'])
    await user.click(screen.getByRole('button', { name: 'Save' }))
    await screen.findByText('saved')
    expect(putSpy).toHaveBeenCalledWith('/service-logs/5', expect.objectContaining({
      items: [expect.objectContaining({ id: 50, name: 'Oil' }), expect.objectContaining({ id: 51, name: 'Oil filter' })],
    }))
  })
})
