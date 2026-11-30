import { afterEach, describe, expect, it, vi } from 'vitest'
import { screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import type { Role, User } from '../../lib/types'
import { renderWithApp, testSession } from '../../test/render'
import { UsersPage } from './UsersPage'

const roles: Role[] = [
  { id: 1, name: 'Administrator', custom_name: null, builtin_key: 'admin', description: '', all_vehicles: true, permissions: [], user_count: 1, require_mfa: false },
  { id: 2, name: 'Member', custom_name: null, builtin_key: 'member', description: '', all_vehicles: true, permissions: [], user_count: 0, require_mfa: false },
  { id: 4, name: 'Mechanic', custom_name: 'Mechanic', builtin_key: null, description: '', all_vehicles: false, permissions: [], user_count: 1, require_mfa: false },
]
// eslint-disable-next-line @typescript-eslint/no-unused-vars -- drop the signed-in user's own fields
const { permissions, all_vehicles, ...base } = testSession.user
const pending: User = {
  ...base, id: 7, username: '', display_name: 'ben', role: 'member', role_id: 4, role_name: 'Mechanic', role_builtin_key: null,
  email: 'ben@example.test', email_confirmed: true, vehicle_count: 1,
  invitation: { sent_at: '2026-11-29T10:00:00Z', expires_at: '2026-12-06T10:00:00Z', expired: false, invited_by: { user_id: 1, username: 'marek', display_name: 'Marek' } },
}

function respond() {
  return vi.spyOn(globalThis, 'fetch').mockImplementation((url, init) => {
    const u = typeof url === 'string' ? url : ''
    const method = init?.method ?? 'GET'
    const out = (status: number, body: unknown) =>
      Promise.resolve(new Response(status === 204 ? null : JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } }))
    if (method === 'DELETE') return out(204, null)
    if (method === 'POST') return out(u.endsWith('/invitations') ? 201 : 202, { user: pending })
    if (u.includes('/roles')) return out(200, { items: roles, permissions: [] })
    if (u.includes('/vehicles')) return out(200, { items: [{ id: 3, make: 'VW', model: 'Golf', license_plate: 'B-AB 1' }], total: 1 })
    return out(200, { items: [testSession.user, pending] })
  })
}

afterEach(() => { vi.restoreAllMocks() })

const withInvitations = { ...testSession, instance: { ...testSession.instance, invitations: true } }

describe('UsersPage invitations', () => {
  it('shows pending invitations with resend and revoke instead of account actions', async () => {
    const fetchSpy = respond()
    renderWithApp(<UsersPage />, withInvitations)
    const row = (await screen.findByText('ben@example.test')).closest('tr') as HTMLElement
    expect(within(row).getByText('Invited')).toBeInTheDocument()
    expect(within(row).getByText(/Link expires/)).toBeInTheDocument()
    expect(within(row).queryByRole('button', { name: 'Reset password' })).toBeNull()
    expect(within(row).queryByRole('button', { name: 'Disable' })).toBeNull()
    expect(within(row).queryByRole('button', { name: 'Delete' })).toBeNull()

    await userEvent.click(within(row).getByRole('button', { name: 'Resend' }))
    expect(await screen.findByText('Invitation sent again to ben@example.test.')).toBeInTheDocument()
    expect(fetchSpy.mock.calls.some(([u, i]) => u === '/api/v1/users/7/invitation' && i?.method === 'POST')).toBe(true)

    await userEvent.click(within(row).getByRole('button', { name: 'Revoke' }))
    await userEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: 'Revoke' }))
    await vi.waitFor(() => {
      expect(fetchSpy.mock.calls.some(([u, i]) => u === '/api/v1/users/7/invitation' && i?.method === 'DELETE')).toBe(true)
    })
  })

  it('invites with role, vehicles, second factor and language', async () => {
    const fetchSpy = respond()
    renderWithApp(<UsersPage />, withInvitations)
    await userEvent.click(await screen.findByRole('button', { name: 'Invite user' }))
    const dialog = screen.getByRole('dialog')
    await userEvent.type(within(dialog).getByLabelText('Email'), ' ben@example.test ')
    await userEvent.selectOptions(within(dialog).getByLabelText('Role'), 'Mechanic')
    await userEvent.selectOptions(await within(dialog).findByLabelText('VW Golf'), 'Edit')
    await userEvent.click(within(dialog).getByRole('checkbox', { name: 'Require two-factor sign-in' }))
    await userEvent.selectOptions(within(dialog).getByLabelText('Language of the account and the email'), 'de')
    await userEvent.click(within(dialog).getByRole('button', { name: 'Send invitation' }))
    await vi.waitFor(() => {
      const post = fetchSpy.mock.calls.find(([u]) => u === '/api/v1/users/invitations')
      expect(JSON.parse(post?.[1]?.body as string)).toEqual({
        email: 'ben@example.test', role_id: 4, mfa_required: true, locale: 'de', vehicles: [{ vehicle_id: 3, level: 'edit' }],
      })
    })
  })

  it('explains what invitations need when they are unavailable', async () => {
    respond()
    renderWithApp(<UsersPage />)
    expect(await screen.findByText(/set up the mail server and set TORQ_BASE_URL/)).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Invite user' })).toBeNull()
  })
})

describe('UsersPage single sign-on', () => {
  it('marks linked users and removes a link after a warning for accounts without a password', async () => {
    const linked: User = { ...base, id: 8, username: 'clara', display_name: 'Clara', role: 'member', role_id: 2, role_name: 'Member', role_builtin_key: 'member', has_password: false, oidc: { label: 'clara@id.test', linked_at: '2026-11-30T10:00:00Z', last_login_at: null } }
    const fetchSpy = vi.spyOn(globalThis, 'fetch').mockImplementation((url, init) => {
      const u = typeof url === 'string' ? url : ''
      const out = (status: number, body: unknown) =>
        Promise.resolve(new Response(status === 204 ? null : JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } }))
      if (init?.method === 'DELETE') return out(204, null)
      if (u.includes('/roles')) return out(200, { items: roles, permissions: [] })
      return out(200, { items: [testSession.user, linked] })
    })
    renderWithApp(<UsersPage />, { ...testSession, instance: { ...testSession.instance, oidc: { label: 'Keycloak' } } })
    const row = (await screen.findByText('clara')).closest('tr') as HTMLElement
    expect(within(row).getByText('SSO')).toBeInTheDocument()
    expect(within(row).getByTitle('Signs in with Keycloak as clara@id.test')).toBeInTheDocument()
    await userEvent.click(within(row).getByRole('button', { name: 'Remove single sign-on' }))
    const dialog = screen.getByRole('dialog')
    expect(within(dialog).getByText(/This user has no password/)).toBeInTheDocument()
    await userEvent.click(within(dialog).getByRole('button', { name: 'Remove single sign-on' }))
    await vi.waitFor(() => { expect(fetchSpy.mock.calls.some(([u, i]) => u === '/api/v1/users/8/oidc' && i?.method === 'DELETE')).toBe(true) })
  })
})
