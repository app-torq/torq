import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { api } from '../../lib/api'
import type { VehicleSpecs } from '../../lib/types'
import { renderWithApp, testSession } from '../../test/render'
import { SpecsEditDialog } from './SpecSheet'

const specs: VehicleSpecs = {
  engine_oil_viscosity: '', engine_oil_spec: 'MB 229.31', engine_oil_capacity_ml: null,
  transmission_fluid_spec: '', transmission_fluid_capacity_ml: null,
  differential_fluid_spec: '', differential_fluid_capacity_ml: null,
  brake_fluid_spec: '', brake_fluid_capacity_ml: null,
  coolant_spec: '', coolant_capacity_ml: null,
  wheel_lug_torque_nm: null, tire_pressure_front_bar: null, tire_pressure_rear_bar: null,
  tire_pressure_front_max_bar: null, tire_pressure_rear_max_bar: null,
  meta: {},
  motorcycle: {
    final_drive: null, sprocket_front_teeth: null, sprocket_rear_teeth: null, chain_size: '', chain_links: null,
    fork_oil_spec: '', fork_oil_capacity_ml: null, valve_clearance_intake_min_mm: null, valve_clearance_intake_max_mm: null,
    valve_clearance_exhaust_min_mm: null, valve_clearance_exhaust_max_mm: null,
  },
  parts: {
    tire_size_front: '', tire_size_rear: '', spark_plug_type: 'NGK BKR6E', spark_plug_gap_min_mm: null, spark_plug_gap_max_mm: null,
    spark_plug_count: null, oil_filter_part_number: '',
  },
  suspension: {
    preload_front: '', preload_rear: '', compression_front_clicks: null, compression_rear_clicks: null,
    rebound_front_clicks: null, rebound_rear_clicks: null, sag_front_mm: null, sag_rear_mm: null,
  },
}

const withAutofill = { ...testSession, instance: { ...testSession.instance, spec_autofill: true } }

afterEach(() => { vi.restoreAllMocks() })

describe('SpecsEditDialog auto-fill', () => {
  it('fills empty fields with source links, marks manual changes and saves both on Save', async () => {
    const user = userEvent.setup()
    vi.spyOn(api, 'post').mockResolvedValue({
      fields: {
        engine_oil_viscosity: { value: '5W-30', source_url: 'https://www.carwiki.de/w203', source_name: 'carwiki.de' },
        engine_oil_spec: { value: 'MB 229.51', source_url: 'https://www.carwiki.de/w203', source_name: 'carwiki.de' },
        engine_oil_capacity_l: { value: 6.5, source_url: 'https://www.liqui-moly.com/oel', source_name: 'liqui-moly.com' },
        differential_fluid_spec: { value: null, source_url: null, source_name: null },
        tire_pressure_front_bar: { value: 2.2, value_max: 2.4, source_url: 'https://www.tpressure.com/w203', source_name: 'tpressure.com' },
      },
    })
    const put = vi.spyOn(api, 'put').mockResolvedValue({})
    renderWithApp(<SpecsEditDialog vehicleId={7} specs={specs} onClose={() => undefined} />, withAutofill)

    await user.click(screen.getByRole('button', { name: 'Look up data automatically' }))
    await screen.findByText(/3 values found and filled in, 1 kept/)
    expect(screen.getByRole('textbox', { name: 'Tire pressure front' })).toHaveValue('2.2')
    expect(screen.getByRole('textbox', { name: 'Tire pressure front, up to' })).toHaveValue('2.4')

    const viscosity = screen.getByRole('textbox', { name: 'Viscosity' })
    expect(viscosity).toHaveValue('5W-30')
    expect(screen.getAllByRole('textbox', { name: 'Specification / approval' })[0]).toHaveValue('MB 229.31')
    const link = screen.getByRole('link', { name: /Filled automatically, source: liqui-moly.com/ })
    expect(link).toHaveAttribute('href', 'https://www.liqui-moly.com/oel')
    expect(link).toHaveAttribute('target', '_blank')
    expect(link).toHaveAttribute('rel', 'noopener noreferrer')
    expect(link).toHaveTextContent('Auto · liqui-moly.com')

    await user.clear(viscosity)
    await user.type(viscosity, '0W-30')
    expect(screen.getByText('Adjusted manually')).toBeInTheDocument()
    expect(screen.queryByRole('link', { name: /source: carwiki.de/ })).toBeNull()
    expect(screen.getByRole('link', { name: /source: liqui-moly.com/ })).toBeInTheDocument()

    await user.click(within(screen.getByRole('dialog')).getByRole('button', { name: 'Save' }))
    await waitFor(() => { expect(put).toHaveBeenCalledTimes(1) })
    const [path, body] = put.mock.calls[0] as [string, Record<string, unknown>]
    expect(path).toBe('/vehicles/7/specs')
    expect(body).toMatchObject({
      engine_oil_viscosity: '0W-30', engine_oil_spec: 'MB 229.31', engine_oil_capacity_ml: 6500,
      meta: {
        engine_oil_viscosity: { is_auto: false },
        engine_oil_capacity_ml: { is_auto: true, source_url: 'https://www.liqui-moly.com/oel', source_name: 'liqui-moly.com' },
      },
    })
  })

  it('explains that the lookup is not set up', () => {
    renderWithApp(<SpecsEditDialog vehicleId={7} specs={specs} onClose={() => undefined} />)
    expect(screen.getByRole('button', { name: 'Look up data automatically' })).toBeDisabled()
    expect(screen.getByText(/needs to set GEMINI_API_KEY and TAVILY_API_KEY/)).toBeInTheDocument()
  })
})

describe('SpecsEditDialog for motorcycles', () => {
  it('shows chain data for chain drive and final drive oil for shaft drive, never the lug nut torque', async () => {
    const user = userEvent.setup()
    const put = vi.spyOn(api, 'put').mockResolvedValue({})
    renderWithApp(<SpecsEditDialog vehicleId={7} specs={specs} motorcycle onClose={() => undefined} />)

    expect(screen.queryByRole('textbox', { name: 'Wheel lug torque' })).toBeNull()
    expect(screen.queryByText('Differential fluid')).toBeNull()
    // No drive set yet: chain fields are offered.
    expect(screen.getByRole('textbox', { name: 'Chain links' })).toBeInTheDocument()

    await user.selectOptions(screen.getByRole('combobox', { name: 'Final drive' }), 'shaft')
    expect(screen.queryByRole('textbox', { name: 'Chain links' })).toBeNull()
    expect(screen.getByText('Final drive oil')).toBeInTheDocument()

    await user.type(screen.getByRole('textbox', { name: 'Intake' }), '0.1')
    await user.click(within(screen.getByRole('dialog')).getByRole('button', { name: 'Save' }))
    await waitFor(() => { expect(put).toHaveBeenCalledTimes(1) })
    const [, body] = put.mock.calls[0] as [string, Record<string, unknown>]
    expect(body.motorcycle).toMatchObject({ final_drive: 'shaft', valve_clearance_intake_min_mm: 0.1 })
  })

  it('leaves the car dialog as it was', () => {
    renderWithApp(<SpecsEditDialog vehicleId={7} specs={specs} onClose={() => undefined} />)
    expect(screen.getByText('Differential fluid')).toBeInTheDocument()
    expect(screen.queryByRole('combobox', { name: 'Final drive' })).toBeNull()
  })
})

describe('SpecsEditDialog parts and suspension', () => {
  it('offers tyres, plugs and oil filter on a car, but no suspension', async () => {
    const user = userEvent.setup()
    const put = vi.spyOn(api, 'put').mockResolvedValue({})
    renderWithApp(<SpecsEditDialog vehicleId={7} specs={specs} fuelType="petrol" onClose={() => undefined} />)
    expect(screen.queryByText('Suspension')).toBeNull()
    expect(screen.getByRole('textbox', { name: 'Spark plug type' })).toHaveValue('NGK BKR6E')
    await user.type(screen.getByRole('textbox', { name: 'Front tire' }), '225/45 R17 94W')
    await user.type(screen.getByRole('textbox', { name: 'Oil filter part number' }), 'A 611 180 00 09')
    await user.click(within(screen.getByRole('dialog')).getByRole('button', { name: 'Save' }))
    await waitFor(() => { expect(put).toHaveBeenCalledTimes(1) })
    const [, body] = put.mock.calls[0] as [string, Record<string, unknown>]
    expect(body.parts).toMatchObject({ tire_size_front: '225/45 R17 94W', oil_filter_part_number: 'A 611 180 00 09', spark_plug_type: 'NGK BKR6E' })
  })

  it('hides the spark plugs of a diesel without clearing them', async () => {
    const user = userEvent.setup()
    const put = vi.spyOn(api, 'put').mockResolvedValue({})
    renderWithApp(<SpecsEditDialog vehicleId={7} specs={specs} fuelType="diesel" onClose={() => undefined} />)
    expect(screen.queryByRole('textbox', { name: 'Spark plug type' })).toBeNull()
    expect(screen.getByRole('textbox', { name: 'Front tire' })).toBeInTheDocument()
    await user.click(within(screen.getByRole('dialog')).getByRole('button', { name: 'Save' }))
    await waitFor(() => { expect(put).toHaveBeenCalledTimes(1) })
    const [, body] = put.mock.calls[0] as [string, Record<string, unknown>]
    expect(body.parts).toMatchObject({ spark_plug_type: 'NGK BKR6E' })
  })

  it('shows the suspension setup for a motorcycle, sag in inches for an inches user', async () => {
    const user = userEvent.setup()
    const put = vi.spyOn(api, 'put').mockResolvedValue({})
    const inches = { ...testSession, user: { ...testSession.user, length_unit: 'in' as const } }
    renderWithApp(<SpecsEditDialog vehicleId={7} specs={{ ...specs, suspension: { ...specs.suspension, sag_front_mm: 35 } }} motorcycle onClose={() => undefined} />, inches)
    expect(screen.getByText('Suspension')).toBeInTheDocument()
    const sag = screen.getAllByRole('textbox', { name: 'Sag' })
    expect(sag[0]).toHaveValue('1.38')
    await user.type(screen.getAllByRole('textbox', { name: 'Rebound damping' })[1] as HTMLElement, '8')
    await user.type(sag[1] as HTMLElement, '1.2')
    await user.click(within(screen.getByRole('dialog')).getByRole('button', { name: 'Save' }))
    await waitFor(() => { expect(put).toHaveBeenCalledTimes(1) })
    const [, body] = put.mock.calls[0] as [string, Record<string, unknown>]
    const susp = body.suspension as Record<string, number | null>
    expect(susp.sag_front_mm).toBe(35)
    expect(susp.rebound_rear_clicks).toBe(8)
    expect(susp.sag_rear_mm).toBeCloseTo(30.48, 2)
  })
})
