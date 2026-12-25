import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter, Route, Routes } from 'react-router'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { api } from '../../lib/api'
import type { CatalogEngine } from '../../lib/types'
import { renderWithApp } from '../../test/render'
import { VehicleFormPage } from './VehicleFormPage'

const version = (fuel: CatalogEngine['fuel_type'], cc: number | null, kw: number): CatalogEngine => ({
  name: `${String(cc)} ${String(kw)}`, engine_code: '', displacement_cc: cc, power_kw: kw, fuel_type: fuel, year_from: 2014, year_to: 2021,
})

describe('VehicleFormPage for a van', () => {
  beforeEach(() => {
    vi.spyOn(api, 'get').mockImplementation((path: string) => {
      const items: Record<string, unknown[]> = {
        '/catalog/makes': [{ name: 'Fiat' }],
        '/catalog/models': [{ name: 'Ducato', year_from: null, year_to: null }],
        '/catalog/engines': [version('diesel', 2287, 96), version('electric', null, 90)],
      }
      return Promise.resolve({ items: items[path] ?? [] })
    })
    vi.spyOn(api, 'post').mockResolvedValue({ vehicle: { id: 5 } })
  })
  afterEach(() => { vi.restoreAllMocks() })

  it('picks a version below the model and sends vehicle_type van', async () => {
    const user = userEvent.setup()
    renderWithApp(
      <MemoryRouter initialEntries={['/vehicles/new']}>
        <Routes>
          <Route path="/vehicles/new" element={<VehicleFormPage />} />
          <Route path="/vehicles/:id" element={<p>saved</p>} />
        </Routes>
      </MemoryRouter>,
    )
    await user.selectOptions(screen.getByLabelText('Vehicle type'), 'Van')
    await user.click(screen.getByRole('combobox', { name: 'Make' }))
    await user.click(await screen.findByRole('option', { name: 'Fiat' }))
    await user.click(screen.getByRole('combobox', { name: 'Model' }))
    await user.click(await screen.findByRole('option', { name: 'Ducato' }))

    // No generations: the chassis code is free text and never looked up.
    expect(screen.getByText('e.g. W203, E46, Golf IV (1J)')).toBeInTheDocument()
    await user.click(screen.getByRole('combobox', { name: /chassis/i }))
    await user.click(screen.getByRole('combobox', { name: /^Version/ }))
    expect(await screen.findByRole('option', { name: /90\skW · Electric · 2014–2021/ })).toBeInTheDocument()
    await user.click(screen.getByRole('option', { name: /2,?287\scm³ · 96\skW · Diesel · 2014–2021/ }))
    expect(vi.mocked(api.get).mock.calls.map(([path]) => path)).not.toContain('/catalog/generations')
    expect(api.get).toHaveBeenCalledWith('/catalog/engines', { vehicle_type: 'van', make: 'Fiat', model: 'Ducato', generation: '', q: '' })

    await user.type(screen.getByLabelText(/^Current odometer/), '90000')
    await user.click(screen.getByRole('button', { name: 'Save' }))
    await waitFor(() => {
      expect(api.post).toHaveBeenCalledWith('/vehicles', expect.objectContaining({
        vehicle_type: 'van', make: 'Fiat', model: 'Ducato', displacement_cc: 2287, power_kw: 96, fuel_type: 'diesel',
      }))
    })
    expect(await screen.findByText('saved')).toBeInTheDocument()
  })
})
