import { describe, expect, it, vi } from 'vitest'
import { screen } from '@testing-library/react'
import { renderWithApp, testSession } from '../../test/render'
import { DevicesPage } from './DevicesPage'

describe('DevicesPage', () => {
  it('shows only a notice in the demo and never asks the server', () => {
    const fetchSpy = vi.spyOn(globalThis, 'fetch')
    renderWithApp(<DevicesPage />, { ...testSession, instance: { ...testSession.instance, demo_mode: true } })
    expect(screen.getByRole('status')).toHaveTextContent('not available in the demo')
    expect(screen.queryByRole('table')).toBeNull()
    expect(screen.queryByRole('button', { name: 'Pair mobile app' })).toBeNull()
    expect(fetchSpy).not.toHaveBeenCalled()
    fetchSpy.mockRestore()
  })
})

describe('DevicesPage single sign-on', () => {
  it('marks sessions started through the provider', async () => {
    const fetchSpy = vi.spyOn(globalThis, 'fetch').mockImplementation(() => Promise.resolve(new Response(JSON.stringify({ items: [
      { id: 1, device_name: '', browser: 'Firefox', os: 'macOS', created_at: '2026-11-30T10:00:00Z', last_seen_at: '2026-11-30T10:00:00Z', ip: '10.0.0.1', current: true, sign_in_method: 'oidc' },
      { id: 2, device_name: '', browser: 'Safari', os: 'iOS', created_at: '2026-11-30T10:00:00Z', last_seen_at: '2026-11-30T10:00:00Z', ip: '10.0.0.2', current: false, sign_in_method: 'local' },
    ], total: 2 }), { status: 200, headers: { 'Content-Type': 'application/json' } })))
    renderWithApp(<DevicesPage />)
    expect(await screen.findAllByText('via single sign-on')).toHaveLength(1)
    fetchSpy.mockRestore()
  })
})
