import { afterEach, describe, expect, it, vi } from 'vitest'
import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithApp } from '../../test/render'
import { ConfirmEmailPage, ForgotPasswordPage, ResetPasswordPage } from './AccountLinkPages'
import { LoginPage } from './LoginPage'

function json(status: number, body: unknown) {
  return Promise.resolve(new Response(status === 204 ? null : JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } }))
}

afterEach(() => {
  vi.restoreAllMocks()
  window.history.replaceState(null, '', '/')
})

describe('password reset pages', () => {
  it('offers "Forgot password?" only when the server supports it', async () => {
    vi.spyOn(globalThis, 'fetch').mockImplementation(() => json(200, { passkeys: false, password_reset: true, branding: { name: '', logo_url: null } }))
    renderWithApp(<LoginPage />)
    expect(await screen.findByRole('link', { name: 'Forgot password?' })).toHaveAttribute('href', '/forgot-password')
  })

  it('shows the same answer after a request', async () => {
    const fetchSpy = vi.spyOn(globalThis, 'fetch').mockImplementation(() => json(202, {}))
    renderWithApp(<ForgotPasswordPage />)
    await userEvent.type(screen.getByLabelText('Username or email address'), ' anna ')
    await userEvent.click(screen.getByRole('button', { name: 'Send link' }))
    expect(await screen.findByText(/If an account with a confirmed email address matches/)).toBeInTheDocument()
    expect(JSON.parse(fetchSpy.mock.calls[0]?.[1]?.body as string)).toEqual({ login: 'anna' })
  })

  it('sets the password with the token from the link and drops it from the address bar', async () => {
    window.history.replaceState(null, '', '/reset-password#tok123')
    const fetchSpy = vi.spyOn(globalThis, 'fetch').mockImplementation(() => json(204, null))
    renderWithApp(<ResetPasswordPage />)
    expect(window.location.hash).toBe('')
    await userEvent.type(screen.getByLabelText('New password'), 'brand-new-password')
    await userEvent.type(screen.getByLabelText('Repeat new password'), 'brand-new-password')
    await userEvent.click(screen.getByRole('button', { name: 'Set new password' }))
    expect(await screen.findByText(/Your password was changed/)).toBeInTheDocument()
    expect(JSON.parse(fetchSpy.mock.calls[0]?.[1]?.body as string)).toEqual({ token: 'tok123', new_password: 'brand-new-password' })
  })

  it('explains an invalid link and offers a new one', async () => {
    window.history.replaceState(null, '', '/reset-password#old')
    vi.spyOn(globalThis, 'fetch').mockImplementation(() => json(400, { error: { code: 'auth.link_invalid' } }))
    renderWithApp(<ResetPasswordPage />)
    await userEvent.type(screen.getByLabelText('New password'), 'brand-new-password')
    await userEvent.type(screen.getByLabelText('Repeat new password'), 'brand-new-password')
    await userEvent.click(screen.getByRole('button', { name: 'Set new password' }))
    expect(await screen.findByText(/This link is no longer valid/)).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Request a new link' })).toHaveAttribute('href', '/forgot-password')
  })

  it('confirms an address only after a click', async () => {
    window.history.replaceState(null, '', '/confirm-email#c1')
    const fetchSpy = vi.spyOn(globalThis, 'fetch').mockImplementation(() => json(204, null))
    renderWithApp(<ConfirmEmailPage />)
    expect(fetchSpy).not.toHaveBeenCalled()
    await userEvent.click(screen.getByRole('button', { name: 'Confirm address' }))
    expect(await screen.findByText('Your email address is confirmed.')).toBeInTheDocument()
    expect(JSON.parse(fetchSpy.mock.calls[0]?.[1]?.body as string)).toEqual({ token: 'c1' })
  })
})
