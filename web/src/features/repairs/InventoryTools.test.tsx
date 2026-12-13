import { afterEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, screen, waitFor } from '@testing-library/react'
import { api } from '../../lib/api'
import type { Permission, Repair, ToolSummary } from '../../lib/types'
import { renderWithApp, testSession } from '../../test/render'
import type { Session } from '../../app/session'
import { MemoryRouter } from 'react-router'
import { InventoryTools } from './InventoryTools'

afterEach(() => {
  vi.restoreAllMocks()
})

const baseRepair: Repair = {
  id: 42,
  vehicle_id: 7,
  title: 'Valve cover gasket',
  status: 'in_progress',
  priority_id: null,
  started_on: '2026-11-01',
  completed_on: null,
  completion_odometer_km: null,
  completion_odometer_recorded: false,
  completion_meter_readings: [],
  fault_codes: [],
  tags: [],
  parts_total_cents: 0,
  part_status_counts: { needed: 0, ordered: 0, in_stock: 0, installed: 0 },
  total_minutes: 0,
  updated_at: '2026-11-01T10:00:00Z',
  symptom: '',
  root_cause: '',
  procedure_notes: '',
  special_tools: '',
  torque_specs: [],
  parts: [],
  work_log: [],
  attachments: [],
  tools: [],
  created_at: '2026-11-01T10:00:00Z',
}

const wrench: ToolSummary = {
  id: 5, name: 'Torque wrench', category: 'Wrenches', size_mm: null, standard: '', status: 'available', status_person: '',
  place: { location: { id: 1, name: 'Garage' }, unit: { id: 2, name: 'Red box', kind: 'toolbox' }, compartment: null },
}
const socket: ToolSummary = { ...wrench, id: 6, name: 'Spark plug socket', place: { location: null, unit: null, compartment: null } }

function sessionWithout(perm: Permission): Session {
  return {
    ...testSession,
    user: {
      ...testSession.user,
      role: 'member',
      role_builtin_key: 'member',
      permissions: (testSession.user.permissions ?? []).filter((p) => p !== perm),
    },
  }
}

describe('InventoryTools', () => {
  it('shows a linked tool with its place', () => {
    renderWithApp(<MemoryRouter><InventoryTools repair={{ ...baseRepair, tools: [wrench] }} canEdit={false} /></MemoryRouter>)
    expect(screen.getByText('From your tool inventory')).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Torque wrench' })).toHaveAttribute('href', '/tools/items/5')
    expect(screen.getByText(/You already own this/)).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Red box' })).toBeInTheDocument()
  })

  it('adds a tool with PUT and the full id list', async () => {
    vi.spyOn(api, 'get').mockResolvedValue({ tools: [wrench, socket] })
    const put = vi.spyOn(api, 'put').mockResolvedValue({ tools: [wrench, socket] })
    renderWithApp(<MemoryRouter><InventoryTools repair={{ ...baseRepair, tools: [wrench] }} canEdit /></MemoryRouter>)
    fireEvent.change(screen.getByLabelText('Add from inventory'), { target: { value: 'plug' } })
    fireEvent.click(await screen.findByRole('button', { name: 'Add Spark plug socket' }))
    await waitFor(() => { expect(put).toHaveBeenCalledWith('/repairs/42/tools', { tool_ids: [5, 6] }) })
  })

  it('is hidden without tools.view', () => {
    renderWithApp(<MemoryRouter><InventoryTools repair={{ ...baseRepair, tools: [wrench] }} canEdit /></MemoryRouter>, sessionWithout('tools.view'))
    expect(screen.queryByText('From your tool inventory')).toBeNull()
  })
})
