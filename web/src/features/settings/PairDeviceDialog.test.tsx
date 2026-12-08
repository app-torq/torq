import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { act, fireEvent, screen } from '@testing-library/react'
import type { DeviceLink } from '../../lib/types'
import { renderWithApp } from '../../test/render'
import { PairDeviceDialog } from './PairDeviceDialog'

const start = new Date('2026-12-08T18:00:00Z')

function link(server: string, code = 'abc', expires = '2026-12-08T18:02:00Z'): DeviceLink {
  return {
    code,
    expires_at: expires,
    server,
    url: `torq://pair?server=${encodeURIComponent(server)}&code=${code}`,
  }
}

function respond(...bodies: DeviceLink[]) {
  const spy = vi.spyOn(globalThis, 'fetch')
  for (const b of bodies) {
    spy.mockResolvedValueOnce(new Response(JSON.stringify(b), { status: 201, headers: { 'Content-Type': 'application/json' } }))
  }
  return spy
}

// Minting is the dialog's only request.
const mints = (spy: ReturnType<typeof respond>) => spy.mock.calls.length

beforeEach(() => {
  vi.useFakeTimers({ shouldAdvanceTime: true })
  vi.setSystemTime(start)
})

afterEach(() => {
  vi.useRealTimers()
  vi.restoreAllMocks()
})

describe('PairDeviceDialog', () => {
  it('mints a code on open and shows the QR code, the server and the time left', async () => {
    const spy = respond(link('https://torq.example'))
    renderWithApp(<PairDeviceDialog onClose={() => undefined} />)
    expect(await screen.findByRole('img', { name: 'QR code to sign in the torq app' })).toBeInTheDocument()
    expect(screen.getByText('https://torq.example')).toBeInTheDocument()
    expect(screen.getByText('Valid for 2:00')).toBeInTheDocument()
    expect(mints(spy)).toBe(1)
    expect(spy.mock.calls[0]?.[1]?.method).toBe('POST')
    expect(screen.queryByText(/can't reach/)).toBeNull()

    act(() => { vi.advanceTimersByTime(55_000) })
    expect(screen.getByText('Valid for 1:05')).toBeInTheDocument()
  })

  it('hides an expired code and mints a new one on request', async () => {
    const spy = respond(link('https://torq.example', 'one'), link('https://torq.example', 'two', '2026-12-08T18:04:00Z'))
    renderWithApp(<PairDeviceDialog onClose={() => undefined} />)
    await screen.findByRole('img')
    act(() => { vi.advanceTimersByTime(120_000) })
    expect(screen.queryByRole('img')).toBeNull()
    expect(screen.getByText(/This code has expired/)).toBeInTheDocument()

    fireEvent.click(screen.getByRole('button', { name: 'New code' }))
    expect(await screen.findByRole('img', { name: 'QR code to sign in the torq app' })).toBeInTheDocument()
    expect(screen.queryByText(/This code has expired/)).toBeNull()
    expect(mints(spy)).toBe(2)
  })

  it('warns when the server address is local to this computer', async () => {
    respond(link('http://localhost:8080'))
    renderWithApp(<PairDeviceDialog onClose={() => undefined} />)
    await screen.findByRole('img')
    expect(screen.getByRole('status')).toHaveTextContent("Your phone can't reach http://localhost:8080")
  })
})
