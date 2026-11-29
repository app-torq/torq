import { afterEach, describe, expect, it, vi } from 'vitest'
import { render, screen } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import i18n from '../i18n'
import { renderWithApp, testSession } from '../test/render'
import { LegalLinks } from './LegalLinks'

afterEach(() => { vi.restoreAllMocks() })

const legal = {
  legal_notice_url: 'https://garage.example/impressum', privacy_policy_url: null,
  links: [{ label: '<b>Kontakt</b>', url: 'https://garage.example/kontakt' }],
}

describe('LegalLinks', () => {
  it('shows the set links from the session, extras as plain text, in a new tab without referrer', () => {
    renderWithApp(<LegalLinks />, { ...testSession, instance: { ...testSession.instance, legal } })
    const notice = screen.getByRole('link', { name: 'Legal notice' })
    expect(notice).toHaveAttribute('href', 'https://garage.example/impressum')
    expect(notice).toHaveAttribute('target', '_blank')
    expect(notice).toHaveAttribute('rel', 'noopener noreferrer')
    expect(screen.queryByRole('link', { name: 'Privacy policy' })).toBeNull()
    expect(screen.getByRole('link', { name: '<b>Kontakt</b>' })).toHaveAttribute('href', 'https://garage.example/kontakt')
  })

  it('renders nothing when the links are off', () => {
    const { container } = renderWithApp(<LegalLinks />)
    expect(container).toBeEmptyDOMElement()
  })

  it('reads GET /instance when signed out, with German labels', async () => {
    void i18n.changeLanguage('de')
    vi.spyOn(globalThis, 'fetch').mockResolvedValue(new Response(JSON.stringify({
      ...testSession.instance, setup_required: false, legal: { ...legal, privacy_policy_url: 'https://garage.example/datenschutz', links: [] },
    }), { status: 200, headers: { 'Content-Type': 'application/json' } }))
    render(<QueryClientProvider client={new QueryClient()}><LegalLinks /></QueryClientProvider>)
    expect(await screen.findByRole('link', { name: 'Impressum' })).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Datenschutzerklärung' })).toHaveAttribute('href', 'https://garage.example/datenschutz')
    void i18n.changeLanguage('en')
  })
})
