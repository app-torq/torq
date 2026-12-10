import { afterEach, describe, expect, it, vi } from 'vitest'
import { screen, waitFor } from '@testing-library/react'
import { MemoryRouter } from 'react-router'
import userEvent from '@testing-library/user-event'
import type { EmailSettings, MyEmail } from '../../lib/types'
import { renderWithApp, testSession } from '../../test/render'
import { EmailServerPage } from './EmailServerPage'
import { EmailNotificationsPage } from './EmailNotificationsPage'
import { UnconfirmedEmailBanner } from './UnconfirmedEmailBanner'

function json(status: number, body: unknown) {
  return Promise.resolve(new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } }))
}

const saved: EmailSettings = {
  enabled: true, source: 'database', host: 'smtp.example.com', port: 587, security: 'starttls', username: 'torq',
  password_set: true, from_address: 'torq@example.com', from_name: '',
  status: { last_success_at: null, last_error: 'email.auth_failed: 535 nope', last_error_at: '2026-10-30T10:00:00Z' },
  password_reset_enabled: true, password_reset_available: true, base_url_configured: true,
}

function serverFetch(settings: EmailSettings, test = { ok: true, error: null as string | null, detail: '' }) {
  return vi.spyOn(globalThis, 'fetch').mockImplementation((url, init) => {
    const u = typeof url === 'string' ? url : ''
    if (u.includes('/settings/email/deliveries')) return json(200, { items: [], total: 0 })
    if (u.endsWith('/settings/email/test')) return json(200, { result: test })
    if (u.endsWith('/settings/email') && init?.method === 'PUT') return json(200, { settings: { ...settings, ...JSON.parse(init.body as string) as object, password_set: true } })
    return json(200, { settings })
  })
}

afterEach(() => { vi.restoreAllMocks() })

describe('EmailServerPage', () => {
  it('keeps the stored password unless it is changed and shows the last error', async () => {
    const fetchSpy = serverFetch(saved)
    renderWithApp(<EmailServerPage />)
    expect(await screen.findByText('Password set')).toBeInTheDocument()
    expect(screen.getByText(/The mail server refused the username or password\. \(535 nope\)/)).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))
    await screen.findByText('Saved')
    const put = fetchSpy.mock.calls.find(([, i]) => i?.method === 'PUT')
    const body = JSON.parse(put?.[1]?.body as string) as Record<string, unknown>
    expect(body).not.toHaveProperty('password')
    expect(body).toMatchObject({ host: 'smtp.example.com', port: 587, security: 'starttls', enabled: true })
  })

  it('follows the usual port when the encryption changes and sends a new password', async () => {
    const fetchSpy = serverFetch({ ...saved, password_set: false, status: { last_success_at: null, last_error: null, last_error_at: null } })
    renderWithApp(<EmailServerPage />)
    await userEvent.selectOptions(await screen.findByLabelText('Encryption'), 'tls')
    expect(screen.getByLabelText('Port')).toHaveValue('465')
    await userEvent.type(screen.getByLabelText(/^Password/), 'hunter22')
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))
    await screen.findByText('Saved')
    const put = fetchSpy.mock.calls.find(([, i]) => i?.method === 'PUT')
    expect(JSON.parse(put?.[1]?.body as string)).toMatchObject({ security: 'tls', port: 465, password: 'hunter22' })
  })

  it('shows a server set by environment read-only and translates a failed test', async () => {
    serverFetch({ ...saved, source: 'environment' }, { ok: false, error: 'email.unreachable', detail: 'dial tcp: refused' })
    renderWithApp(<EmailServerPage />, { ...testSession, user: { ...testSession.user, email: 'me@example.com' } })
    expect(await screen.findByText(/set by the TORQ_SMTP_\* environment variables/)).toBeInTheDocument()
    expect(screen.getByLabelText('SMTP server')).toBeDisabled()
    expect(screen.getByLabelText('Send email')).toBeEnabled()
    expect(screen.getByLabelText('Recipient')).toHaveValue('me@example.com')
    await userEvent.click(screen.getByRole('button', { name: 'Send test email' }))
    expect(await screen.findByText(/The mail server can't be reached/)).toBeInTheDocument()
    expect(screen.getByText('dial tcp: refused')).toBeInTheDocument()
  })
})

describe('EmailNotificationsPage', () => {
  const mine: MyEmail = { email: '', due_soon: false, overdue: false, weekly: false, monthly: false }

  it('explains that email is not set up and disables the choices', async () => {
    vi.spyOn(globalThis, 'fetch').mockImplementation(() => json(200, mine))
    renderWithApp(<EmailNotificationsPage />)
    expect(await screen.findByText(/Email isn't set up on this server yet/)).toBeInTheDocument()
    expect(screen.getByLabelText('a reminder becomes overdue')).toBeDisabled()
    expect(screen.getByRole('button', { name: 'Send me a test email' })).toBeDisabled()
  })

  it('saves the address and choices', async () => {
    const fetchSpy = vi.spyOn(globalThis, 'fetch').mockImplementation((_, init) =>
      json(200, init?.method === 'PUT' ? JSON.parse(init.body as string) : mine))
    renderWithApp(<EmailNotificationsPage />, { ...testSession, instance: { ...testSession.instance, email_available: true } })
    await userEvent.type(await screen.findByLabelText(/Email address/), 'anna@example.com')
    await userEvent.click(screen.getByLabelText('a reminder becomes overdue'))
    await userEvent.click(screen.getByLabelText('weekly: a summary of due reminders'))
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))
    await screen.findByText('Saved')
    const put = fetchSpy.mock.calls.find(([, i]) => i?.method === 'PUT')
    expect(JSON.parse(put?.[1]?.body as string)).toEqual({ email: 'anna@example.com', due_soon: false, overdue: true, weekly: true, monthly: false })
  })

  it('shows an unconfirmed address and sends the confirmation again', async () => {
    const fetchSpy = vi.spyOn(globalThis, 'fetch').mockImplementation((url) =>
      typeof url === 'string' && url.endsWith('/me/email/confirmation') ? json(202, {}) : json(200, { ...mine, email: 'anna@example.com', confirmed: false }))
    renderWithApp(<EmailNotificationsPage />, { ...testSession, instance: { ...testSession.instance, email_available: true, email_confirmation: true } })
    expect(await screen.findByText('Not confirmed')).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Send confirmation email' }))
    expect(await screen.findByText(/Confirmation email sent/)).toBeInTheDocument()
    expect(fetchSpy.mock.calls.some(([u, i]) => u === '/api/v1/me/email/confirmation' && i?.method === 'POST')).toBe(true)
  })
})

describe('UnconfirmedEmailBanner', () => {
  const unconfirmed: MyEmail = { email: 'anna@example.com', due_soon: false, overdue: true, weekly: false, monthly: false, confirmed: false }
  const withEmail = { ...testSession, instance: { ...testSession.instance, email_available: true, email_confirmation: true } }

  function mockMine(value: MyEmail) {
    return vi.spyOn(globalThis, 'fetch').mockImplementation((url) =>
      typeof url === 'string' && url.endsWith('/me/email/confirmation') ? json(202, {}) : json(200, value))
  }

  function renderBanner(session = withEmail) {
    return renderWithApp(<MemoryRouter><UnconfirmedEmailBanner /></MemoryRouter>, session)
  }

  it('asks to confirm an address that gets reminders and sends the confirmation', async () => {
    const fetchSpy = mockMine(unconfirmed)
    renderBanner()
    expect(await screen.findByText(/Your email address anna@example.com isn't confirmed\. Confirm it/)).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Email settings' })).toHaveAttribute('href', '/settings/notifications')
    await userEvent.click(screen.getByRole('button', { name: 'Send confirmation email' }))
    expect(await screen.findByText(/Confirmation email sent/)).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Send confirmation email' })).toBeDisabled()
    expect(fetchSpy.mock.calls.some(([u, i]) => u === '/api/v1/me/email/confirmation' && i?.method === 'POST')).toBe(true)
  })

  it('asks for an administrator when confirmation links cannot be sent', async () => {
    mockMine(unconfirmed)
    renderBanner({ ...withEmail, instance: { ...withEmail.instance, email_confirmation: false } })
    expect(await screen.findByText(/Ask an administrator to enter your address under Users/)).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Send confirmation email' })).not.toBeInTheDocument()
  })

  it.each([
    ['the address is confirmed', { ...unconfirmed, confirmed: true }],
    ['no reminder email is chosen', { ...unconfirmed, overdue: false }],
  ])('stays hidden when %s', async (_, value) => {
    const fetchSpy = mockMine(value)
    const { container } = renderBanner()
    await waitFor(() => { expect(fetchSpy).toHaveBeenCalled() })
    await new Promise((r) => setTimeout(r, 20))
    expect(container).toBeEmptyDOMElement()
  })

  it('stays hidden without email on the server', () => {
    const fetchSpy = mockMine(unconfirmed)
    const { container } = renderBanner({ ...withEmail, instance: { ...withEmail.instance, email_available: false } })
    expect(container).toBeEmptyDOMElement()
    expect(fetchSpy).not.toHaveBeenCalled()
  })
})
