import { describe, expect, it } from 'vitest'
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter, useLocation } from 'react-router'
import type { Session } from '../../app/session'
import { renderWithApp, testSession } from '../../test/render'
import { ConverterPage } from './ConverterPage'

function Location() {
  const loc = useLocation()
  return <div data-testid="location">{loc.pathname + loc.search}</div>
}

function renderPage(search = '', user: Partial<Session['user']> = {}) {
  renderWithApp(
    <MemoryRouter initialEntries={[`/library/converter${search}`]}><ConverterPage /><Location /></MemoryRouter>,
    { ...testSession, user: { ...testSession.user, ...user } },
  )
}

const value = () => screen.getByRole('textbox', { name: 'Value' })
const from = () => screen.getByRole('combobox', { name: 'From' })
const to = () => screen.getByRole('combobox', { name: 'To' })
const result = () => screen.getByRole('status', { name: 'Result' })

async function type(text: string) {
  await userEvent.clear(value())
  await userEvent.type(value(), text)
}

describe('ConverterPage', () => {
  it('converts into the preferred unit and lists the other units', async () => {
    renderPage()
    expect(from()).toHaveValue('lbft')
    expect(to()).toHaveValue('nm')
    await type('100')
    expect(result()).toHaveTextContent('135.58 Nm')
    expect(within(screen.getByRole('list')).getAllByRole('listitem').map((li) => li.textContent)).toEqual(['135.58 Nm', '1,200 lb-in', '1,382.5 kgf·cm'])
  })

  it('starts from the user\'s units', () => {
    renderPage('', { torque_unit: 'lbft' })
    expect(from()).toHaveValue('nm')
    expect(to()).toHaveValue('lbft')
  })

  it('swaps the units with the button and when both would be the same', async () => {
    renderPage()
    await type('100')
    await userEvent.click(screen.getByRole('button', { name: 'Swap units' }))
    expect(result()).toHaveTextContent('73.756 lb-ft')
    await userEvent.selectOptions(from(), 'lbft')
    expect(to()).toHaveValue('nm')
    expect(result()).toHaveTextContent('135.58 Nm')
    await userEvent.selectOptions(to(), 'lbin')
    expect(from()).toHaveValue('lbft')
    expect(result()).toHaveTextContent('1,200 lb-in')
  })

  it('keeps the type in the URL', async () => {
    renderPage('?type=pressure')
    expect(screen.getByRole('button', { name: 'Pressure' })).toHaveAttribute('aria-pressed', 'true')
    expect(from()).toHaveValue('psi')
    expect(screen.queryByText(/US units/)).toBeNull()
    await userEvent.click(screen.getByRole('button', { name: 'Volume' }))
    await waitFor(() => { expect(screen.getByTestId('location')).toHaveTextContent('/library/converter?type=volume') })
    expect(from()).toHaveValue('qt')
    expect(to()).toHaveValue('l')
    expect(screen.getByText(/US units/)).toBeInTheDocument()
  })

  it('falls back to torque for an unknown type', () => {
    renderPage('?type=nonsense')
    expect(screen.getByRole('button', { name: 'Torque' })).toHaveAttribute('aria-pressed', 'true')
  })

  it('reads and shows numbers in the user\'s format', async () => {
    renderPage('', { number_format: 'comma' })
    await type('2,5')
    expect(result()).toHaveTextContent('3,3895 Nm')
  })

  it('explains values it cannot convert and stays quiet when empty', async () => {
    renderPage()
    await type('-5')
    expect(value()).toHaveAccessibleDescription('Enter a value of 0 or more.')
    expect(value()).toBeInvalid()
    expect(result()).toBeEmptyDOMElement()
    await type('abc')
    expect(value()).toHaveAccessibleDescription('Enter a valid number.')
    await userEvent.clear(value())
    expect(value()).toBeValid()
    expect(result()).toBeEmptyDOMElement()
  })

  it('accepts negative temperatures down to absolute zero', async () => {
    renderPage('?type=temperature')
    await type('-40')
    expect(result()).toHaveTextContent('-40 °C')
    await type('-500')
    expect(value()).toHaveAccessibleDescription('This is below absolute zero.')
  })

  it('links the library sections', () => {
    renderPage()
    const nav = screen.getByRole('navigation', { name: 'Library sections' })
    const documents = within(nav).getByRole('link', { name: 'Documents' })
    expect(documents).toHaveAttribute('href', '/library')
    expect(documents).not.toHaveAttribute('aria-current')
    const converter = within(nav).getByRole('link', { name: 'Converter' })
    expect(converter).toHaveAttribute('href', '/library/converter')
    expect(converter).toHaveAttribute('aria-current', 'page')
  })
})
