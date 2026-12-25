import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { vehiclePermissions } from '../../lib/permissions'
import type { Vehicle } from '../../lib/types'
import { renderWithApp, testSession } from '../../test/render'
import { VehicleReadingUpdate } from './VehicleReadingUpdate'

const base: Vehicle = {
  id: 1, vehicle_type: 'car', make: 'Lux', model: 'Schneefräse', chassis_code: '', model_year: null, engine_code: '',
  vin: null, license_plate: null, hsn: null, tsn: null, displacement_cc: null, power_kw: null, power_w: null, fuel_type: null,
  current_odometer_km: 0, odometer_unit: 'km', has_odometer: true, hour_meters: [], displacement_unit: null, power_unit: null,
  avatar_url: null, archived: false, reminder_counts: { due_soon: 0, overdue: 0 }, created_at: 'x', updated_at: 'x', permissions: vehiclePermissions,
}
const meter = { id: 3, name: 'Engine hours', current_hours: 20 }

// #39: the inputs follow what the vehicle is tracked by.
describe('VehicleReadingUpdate', () => {
  it('shows only the odometer for a vehicle without an hour meter', () => {
    renderWithApp(<VehicleReadingUpdate vehicle={base} compact />)
    expect(screen.getByRole('textbox', { name: 'New odometer reading' })).toBeInTheDocument()
    expect(screen.queryByRole('textbox', { name: /New reading/ })).toBeNull()
  })

  it('shows only the hours for a vehicle tracked by hours only', () => {
    renderWithApp(<VehicleReadingUpdate vehicle={{ ...base, has_odometer: false, hour_meters: [meter] }} compact />)
    expect(screen.getByRole('textbox', { name: 'New reading (Engine hours)' })).toBeInTheDocument()
    expect(screen.queryByRole('textbox', { name: 'New odometer reading' })).toBeNull()
  })

  it('shows both for a vehicle tracked by odometer and hours, focusing the first', () => {
    renderWithApp(<VehicleReadingUpdate vehicle={{ ...base, hour_meters: [meter] }} autoFocus />)
    expect(screen.getByRole('textbox', { name: 'New odometer reading' })).toHaveFocus()
    expect(screen.getByRole('textbox', { name: 'New reading (Engine hours)' })).toBeInTheDocument()
  })
})

// #262: a note can go with every quick update, not only with a lower value.
describe('note on a quick update', () => {
  afterEach(() => { vi.restoreAllMocks() })

  const odometer = () => screen.getByRole('textbox', { name: 'New odometer reading' })
  const note = () => screen.getByLabelText(/Note/)

  /** Answers each request with the next response and returns the request bodies. */
  function respond(...answers: { status: number; body: unknown }[]) {
    const sent: { url: unknown; body: unknown }[] = []
    vi.spyOn(globalThis, 'fetch').mockImplementation((url, init) => {
      sent.push({ url, body: JSON.parse(typeof init?.body === 'string' ? init.body : '{}') })
      const a = answers[sent.length - 1] ?? { status: 200, body: { vehicle: {}, reminders: [] } }
      return Promise.resolve(new Response(JSON.stringify(a.body), { status: a.status, headers: { 'Content-Type': 'application/json' } }))
    })
    return sent
  }
  const conflict = (code: string) => ({ status: 409, body: { error: { code, params: {} } } })

  it('sends the trimmed note with the first request, submitted with Enter, and clears it', async () => {
    const sent = respond()
    renderWithApp(<VehicleReadingUpdate vehicle={base} compact />)
    expect(screen.queryByLabelText(/Note/)).toBeNull()
    await userEvent.type(odometer(), '500')
    await userEvent.type(note(), ' Read before the oil change {Enter}')
    await waitFor(() => { expect(odometer()).toHaveValue('') })
    expect(sent).toEqual([{ url: '/api/v1/vehicles/1/odometer', body: { odometer_km: 500, note: 'Read before the oil change', confirm_decrease: false, confirm_large_jump: false } }])
    await userEvent.type(odometer(), '6')
    expect(note()).toHaveValue('')
  })

  it('leaves an empty note out', async () => {
    const sent = respond()
    renderWithApp(<VehicleReadingUpdate vehicle={base} />)
    await userEvent.type(odometer(), '500')
    await userEvent.type(note(), '  ')
    await userEvent.click(screen.getByRole('button', { name: 'Update odometer' }))
    await waitFor(() => { expect(sent).toHaveLength(1) })
    expect(sent[0]?.body).not.toHaveProperty('note')
  })

  it('has no note field without notes.view', async () => {
    const user = { ...testSession.user, role: 'member' as const, role_builtin_key: null, permissions: [...vehiclePermissions] }
    renderWithApp(<VehicleReadingUpdate vehicle={base} />, { ...testSession, user })
    await userEvent.type(odometer(), '500')
    expect(screen.queryByLabelText(/Note/)).toBeNull()
  })

  it('keeps the note through the dialog for a lower value, with one note field at a time', async () => {
    const sent = respond(conflict('odometer.decrease_requires_confirmation'))
    renderWithApp(<VehicleReadingUpdate vehicle={{ ...base, current_odometer_km: 1000 }} />)
    await userEvent.type(odometer(), '500')
    await userEvent.type(note(), 'New cluster')
    await userEvent.click(screen.getByRole('button', { name: 'Update odometer' }))
    const dialog = await screen.findByRole('dialog')
    expect(note()).toHaveValue('New cluster')
    await userEvent.type(within(dialog).getByLabelText(/Note/), ' fitted{Enter}')
    expect(sent).toHaveLength(1)
    await userEvent.click(within(dialog).getByRole('button', { name: 'Confirm' }))
    await waitFor(() => { expect(sent).toHaveLength(2) })
    expect(sent[1]?.body).toMatchObject({ odometer_km: 500, note: 'New cluster fitted', confirm_decrease: true })
  })

  it('sends the note with a confirmed jump', async () => {
    const sent = respond(conflict('odometer.large_jump_requires_confirmation'))
    renderWithApp(<VehicleReadingUpdate vehicle={base} />)
    await userEvent.type(odometer(), '90000')
    await userEvent.type(note(), 'Back in use')
    await userEvent.click(screen.getByRole('button', { name: 'Update odometer' }))
    await userEvent.click(await screen.findByRole('button', { name: 'Confirm' }))
    await waitFor(() => { expect(sent).toHaveLength(2) })
    expect(sent[1]?.body).toMatchObject({ note: 'Back in use', confirm_large_jump: true })
  })

  it('shows a server error on the note at its field', async () => {
    respond({ status: 422, body: { error: { code: 'validation.failed', fields: { note: 'validation.too_long' } } } })
    renderWithApp(<VehicleReadingUpdate vehicle={base} />)
    await userEvent.type(odometer(), '500')
    await userEvent.type(note(), 'x{Enter}')
    await waitFor(() => { expect(note()).toBeInvalid() })
    expect(odometer()).toBeValid()
  })

  it('sends a note with hours too', async () => {
    const sent = respond(conflict('hour_meter.decrease_requires_confirmation'))
    renderWithApp(<VehicleReadingUpdate vehicle={{ ...base, has_odometer: false, hour_meters: [meter] }} compact />)
    await userEvent.type(screen.getByRole('textbox', { name: 'New reading (Engine hours)' }), '12.5')
    await userEvent.type(note(), 'Meter replaced{Enter}')
    expect(await screen.findByRole('dialog')).toBeInTheDocument()
    expect(note()).toHaveValue('Meter replaced')
    await userEvent.click(screen.getByRole('button', { name: 'Confirm' }))
    await waitFor(() => { expect(sent).toHaveLength(2) })
    expect(sent.map((s) => s.body)).toEqual([
      { hours: 12.5, note: 'Meter replaced', confirm_decrease: false, confirm_large_jump: false },
      { hours: 12.5, note: 'Meter replaced', confirm_decrease: true, confirm_large_jump: false },
    ])
  })
})
