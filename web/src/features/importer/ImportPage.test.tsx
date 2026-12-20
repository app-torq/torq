import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter, Route, Routes } from 'react-router'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { api } from '../../lib/api'
import { vehiclePermissions } from '../../lib/permissions'
import type {
  BatchImportPreview,
  BatchImportRequest,
  ImportResult,
  ServiceCategory,
  TorqImportPreview,
  Vehicle,
} from '../../lib/types'
import { renderWithApp, testSession } from '../../test/render'
import { ImportPage } from './ImportPage'
import { buildZip } from './testZip'

const vehicleMi: Vehicle = {
  id: 7,
  vehicle_type: 'car',
  make: 'BMW',
  model: '325i',
  chassis_code: 'E46',
  model_year: 2003,
  engine_code: 'M54B25',
  vin: null,
  license_plate: null,
  hsn: null,
  tsn: null,
  displacement_cc: 2494,
  power_kw: 141,
  power_w: 141000,
  fuel_type: 'petrol',
  current_odometer_km: 160000,
  odometer_unit: 'mi',
  has_odometer: true,
  hour_meters: [],
  displacement_unit: null,
  power_unit: null,
  avatar_url: null,
  archived: false,
  reminder_counts: { due_soon: 0, overdue: 0 },
  created_at: '2026-01-01T00:00:00Z',
  updated_at: '2026-01-01T00:00:00Z',
  permissions: [...vehiclePermissions],
}

const categories: ServiceCategory[] = [
  {
    id: 1,
    builtin_key: 'engine_oil',
    custom_name: null,
    is_fluid: true,
    default_interval_km: 10000,
    default_interval_months: 12,
    archived: false,
    vehicle_type: null,
  },
  {
    id: 2,
    builtin_key: 'other',
    custom_name: null,
    is_fluid: false,
    default_interval_km: null,
    default_interval_months: null,
    archived: false,
    vehicle_type: null,
  },
]

function mockBaseGets(vehicle: Vehicle = vehicleMi) {
  return vi.spyOn(api, 'get').mockImplementation((path: string) => {
    if (path === '/vehicles') return Promise.resolve({ items: [vehicle], total: 1 })
    if (path === '/service-categories') return Promise.resolve({ items: categories, total: categories.length })
    return Promise.reject(new Error(`unexpected GET ${path}`))
  })
}

function renderImport(initialEntry = '/import', session = testSession) {
  return renderWithApp(
    <MemoryRouter initialEntries={[initialEntry]}>
      <Routes>
        <Route path="/import" element={<ImportPage />} />
        <Route path="/vehicles/:id/import" element={<ImportPage />} />
      </Routes>
    </MemoryRouter>,
    session,
  )
}

afterEach(() => {
  vi.restoreAllMocks()
})

describe('ImportPage', () => {
  it('previews and commits a torq JSON export with warnings and result link', async () => {
    const user = userEvent.setup()
    mockBaseGets()

    const previewResponse: TorqImportPreview = {
      schema: 'torq.vehicle-history/v1',
      vehicle: {
        vehicle_type: 'car',
        make: 'Mazda',
        model: 'MX-5',
        chassis_code: 'NB',
        model_year: 2001,
        engine_code: 'BP-ZE',
        current_odometer_km: 125000,
        odometer_unit: 'km',
        has_odometer: true,
        hour_meters_count: 0,
      },
      counts: {
        specs_populated: 4,
        spec_entries: 2,
        service_plan: 3,
        service_logs: 5,
        repairs: 1,
        accessories: 2,
        attachments_skipped: 3,
        fill_ups: 4,
      },
      categories: [
        { source_name: 'Engine Oil & Filter', resolved_name: 'Engine Oil & Filter', action: 'matched' },
        { source_name: 'Rustproofing', resolved_name: 'Rustproofing', action: 'will_create' },
      ],
      warnings: ['import.attachments_not_restored', 'import.fuel_logging_not_restored'],
    }

    const commitResponse: ImportResult = {
      vehicle_id: 42,
      created: {
        vehicle: 1,
        spec_entries: 2,
        service_plan: 3,
        service_logs: 5,
        repairs: 1,
        accessories: 2,
      },
      odometer_updated_to_km: null,
    }

    const postSpy = vi.spyOn(api, 'post').mockImplementation((path: string) => {
      if (path === '/import/torq/preview') return Promise.resolve(previewResponse)
      if (path === '/import/torq') return Promise.resolve(commitResponse)
      return Promise.reject(new Error(`unexpected POST ${path}`))
    })

    renderImport('/import')

    const torqDoc = {
      schema: 'torq.vehicle-history/v1',
      vehicle: { make: 'Mazda', model: 'MX-5' },
    }
    const file = new File([JSON.stringify(torqDoc)], 'mx5-export.json', { type: 'application/json' })
    const input = screen.getByLabelText('Export file')
    await user.upload(input, file)

    expect(await screen.findByText('Mazda')).toBeInTheDocument()
    expect(screen.getByText('MX-5')).toBeInTheDocument()
    expect(
      screen.getByText('Attachments are not included in JSON exports and were not restored.'),
    ).toBeInTheDocument()
    expect(screen.getByText('Attachments not restored')).toBeInTheDocument()
    expect(screen.getByText(/Fuel logging was on for the exported vehicle/)).toBeInTheDocument()
    expect(screen.getByText('Fill-ups').nextElementSibling).toHaveTextContent('4')
    expect(screen.getAllByText('Rustproofing')).toHaveLength(2)
    expect(screen.getByText('Will create')).toBeInTheDocument()

    await user.click(screen.getByRole('button', { name: 'Confirm import' }))

    await waitFor(() => {
      expect(postSpy).toHaveBeenCalledWith('/import/torq', torqDoc)
    })

    expect(await screen.findByText('Import complete')).toBeInTheDocument()
    const openLink = screen.getByRole('link', { name: 'Open vehicle' })
    expect(openLink).toHaveAttribute('href', '/vehicles/42')
  })

  it('previews the torq JSON inside a handover package', async () => {
    const user = userEvent.setup()
    mockBaseGets()

    const previewResponse: TorqImportPreview = {
      schema: 'torq.vehicle-history/v1',
      vehicle: {
        vehicle_type: 'car',
        make: 'Volkswagen',
        model: 'Golf',
        chassis_code: '',
        model_year: 2012,
        engine_code: '',
        current_odometer_km: 98000,
        odometer_unit: 'km',
        has_odometer: true,
        hour_meters_count: 0,
      },
      counts: {
        specs_populated: 0,
        spec_entries: 0,
        service_plan: 1,
        service_logs: 2,
        repairs: 0,
        accessories: 0,
        attachments_skipped: 2,
      },
      categories: [],
      warnings: [],
    }
    const postSpy = vi.spyOn(api, 'post').mockImplementation((path: string) => {
      if (path === '/import/torq/preview') return Promise.resolve(previewResponse)
      return Promise.reject(new Error(`unexpected POST ${path}`))
    })

    renderImport('/import')

    const torqDoc = { schema: 'torq.vehicle-history/v1', vehicle: { make: 'Volkswagen', model: 'Golf' } }
    const zip = await buildZip([
      { name: 'manuals/owner.pdf', data: '%PDF-1.4' },
      { name: 'golf-history.json', data: JSON.stringify(torqDoc), deflate: true },
      { name: 'golf-handover.pdf', data: '%PDF-1.4' },
    ])
    const file = new File([zip], 'golf-handover.zip', { type: 'application/zip' })
    await user.upload(screen.getByLabelText('Export file'), file)

    expect(await screen.findByText('Volkswagen')).toBeInTheDocument()
    expect(screen.getByText('Attachments not restored').nextElementSibling).toHaveTextContent('2')
    expect(postSpy).toHaveBeenCalledWith('/import/torq/preview', torqDoc)
  })

  it('says when a ZIP has no torq history file', async () => {
    const user = userEvent.setup()
    mockBaseGets()
    const postSpy = vi.spyOn(api, 'post')

    renderImport('/import')

    const zip = await buildZip([{ name: 'photos/a.json', data: '{}' }])
    await user.upload(screen.getByLabelText('Export file'), new File([zip], 'other.zip', { type: 'application/zip' }))

    expect(await screen.findByText(/This ZIP file has no torq history file/)).toBeInTheDocument()
    expect(postSpy).not.toHaveBeenCalled()
  })

  it('converts LubeLogger Service CSV miles to km, skips duplicates, switches row type, and commits', async () => {
    const user = userEvent.setup()
    mockBaseGets()

    const previewPayloads: BatchImportRequest[] = []
    const commitPayloads: BatchImportRequest[] = []

    vi.spyOn(api, 'post').mockImplementation((path: string, body?: unknown) => {
      if (path === '/vehicles/7/import/preview') {
        const req = body as BatchImportRequest
        previewPayloads.push(req)
        const duplicates = req.services.some((s) => s.row_index === 1)
          ? [{ kind: 'service' as const, row_index: 1, reason: 'import.duplicate_entry' }]
          : []
        const preview: BatchImportPreview = {
          valid_counts: {
            service_logs: req.services.length,
            repairs: req.repairs.length,
            accessories: req.accessories.length,
          },
          duplicates,
          errors: [],
          odometer_update_km: 162544,
        }
        return Promise.resolve(preview)
      }
      if (path === '/vehicles/7/import') {
        const req = body as BatchImportRequest
        commitPayloads.push(req)
        const res: ImportResult = {
          vehicle_id: 7,
          created: {
            vehicle: 0,
            spec_entries: 0,
            service_plan: 0,
            service_logs: req.services.length,
            repairs: req.repairs.length,
            accessories: req.accessories.length,
          },
          odometer_updated_to_km: 162544,
        }
        return Promise.resolve(res)
      }
      return Promise.reject(new Error(`unexpected POST ${path}`))
    })

    renderImport('/vehicles/7/import')

    await waitFor(() => {
      expect(screen.getByRole('combobox', { name: 'Target vehicle' })).toHaveValue('7')
    })

    const csvText = [
      'Date,Odometer,Description,Cost,Notes',
      '03/15/2024,100000,Engine Oil & Filter,$85.50,Liqui Moly 5W-30',
      '04/01/2024,101000,Alternator belt,$120.00,Continental',
    ].join('\n')
    const csvFile = new File([csvText], 'service.csv', { type: 'text/csv' })
    await user.upload(screen.getByLabelText('Export file'), csvFile)

    // 100,000 mi -> 160,934 km; 101,000 mi -> 162,544 km.
    await waitFor(() => {
      expect(previewPayloads.length).toBeGreaterThanOrEqual(1)
    })
    expect(previewPayloads[0]?.services).toHaveLength(2)
    expect(previewPayloads[0]?.services[0]).toMatchObject({
      row_index: 1,
      odometer_km: 160934,
      service_date: '2024-03-15',
    })
    expect(previewPayloads[0]?.services[1]).toMatchObject({
      row_index: 2,
      odometer_km: 162544,
      service_date: '2024-04-01',
    })

    expect(await screen.findByText('Duplicate')).toBeInTheDocument()
    expect(screen.getByText(/Vehicle odometer will update to/)).toBeInTheDocument()

    // Skip all duplicates (row 1).
    await user.click(screen.getByRole('button', { name: 'Skip all duplicates' }))

    // Switch row 2 from Service Logbook to Self-Repair Log.
    await user.selectOptions(screen.getByRole('combobox', { name: 'Type 2' }), 'repair')

    await waitFor(() => {
      const latest = previewPayloads[previewPayloads.length - 1]
      expect(latest?.services).toHaveLength(0)
      expect(latest?.repairs).toHaveLength(1)
    })
    const latestPreview = previewPayloads[previewPayloads.length - 1]
    expect(latestPreview?.repairs[0]).toMatchObject({
      row_index: 2,
      title: 'Alternator belt',
      completed_on: '2024-04-01',
      odometer_km: 162544,
    })

    await user.click(screen.getByRole('button', { name: 'Confirm import' }))

    await waitFor(() => {
      expect(commitPayloads).toHaveLength(1)
    })
    expect(commitPayloads[0]?.services).toEqual([])
    expect(commitPayloads[0]?.accessories).toEqual([])
    expect(commitPayloads[0]?.repairs[0]).toMatchObject({
      row_index: 2,
      title: 'Alternator belt',
    })

    expect(await screen.findByText('Import complete')).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Open vehicle' })).toHaveAttribute('href', '/vehicles/7')
  })

  it('imports a LubeLogger Fuel CSV as fill-ups in the chosen unit and switches fuel logging on', async () => {
    const user = userEvent.setup()
    mockBaseGets()

    const previewPayloads: BatchImportRequest[] = []
    const commitPayloads: BatchImportRequest[] = []
    vi.spyOn(api, 'post').mockImplementation((path: string, body?: unknown) => {
      const req = body as BatchImportRequest
      if (path === '/vehicles/7/import/preview') {
        previewPayloads.push(req)
        const preview: BatchImportPreview = {
          valid_counts: { service_logs: 0, repairs: 0, accessories: 0, fill_ups: req.fill_ups?.length ?? 0 },
          duplicates: [],
          errors: [],
          odometer_update_km: null,
          fuel_logging_will_enable: true,
        }
        return Promise.resolve(preview)
      }
      if (path === '/vehicles/7/import') {
        commitPayloads.push(req)
        const res: ImportResult = {
          vehicle_id: 7,
          created: { vehicle: 0, spec_entries: 0, service_plan: 0, service_logs: 0, repairs: 0, accessories: 0, fill_ups: 1 },
          odometer_updated_to_km: null,
          fuel_logging_enabled: true,
        }
        return Promise.resolve(res)
      }
      return Promise.reject(new Error(`unexpected POST ${path}`))
    })

    renderImport('/vehicles/7/import')
    await waitFor(() => {
      expect(screen.getByRole('combobox', { name: 'Target vehicle' })).toHaveValue('7')
    })

    const fuelCsv = [
      'Date,Odometer,FuelConsumed,Cost,IsFillToFull,MissedFuelUp,Notes',
      '05/12/2024,100000,12.5,$45.00,True,False,Shell',
    ].join('\n')
    await user.upload(screen.getByLabelText('Export file'), new File([fuelCsv], 'fuel.csv', { type: 'text/csv' }))

    expect(await screen.findByText('Fuel logging is off for this vehicle. Importing switches it on.')).toBeInTheDocument()
    expect(screen.queryByText(/are skipped on purpose/)).not.toBeInTheDocument()
    expect(screen.getByRole('combobox', { name: 'Type 1' })).toHaveValue('fill_up')

    const unitSelect = screen.getByRole('combobox', { name: 'Amounts are in' })
    expect(unitSelect).toHaveValue('l')
    await waitFor(() => {
      expect(previewPayloads.at(-1)?.fill_ups?.[0]).toMatchObject({ volume_ml: 12500 })
    })

    await user.selectOptions(unitSelect, 'gal_us')
    await waitFor(() => {
      expect(previewPayloads.at(-1)?.fill_ups?.[0]).toMatchObject({
        row_index: 1,
        fill_date: '2024-05-12',
        odometer_km: 160934,
        volume_ml: 47318,
        total_cost_cents: 4500,
        full_tank: true,
        missed_previous: false,
        notes: 'Shell',
      })
    })
    expect(previewPayloads.at(-1)?.services).toEqual([])

    await user.click(screen.getByRole('button', { name: 'Confirm import' }))
    await waitFor(() => {
      expect(commitPayloads).toHaveLength(1)
    })
    expect(commitPayloads[0]?.fill_ups).toHaveLength(1)
    expect(await screen.findByText('Import complete')).toBeInTheDocument()
    expect(screen.getByText('Fuel logging was switched on for this vehicle.')).toBeInTheDocument()
  })

  it('skips fill-ups when fuel logging is off and the user may not switch it on', async () => {
    const user = userEvent.setup()
    mockBaseGets({ ...vehicleMi, fuel_logging: false, permissions: vehiclePermissions.filter((p) => p !== 'fuel_logging.manage') })
    const postSpy = vi.spyOn(api, 'post')

    renderImport('/vehicles/7/import')
    await waitFor(() => {
      expect(screen.getByRole('combobox', { name: 'Target vehicle' })).toHaveValue('7')
    })

    const fuelCsv = 'Date,Odometer,FuelConsumed,Cost\n2024-05-12,100000,40,70.00'
    await user.upload(screen.getByLabelText('Export file'), new File([fuelCsv], 'fuel.csv', { type: 'text/csv' }))

    expect(
      await screen.findByText('Fuel logging is off for this vehicle and you may not switch it on, so the fuel records are skipped.'),
    ).toBeInTheDocument()
    expect(screen.getByText('Fuel skipped')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Confirm import' })).toBeDisabled()
    expect(postSpy).not.toHaveBeenCalled()
  })

  it('skips fill-ups for a vehicle the user may not add fill-ups to', async () => {
    const user = userEvent.setup()
    mockBaseGets({ ...vehicleMi, fuel_logging: true, permissions: ['service_logs.write'] })
    vi.spyOn(api, 'post')

    renderImport('/vehicles/7/import')
    await waitFor(() => {
      expect(screen.getByRole('combobox', { name: 'Target vehicle' })).toHaveValue('7')
    })

    const fuelCsv = 'Date,Odometer,FuelConsumed,Cost\n2024-05-12,100000,40,70.00'
    await user.upload(screen.getByLabelText('Export file'), new File([fuelCsv], 'fuel.csv', { type: 'text/csv' }))

    expect(
      await screen.findByText('You may not add fill-ups to this vehicle, so the fuel records are skipped.'),
    ).toBeInTheDocument()
    expect(screen.queryByText('Fuel logging is off for this vehicle. Importing switches it on.')).not.toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Confirm import' })).toBeDisabled()
  })

  it('needs no switch for a vehicle with fuel logging on', async () => {
    const user = userEvent.setup()
    mockBaseGets({ ...vehicleMi, fuel_logging: true })
    vi.spyOn(api, 'post').mockResolvedValue({
      valid_counts: { service_logs: 0, repairs: 0, accessories: 0, fill_ups: 1 },
      duplicates: [],
      errors: [],
      odometer_update_km: null,
      fuel_logging_will_enable: false,
    } satisfies BatchImportPreview)

    renderImport('/vehicles/7/import')
    await waitFor(() => {
      expect(screen.getByRole('combobox', { name: 'Target vehicle' })).toHaveValue('7')
    })

    const fuelCsv = 'Date,Odometer,FuelConsumed,Cost\n2024-05-12,100000,40,70.00'
    await user.upload(screen.getByLabelText('Export file'), new File([fuelCsv], 'fuel.csv', { type: 'text/csv' }))

    expect(await screen.findByRole('combobox', { name: 'Amounts are in' })).toBeInTheDocument()
    await waitFor(() => {
      expect(screen.getByRole('button', { name: 'Confirm import' })).toBeEnabled()
    })
    expect(screen.queryByText(/Fuel logging is off/)).not.toBeInTheDocument()
  })

  it('shows demo notice and disables Confirm when demo mode is active', async () => {
    const user = userEvent.setup()
    mockBaseGets()
    vi.spyOn(api, 'post').mockResolvedValue({
      schema: 'torq.vehicle-history/v1',
      vehicle: {
        vehicle_type: 'car',
        make: 'VW',
        model: 'Golf',
        chassis_code: 'IV',
        model_year: 2002,
        engine_code: 'AGU',
        current_odometer_km: 190000,
        odometer_unit: 'km',
        has_odometer: true,
        hour_meters_count: 0,
      },
      counts: {
        specs_populated: 0,
        spec_entries: 0,
        service_plan: 0,
        service_logs: 1,
        repairs: 0,
        accessories: 0,
        attachments_skipped: 0,
      },
      categories: [],
      warnings: [],
    } satisfies TorqImportPreview)

    renderImport('/import', {
      ...testSession,
      instance: { ...testSession.instance, demo_mode: true },
    })

    expect(screen.getByText('Imports are disabled in demo mode.')).toBeInTheDocument()

    await user.upload(
      screen.getByLabelText('Export file'),
      new File([JSON.stringify({ schema: 'torq.vehicle-history/v1' })], 'golf.json', { type: 'application/json' }),
    )

    expect(await screen.findByText('Golf')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Confirm import' })).toBeDisabled()
  })
})
