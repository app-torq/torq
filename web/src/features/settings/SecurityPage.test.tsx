import { afterEach, describe, expect, it, vi } from 'vitest'
import { screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import type { MfaStatus } from '../../lib/types'
import { renderWithApp, testSession } from '../../test/render'
import { SecurityPage } from './SecurityPage'

const none: MfaStatus = { totp: false, recovery_codes_left: 0, passkeys: [], required: false, passkeys_available: false }

function json(status: number, body: unknown) {
  return Promise.resolve(new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } }))
}

afterEach(() => { vi.restoreAllMocks() })

describe('SecurityPage', () => {
  it('sets up an authenticator app and shows the recovery codes once', async () => {
    const codes = Array.from({ length: 10 }, (_, i) => `abcde-fgh${String(i)}k`)
    const fetchSpy = vi.spyOn(globalThis, 'fetch').mockImplementation((url, init) => {
      const u = typeof url === 'string' ? url : ''
      if (u.endsWith('/me/totp') && init?.method === 'POST') return json(200, { secret: 'JBSWY3DPEHPK3PXP', uri: 'otpauth://totp/torq:marek?secret=JBSWY3DPEHPK3PXP' })
      if (u.endsWith('/me/totp/confirm')) return json(200, { recovery_codes: codes })
      return json(200, none)
    })
    renderWithApp(<SecurityPage />)
    expect(await screen.findByText(/Passkeys aren't available on this server/)).toBeInTheDocument()
    expect(screen.queryByText('Recovery codes')).toBeNull()

    await userEvent.click(screen.getByRole('button', { name: 'Set up' }))
    expect(await screen.findByText('JBSW Y3DP EHPK 3PXP')).toBeInTheDocument()
    expect(screen.getByRole('img', { name: 'QR code for the authenticator app' })).toBeInTheDocument()
    await userEvent.type(screen.getByLabelText('Code from the app'), '123456')
    await userEvent.click(screen.getByRole('button', { name: 'Turn on' }))
    expect(await screen.findByText('Your recovery codes')).toBeInTheDocument()
    expect(screen.getByText(codes[0] as string)).toBeInTheDocument()
    const confirm = fetchSpy.mock.calls.find(([u]) => u === '/api/v1/me/totp/confirm')
    expect(JSON.parse(confirm?.[1]?.body as string)).toEqual({ code: '123456' })
    await userEvent.click(screen.getByRole('button', { name: 'I saved them' }))
    expect(screen.queryByText('Your recovery codes')).toBeNull()
  })

  it('explains a required setup and hides the password form', async () => {
    vi.spyOn(globalThis, 'fetch').mockImplementation(() => json(200, { ...none, required: true }))
    renderWithApp(<SecurityPage />, { ...testSession, user: { ...testSession.user, mfa_setup_required: true } })
    expect(await screen.findByText(/Your account requires two-factor sign-in/)).toBeInTheDocument()
    expect(screen.queryByLabelText('Current password')).toBeNull()
  })
})

describe('SecurityPage single sign-on', () => {
  const sso = { ...testSession.instance, oidc: { label: 'Authentik' } }

  it('links the account with the provider', async () => {
    const assign = vi.fn()
    vi.spyOn(window, 'location', 'get').mockReturnValue({ assign, search: '', pathname: '/settings/security', hash: '' } as unknown as Location)
    const fetchSpy = vi.spyOn(globalThis, 'fetch').mockImplementation((url) => {
      const u = typeof url === 'string' ? url : ''
      if (u.endsWith('/auth/oidc/start')) return json(200, { redirect_url: 'https://id.example/authorize' })
      return json(200, none)
    })
    renderWithApp(<SecurityPage />, { ...testSession, instance: sso })
    expect(await screen.findByText(/Link your account with Authentik/)).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Link Authentik' }))
    const start = fetchSpy.mock.calls.find(([u]) => u === '/api/v1/auth/oidc/start')
    expect(JSON.parse(start?.[1]?.body as string)).toEqual({ purpose: 'link' })
    await vi.waitFor(() => { expect(assign).toHaveBeenCalledWith('https://id.example/authorize') })
  })

  it('shows the link and unlinks it after confirming', async () => {
    const fetchSpy = vi.spyOn(globalThis, 'fetch').mockImplementation((_url, init) =>
      init?.method === 'DELETE' ? Promise.resolve(new Response(null, { status: 204 })) : json(200, none))
    const user = { ...testSession.user, oidc: { label: 'marek@id.test', linked_at: '2026-11-30T10:00:00Z', last_login_at: null } }
    renderWithApp(<SecurityPage />, { user, instance: sso })
    expect(await screen.findByText('Linked with Authentik as marek@id.test')).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Unlink' }))
    await userEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: 'Unlink' }))
    await vi.waitFor(() => { expect(fetchSpy.mock.calls.some(([u, i]) => u === '/api/v1/me/oidc' && i?.method === 'DELETE')).toBe(true) })
  })

  it('hides password and passkey changes for members without local sign-in', async () => {
    vi.spyOn(globalThis, 'fetch').mockImplementation(() => json(200, { ...none, passkeys_available: true }))
    const user = { ...testSession.user, role: 'member' as const, role_builtin_key: 'member' as const }
    renderWithApp(<SecurityPage />, { user, instance: { ...sso, local_sign_in: false } })
    expect(await screen.findByText('Passkeys')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Add passkey' })).toBeNull()
    expect(screen.queryByLabelText('Current password')).toBeNull()
  })

  it('has no password form for accounts without a password', async () => {
    vi.spyOn(globalThis, 'fetch').mockImplementation(() => json(200, none))
    renderWithApp(<SecurityPage />, { user: { ...testSession.user, has_password: false }, instance: sso })
    expect(await screen.findByText(/Link your account with Authentik/)).toBeInTheDocument()
    expect(screen.queryByLabelText('Current password')).toBeNull()
  })
})

describe('SecurityPage WebDAV account', () => {
  const dav = { ...testSession.instance, webdav: { label: 'Nextcloud / WebDAV' } }
  const error = (status: number, code: string) => json(status, { error: { code } })

  it('is hidden when the integration is off', async () => {
    const fetchSpy = vi.spyOn(globalThis, 'fetch').mockImplementation(() => json(200, none))
    renderWithApp(<SecurityPage />)
    expect(await screen.findByText(/Passkeys aren't available on this server/)).toBeInTheDocument()
    expect(screen.queryByText('Nextcloud / WebDAV')).toBeNull()
    expect(fetchSpy.mock.calls.some(([u]) => u === '/api/v1/me/webdav')).toBe(false)
  })

  it('is hidden in the demo', async () => {
    vi.spyOn(globalThis, 'fetch').mockImplementation(() => json(200, none))
    renderWithApp(<SecurityPage />, { ...testSession, instance: { ...dav, demo_mode: true } })
    expect(await screen.findByText(/Passkeys aren't available on this server/)).toBeInTheDocument()
    expect(screen.queryByText('Nextcloud / WebDAV')).toBeNull()
  })

  it('checks and stores credentials without showing the password again', async () => {
    const fetchSpy = vi.spyOn(globalThis, 'fetch').mockImplementation((url, init) => {
      if (url === '/api/v1/me/webdav' && init?.method === 'PUT') return json(200, { configured: true, username: 'kim', verified_at: '2026-12-10T09:00:00Z' })
      if (url === '/api/v1/me/webdav') return json(200, { configured: false })
      return json(200, none)
    })
    renderWithApp(<SecurityPage />, { ...testSession, instance: dav })
    expect(await screen.findByText('Nextcloud / WebDAV')).toBeInTheDocument()
    expect(await screen.findByText(/Devices & sessions/)).toBeInTheDocument()
    const password = screen.getByLabelText('App password')
    expect(password).toHaveAttribute('type', 'password')
    expect(password).toHaveAttribute('autocomplete', 'new-password')
    await userEvent.type(screen.getByLabelText('User name'), ' kim ')
    await userEvent.type(password, 'app-pass-123')
    await userEvent.click(screen.getByRole('button', { name: 'Check and save' }))
    expect(await screen.findByText('Signed in as kim')).toBeInTheDocument()
    expect(screen.getByText(/The server accepted the credentials/)).toBeInTheDocument()
    expect(screen.getByText(/^Verified /)).toBeInTheDocument()
    expect(screen.queryByLabelText('App password')).toBeNull()
    const put = fetchSpy.mock.calls.find(([u, i]) => u === '/api/v1/me/webdav' && i?.method === 'PUT')
    expect(JSON.parse(put?.[1]?.body as string)).toEqual({ username: 'kim', password: 'app-pass-123' })
  })

  it('shows rejected credentials', async () => {
    vi.spyOn(globalThis, 'fetch').mockImplementation((url, init) => {
      if (url === '/api/v1/me/webdav' && init?.method === 'PUT') return error(422, 'webdav.credentials_invalid')
      if (url === '/api/v1/me/webdav') return json(200, { configured: false })
      return json(200, none)
    })
    renderWithApp(<SecurityPage />, { ...testSession, instance: dav })
    await userEvent.type(await screen.findByLabelText('User name'), 'kim')
    await userEvent.type(screen.getByLabelText('App password'), 'wrong')
    await userEvent.click(screen.getByRole('button', { name: 'Check and save' }))
    expect(await screen.findByText('The WebDAV server rejected the user name or password.')).toBeInTheDocument()
    expect(screen.getByLabelText('App password')).toHaveValue('')
  })

  it('removes stored credentials after confirming', async () => {
    const fetchSpy = vi.spyOn(globalThis, 'fetch').mockImplementation((url, init) => {
      if (url === '/api/v1/me/webdav' && init?.method === 'DELETE') return Promise.resolve(new Response(null, { status: 204 }))
      if (url === '/api/v1/me/webdav') return json(200, { configured: true, username: 'kim', verified_at: '2026-12-10T09:00:00Z' })
      return json(200, none)
    })
    renderWithApp(<SecurityPage />, { ...testSession, instance: dav })
    expect(await screen.findByText('Signed in as kim')).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Remove' }))
    await userEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: 'Remove' }))
    expect(await screen.findByLabelText('User name')).toHaveValue('')
    expect(fetchSpy.mock.calls.some(([u, i]) => u === '/api/v1/me/webdav' && i?.method === 'DELETE')).toBe(true)
  })
})
