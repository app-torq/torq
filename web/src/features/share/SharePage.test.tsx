import { afterEach, describe, expect, it, vi } from 'vitest'
import { screen } from '@testing-library/react'
import i18n from '../../i18n'
import { renderWithApp } from '../../test/render'
import type { PublicVehicleRecord } from '../../lib/types'
import { SharePage, shareToken } from './SharePage'

const record: PublicVehicleRecord = {
  vehicle: {
    vehicle_type: 'car', make: 'Volkswagen', model: 'Golf', chassis_code: 'Mk7', model_year: 2015, engine_code: 'CJZA',
    hsn: null, tsn: null, displacement_cc: 1197, power_kw: 77, power_w: 77000, fuel_type: 'petrol', has_odometer: true,
    current_odometer_km: 120000, odometer_unit: 'km', displacement_unit: null, power_unit: null, hour_meters: [],
    license_plate: null, vin: null, photo_url: null,
  },
  accessories: [],
  service_logs: [{
    service_date: '2026-03-01', odometer_km: 118000, odometer_recorded: true, meter_readings: [],
    items: [{ category: 'Engine oil', name: 'Oil', brand: 'Castrol', specification: '5W-30', quantity_ml: 4000, quantity_unit: 'L', oem_part_number: '', aftermarket_part_number: '', cost_cents: null }],
    extra_cost_cents: null, extra_cost_label: '', total_cents: null,
  }],
  repairs: [],
  reminders: [{
    name: 'Engine oil', state: 'overdue', trigger: 'km', next_due_date: null, next_due_km: 119000, next_due_hours: null,
    remaining_days: null, remaining_km: -1000, remaining_hours: null, hour_meter: null,
  }],
  specs: { engine_oil_spec: 'VW 504 00', engine_oil_capacity_ml: 4000 },
  spec_entries: [{ label: 'Wiper blades', value: '600/400 mm' }],
  formats: {
    date_format: 'YYYY-MM-DD', number_format: 'point', time_format: '24h', currency_code: 'EUR', power_unit: 'kw',
    distance_unit: 'km', volume_unit: 'l', torque_unit: 'nm', pressure_unit: 'bar', displacement_unit: 'cc', length_unit: 'mm',
  },
  branding: { name: 'Garage Nord', logo_url: null },
}

function respond(status: number, body: unknown) {
  return vi.spyOn(globalThis, 'fetch').mockResolvedValue(new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } }))
}

afterEach(() => {
  vi.restoreAllMocks()
  void i18n.changeLanguage('en')
})

describe('SharePage', () => {
  it('reads the token from the path', () => {
    expect(shareToken('/s/abc-DEF_123')).toBe('abc-DEF_123')
    expect(shareToken('/s/%ZZ')).toBe('%ZZ')
  })

  it('offers the PDF in the page language', async () => {
    respond(200, record)
    vi.spyOn(navigator, 'languages', 'get').mockReturnValue(['de-DE', 'de'])
    renderWithApp(<SharePage token="tok" />)
    const link = await screen.findByRole('link', { name: 'PDF herunterladen' })
    expect(link.getAttribute('href')).toBe('/api/v1/shared/tok/pdf?lang=de')
  })

  it('shows the record without costs, plate or VIN when they are left out', async () => {
    const fetchSpy = respond(200, record)
    renderWithApp(<SharePage token="tok" />)
    expect(await screen.findByRole('heading', { name: 'Volkswagen Golf' })).toBeInTheDocument()
    expect(fetchSpy.mock.calls[0]?.[0]).toBe('/api/v1/shared/tok')
    expect(screen.getByText('Garage Nord')).toBeInTheDocument()
    expect(screen.getByText('Overdue')).toBeInTheDocument()
    expect(screen.getByText(/Engine oil – Oil · Castrol · 5W-30/)).toBeInTheDocument()
    expect(screen.getByText('Wiper blades: 600/400 mm')).toBeInTheDocument()
    expect(screen.getByText(/VW 504 00/)).toBeInTheDocument()
    expect(screen.queryByText('License plate')).toBeNull()
    expect(screen.queryByText('VIN')).toBeNull()
    expect(screen.queryByText(/€/)).toBeNull()
    expect(screen.getByRole('link', { name: 'Sign in to torq' })).toHaveAttribute('href', '/')
  })

  it('shows costs, plate and the app link when the record has them', async () => {
    respond(200, {
      ...record,
      vehicle_id: 7,
      vehicle: { ...record.vehicle, license_plate: 'HH-AB 123', vin: 'WVWZZZAUZFW000001' },
      service_logs: record.service_logs.map((l) => ({ ...l, total_cents: 8990 })),
    })
    renderWithApp(<SharePage token="tok" />)
    expect(await screen.findByText('HH-AB 123')).toBeInTheDocument()
    expect(screen.getByText('WVWZZZAUZFW000001')).toBeInTheDocument()
    expect(screen.getByText(/89\.90/)).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Open in torq' })).toHaveAttribute('href', '/vehicles/7')
  })

  it('shows the not-found page for an unknown link', async () => {
    respond(404, { error: { code: 'not_found' } })
    renderWithApp(<SharePage token="nope" />)
    expect(await screen.findByRole('heading', { name: 'Link not found' })).toBeInTheDocument()
  })

  it('follows a German browser language', async () => {
    vi.spyOn(navigator, 'languages', 'get').mockReturnValue(['de-DE', 'de'])
    respond(200, record)
    renderWithApp(<SharePage token="tok" />)
    expect(await screen.findByText('Wartungsnachweis')).toBeInTheDocument()
    expect(screen.getByText('Wartungshistorie')).toBeInTheDocument()
  })

  it('shows tyre sets and swaps when included without costs or notes', async () => {
    respond(200, {
      ...record,
      tyre_sets: [
        {
          id: 5,
          name: 'Winter 17"',
          season: 'winter',
          brand: 'Continental',
          model: 'WinterContact TS 870',
          size_front: '205/55 R16',
          size_rear: '205/55 R16',
          dot_front: '3524',
          dot_rear: '3524',
          wheel_details: '6.5Jx16 steel',
          storage_location: 'Basement',
          purchase_date: '2024-10-15',
          retired: false,
          mounted: false,
          mounted_axle: null,
          distance_km: 8200,
          latest_tread: {
            measured_on: '2026-03-20',
            min_depth_mm: 6.5,
            front_left_mm: 6.8,
            front_right_mm: 6.7,
            rear_left_mm: 6.5,
            rear_right_mm: 6.6,
            front_mm: null,
            rear_mm: null,
          },
        },
      ],
      tyre_swaps: [
        {
          mounted_set_id: 5,
          mounted_set_name: 'Winter 17"',
          unmounted_set_id: 4,
          unmounted_set_name: 'Summer 18"',
          axle: 'front',
          swapped_on: '2025-11-01',
          odometer_km: 115000,
          hours: null,
        },
      ],
    })
    renderWithApp(<SharePage token="tok" />)
    expect(await screen.findByRole('heading', { name: 'Tyre and wheel sets' })).toBeInTheDocument()
    expect(screen.getByText('Winter 17" · Continental WinterContact TS 870 · Winter · Stored')).toBeInTheDocument()
    expect(screen.getByText(/205\/55 R16/)).toBeInTheDocument()
    expect(screen.getByText(/DOT 3524/)).toBeInTheDocument()
    expect(screen.getByText(/8,200 km driven/)).toBeInTheDocument()
    expect(screen.getByText(/Latest tread \(2026-03-20\): FL 6\.8 mm · FR 6\.7 mm · RL 6\.5 mm · RR 6\.6 mm/)).toBeInTheDocument()
    expect(screen.getByRole('heading', { name: 'Tyre swaps' })).toBeInTheDocument()
    expect(screen.getByText('2025-11-01 · 115,000 km')).toBeInTheDocument()
    expect(screen.getByText('Mounted: Winter 17" · Unmounted: Summer 18" · Front axle')).toBeInTheDocument()
    expect(screen.queryByText(/€/)).toBeNull()
  })

  it('shows the spare wheel in the reader\'s pressure unit', async () => {
    respond(200, {
      ...record,
      formats: { ...record.formats, pressure_unit: 'psi' },
      spare_wheel: {
        kind: 'full_size', brand: '', model: '', size: '205/55 R16', dot: '', tread_mm: null, wheel_type: 'alloy', wheel_size: '',
        location: 'underneath', pressure_bar: 2.5, max_speed_kmh: null, purchase_date: null, last_checked_on: null,
      },
    })
    renderWithApp(<SharePage token="tok" />)
    expect(await screen.findByRole('heading', { name: 'Spare wheel' })).toBeInTheDocument()
    expect(screen.getByText('Full-size spare')).toBeInTheDocument()
    expect(screen.getByText('Size: 205/55 R16 · Wheel: Alloy wheel · Location: Under the vehicle · Pressure: 36.3 psi')).toBeInTheDocument()
  })

  it('shows "no spare wheel" for kind none', async () => {
    respond(200, {
      ...record,
      spare_wheel: {
        kind: 'none', brand: '', model: '', size: '', dot: '', tread_mm: null, wheel_type: null, wheel_size: '',
        location: null, pressure_bar: null, max_speed_kmh: null, purchase_date: null, last_checked_on: null,
      },
    })
    renderWithApp(<SharePage token="tok" />)
    expect(await screen.findByText('No spare wheel (repair kit or run-flat tyres)')).toBeInTheDocument()
  })

  it('shows completed repair projects with symptom, cause and part costs when included', async () => {
    respond(200, {
      ...record,
      repairs: [{
        title: 'Replace water pump', completed_on: '2026-02-10', odometer_km: 117500, odometer_recorded: true, meter_readings: [],
        symptom: 'Coolant loss', root_cause: 'Leaking pump seal',
        parts: [
          { name: 'Water pump', oem_part_number: '04E121600', aftermarket_brand: 'INA', aftermarket_part_number: '538 0360 10', quantity: 1, unit_cost_cents: 12000 },
          { name: 'Gasket', oem_part_number: '', aftermarket_brand: '', aftermarket_part_number: '', quantity: 2, unit_cost_cents: 250 },
        ],
        parts_total_cents: 12500,
      }],
    })
    renderWithApp(<SharePage token="tok" />)
    expect(await screen.findByRole('heading', { name: 'Repair projects' })).toBeInTheDocument()
    expect(screen.getByText('2026-02-10 · 117,500 km · Replace water pump')).toBeInTheDocument()
    expect(screen.getByText(/125\.00/)).toBeInTheDocument()
    expect(screen.getByText('Symptom:')).toBeInTheDocument()
    expect(screen.getByText('Coolant loss')).toBeInTheDocument()
    expect(screen.getByText('Cause:')).toBeInTheDocument()
    expect(screen.getByText('Leaking pump seal')).toBeInTheDocument()
    expect(screen.getByText(/^1 × Water pump · 04E121600 \/ INA 538 0360 10 · €120\.00$/)).toBeInTheDocument()
    expect(screen.getByText(/^2 × Gasket · €5\.00$/)).toBeInTheDocument()
  })

  it('shows repair projects without symptom, cause or costs when they are left out', async () => {
    respond(200, {
      ...record,
      repairs: [{
        title: 'Replace water pump', completed_on: '2026-02-10', odometer_km: 117500, odometer_recorded: true, meter_readings: [],
        symptom: null, root_cause: null,
        parts: [{ name: 'Water pump', oem_part_number: '04E121600', aftermarket_brand: '', aftermarket_part_number: '', quantity: 1, unit_cost_cents: null }],
        parts_total_cents: null,
      }],
    })
    renderWithApp(<SharePage token="tok" />)
    expect(await screen.findByText('2026-02-10 · 117,500 km · Replace water pump')).toBeInTheDocument()
    expect(screen.getByText('1 × Water pump · 04E121600')).toBeInTheDocument()
    expect(screen.queryByText('Symptom:')).toBeNull()
    expect(screen.queryByText('Cause:')).toBeNull()
    expect(screen.queryByText(/€/)).toBeNull()
  })

  it('leaves out the repair section and photo when the record has none', async () => {
    respond(200, record)
    renderWithApp(<SharePage token="tok" />)
    expect(await screen.findByRole('heading', { name: 'Volkswagen Golf' })).toBeInTheDocument()
    expect(screen.queryByRole('heading', { name: 'Repair projects' })).toBeNull()
    expect(screen.queryByRole('img', { name: 'Volkswagen Golf' })).toBeNull()
  })

  it('shows the vehicle photo when it is shared', async () => {
    respond(200, { ...record, vehicle: { ...record.vehicle, photo_url: '/api/v1/shared/tok/photo' } })
    renderWithApp(<SharePage token="tok" />)
    expect(await screen.findByRole('img', { name: 'Volkswagen Golf' })).toHaveAttribute('src', '/api/v1/shared/tok/photo')
  })
})
