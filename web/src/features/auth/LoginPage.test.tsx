import { afterEach, describe, expect, it, vi } from 'vitest'
import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithApp } from '../../test/render'
import { LoginPage } from './LoginPage'

function json(status: number, body: unknown) {
  return Promise.resolve(new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } }))
}

afterEach(() => { vi.restoreAllMocks() })

describe('LoginPage', () => {
  it('asks for the code after the password and sends it with the challenge', async () => {
    const fetchSpy = vi.spyOn(globalThis, 'fetch').mockImplementation((url) => {
      const u = typeof url === 'string' ? url : ''
      if (u.endsWith('/auth/login')) return json(401, { error: { code: 'auth.mfa_required', params: { challenge: 'ch1', methods: ['totp', 'recovery_code'] } } })
      if (u.endsWith('/auth/mfa')) return json(401, { error: { code: 'auth.mfa_invalid', params: { attempts_left: 4 } } })
      return json(200, { passkeys: false, branding: { name: '', logo_url: null } })
    })
    renderWithApp(<LoginPage />)
    await userEvent.type(screen.getByLabelText('Username'), 'anna')
    await userEvent.type(screen.getByLabelText('Password'), 'workshop-manual-1')
    await userEvent.click(screen.getByRole('button', { name: 'Sign in' }))

    expect(await screen.findByRole('heading', { name: 'Two-factor sign-in' })).toBeInTheDocument()
    await userEvent.type(screen.getByLabelText('Code'), '123456')
    await userEvent.click(screen.getByRole('button', { name: 'Verify' }))
    const mfa = fetchSpy.mock.calls.find(([u]) => u === '/api/v1/auth/mfa')
    expect(JSON.parse(mfa?.[1]?.body as string)).toEqual({ challenge: 'ch1', code: '123456' })
    expect(await screen.findByText("That code didn't work.")).toBeInTheDocument()

    await userEvent.click(screen.getByRole('button', { name: 'Use a recovery code' }))
    expect(screen.getByLabelText('Recovery code')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Use a passkey' })).toBeNull()
  })
})

describe('LoginPage single sign-on', () => {
  const assign = vi.fn()
  afterEach(() => { assign.mockReset(); window.history.replaceState(null, '', '/') })

  function serve(instance: Record<string, unknown>) {
    return vi.spyOn(globalThis, 'fetch').mockImplementation((url) => {
      const u = typeof url === 'string' ? url : ''
      if (u.endsWith('/auth/oidc/start')) return json(200, { redirect_url: 'https://id.example/authorize?x=1' })
      if (u.endsWith('/auth/login')) return json(401, { error: { code: 'auth.invalid_credentials' } })
      return json(200, { passkeys: false, branding: { name: '', logo_url: null }, ...instance })
    })
  }

  it('offers the provider beside the password form and starts the flow', async () => {
    const fetchSpy = serve({ oidc: { label: 'Authentik' }, local_sign_in: true })
    vi.spyOn(window, 'location', 'get').mockReturnValue({ assign, search: '', pathname: '/', hash: '' } as unknown as Location)
    renderWithApp(<LoginPage />)
    await userEvent.click(await screen.findByRole('button', { name: 'Sign in with Authentik' }))
    const start = fetchSpy.mock.calls.find(([u]) => u === '/api/v1/auth/oidc/start')
    expect(JSON.parse(start?.[1]?.body as string)).toEqual({ purpose: 'sign_in', locale: 'en' })
    await vi.waitFor(() => { expect(assign).toHaveBeenCalledWith('https://id.example/authorize?x=1') })
    expect(screen.getByLabelText('Password')).toBeInTheDocument()
  })

  it('hides the password form behind the administrator sign-in without local sign-in', async () => {
    serve({ oidc: { label: null }, local_sign_in: false })
    renderWithApp(<LoginPage />)
    expect(await screen.findByRole('button', { name: 'Sign in with single sign-on' })).toBeInTheDocument()
    expect(screen.queryByLabelText('Password')).toBeNull()
    await userEvent.click(screen.getByRole('button', { name: 'Administrator sign-in' }))
    expect(screen.getByText('Only administrators sign in with a password here.')).toBeInTheDocument()
    await userEvent.type(screen.getByLabelText('Username'), 'anna')
    await userEvent.type(screen.getByLabelText('Password'), 'workshop-manual-1')
    await userEvent.click(screen.getByRole('button', { name: 'Sign in' }))
    expect(await screen.findByText(/Only administrators can sign in with a password here/)).toBeInTheDocument()
  })

  it('shows an error from the provider callback once', async () => {
    window.history.replaceState(null, '', '/?error=auth.oidc_not_linked')
    serve({ oidc: { label: 'Pocket ID' }, local_sign_in: true })
    renderWithApp(<LoginPage />)
    expect(await screen.findByText(/No torq account is linked to this identity/)).toBeInTheDocument()
    expect(window.location.search).toBe('')
  })

  it('welcomes an invited person who linked the provider', async () => {
    window.history.replaceState(null, '', '/?username=ben&accepted=1')
    serve({ oidc: { label: 'Pocket ID' }, local_sign_in: false })
    renderWithApp(<LoginPage />)
    expect(await screen.findByText('Your account is ready. Sign in with Pocket ID.')).toBeInTheDocument()
  })
})
