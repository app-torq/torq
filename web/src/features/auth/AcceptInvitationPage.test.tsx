import { afterEach, describe, expect, it, vi } from 'vitest'
import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithApp } from '../../test/render'
import { AcceptInvitationPage } from './AcceptInvitationPage'
import { LoginPage } from './LoginPage'

function json(status: number, body: unknown) {
  return Promise.resolve(new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } }))
}

afterEach(() => {
  vi.restoreAllMocks()
  window.history.replaceState(null, '', '/')
})

describe('AcceptInvitationPage', () => {
  it('shows the invitation, checks the username and sets up the account', async () => {
    window.history.replaceState(null, '', '/accept-invitation#tok123')
    const assign = vi.fn()
    const fakeLocation = { hash: '#tok123', pathname: '/accept-invitation', search: '', assign }
    vi.spyOn(window, 'location', 'get').mockReturnValue(fakeLocation as unknown as Location)
    const fetchSpy = vi.spyOn(globalThis, 'fetch').mockImplementation((url, init) => {
      const u = typeof url === 'string' ? url : ''
      const body = JSON.parse((init?.body as string | undefined) ?? '{}') as Record<string, string>
      if (u.endsWith('/auth/invitation')) return json(200, { email: 'ben@example.test', display_name: 'ben', expires_at: '2026-12-06T10:00:00Z' })
      if (u.endsWith('/auth/invitation/username')) return json(200, { available: body.username !== 'marek' })
      if (u.endsWith('/auth/invitation/accept')) return json(200, { username: body.username })
      return json(200, { passkeys: false, branding: { name: 'Werkstatt', logo_url: null } })
    })
    renderWithApp(<AcceptInvitationPage />)
    expect(await screen.findByText(/You were invited to Werkstatt with ben@example.test/)).toBeInTheDocument()
    expect(screen.getByLabelText('Display name')).toHaveValue('ben')

    await userEvent.type(screen.getByLabelText('Username'), 'marek')
    expect(await screen.findByText('This username is already taken.', {}, { timeout: 2000 })).toBeInTheDocument()
    await userEvent.clear(screen.getByLabelText('Username'))
    await userEvent.type(screen.getByLabelText('Username'), 'ben')
    expect(await screen.findByText('Available.', {}, { timeout: 2000 })).toBeInTheDocument()

    await userEvent.type(screen.getByLabelText('Password'), 'workshop-manual-1')
    await userEvent.type(screen.getByLabelText('Repeat new password'), 'workshop-manual-1')
    await userEvent.click(screen.getByRole('button', { name: 'Set up account' }))
    const accept = fetchSpy.mock.calls.find(([u]) => u === '/api/v1/auth/invitation/accept')
    expect(JSON.parse(accept?.[1]?.body as string)).toEqual({ token: 'tok123', username: 'ben', display_name: 'ben', password: 'workshop-manual-1' })
    await vi.waitFor(() => { expect(assign).toHaveBeenCalledWith('/?username=ben') })
  })

  it('explains an invalid link', async () => {
    window.history.replaceState(null, '', '/accept-invitation#old')
    vi.spyOn(globalThis, 'fetch').mockImplementation((url) =>
      typeof url === 'string' && url.endsWith('/auth/invitation')
        ? json(400, { error: { code: 'auth.link_invalid' } })
        : json(200, { passkeys: false, branding: { name: '', logo_url: null } }))
    renderWithApp(<AcceptInvitationPage />)
    expect(await screen.findByText(/Ask your administrator for a new one/)).toBeInTheDocument()
  })

  it('fills in the username on the sign-in page afterwards', () => {
    window.history.replaceState(null, '', '/?username=ben')
    vi.spyOn(globalThis, 'fetch').mockImplementation(() => json(200, { passkeys: false, branding: { name: '', logo_url: null } }))
    renderWithApp(<LoginPage />)
    expect(screen.getByLabelText('Username')).toHaveValue('ben')
    expect(screen.getByText('Your account is ready. Sign in with your new password.')).toBeInTheDocument()
    expect(window.location.search).toBe('')
  })
})
