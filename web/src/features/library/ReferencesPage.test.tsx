import { describe, expect, it } from 'vitest'
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter, useLocation } from 'react-router'
import type { Session } from '../../app/session'
import { renderWithApp, testSession } from '../../test/render'
import { ReferencesPage } from './ReferencesPage'

function Location() {
  const loc = useLocation()
  return <div data-testid="location">{loc.pathname + loc.search}</div>
}

function renderPage(search = '', user: Partial<Session['user']> = {}) {
  renderWithApp(
    <MemoryRouter initialEntries={[`/library/references${search}`]}><ReferencesPage /><Location /></MemoryRouter>,
    { ...testSession, user: { ...testSession.user, ...user } },
  )
}

const button = (name: string) => screen.getByRole('button', { name })
const heads = () => screen.getAllByRole('columnheader').map((h) => h.textContent)
/** The size cells in a thread's row. */
function cells(thread: string) {
  const row = screen.getByRole('rowheader', { name: thread }).closest('tr')
  return row ? within(row).getAllByRole('cell') : []
}
const sizes = (thread: string) => cells(thread).map((c) => c.textContent)
const cell = (thread: string, i: number) => cells(thread)[i]

describe('ReferencesPage', () => {
  it('keeps the topic in the URL', async () => {
    renderPage()
    expect(button('Tyre rotation')).toHaveAttribute('aria-pressed', 'true')
    await userEvent.click(button('Hex keys'))
    await waitFor(() => { expect(screen.getByTestId('location')).toHaveTextContent('/library/references?topic=hexkeys') })
    expect(screen.getByRole('table', { name: 'Hex key sizes by thread and screw type' })).toBeInTheDocument()
    expect(screen.queryByText('Forward cross')).toBeNull()
  })

  it('opens the topic from the URL and falls back to tyre rotation', () => {
    renderPage('?topic=nonsense')
    expect(button('Tyre rotation')).toHaveAttribute('aria-pressed', 'true')
  })

  it('is one of the library sections', () => {
    renderPage()
    const nav = screen.getByRole('navigation', { name: 'Library sections' })
    expect(within(nav).getAllByRole('link').map((l) => l.textContent)).toEqual(['Documents', 'References', 'Converter'])
    expect(within(nav).getByRole('link', { name: 'References' })).toHaveAttribute('aria-current', 'page')
  })
})

describe('TyreRotation', () => {
  it('shows the moves for the drive and tread', async () => {
    renderPage()
    expect(screen.getByRole('heading', { name: 'Forward cross' })).toBeInTheDocument()
    expect(screen.getByText('From rear left to front right')).toBeInTheDocument()
    expect(screen.queryByText(/X-pattern/)).toBeNull()

    await userEvent.click(button('AWD/4WD'))
    expect(screen.getByRole('heading', { name: 'Rearward cross' })).toBeInTheDocument()
    expect(screen.getByText('From front left to rear right')).toBeInTheDocument()
    expect(screen.getByText(/X-pattern/)).toBeInTheDocument()

    await userEvent.click(button('Directional'))
    expect(screen.getByRole('heading', { name: 'Front to back' })).toBeInTheDocument()
    expect(screen.getByText('From front left to rear left')).toBeInTheDocument()
    expect(screen.getByText(/direction of travel/)).toBeInTheDocument()
    expect(screen.queryByText(/X-pattern/)).toBeNull()
  })
})

describe('SocketTable', () => {
  it('lists metric sizes and highlights where DIN differs', async () => {
    renderPage('?topic=sockets')
    expect(button('Metric')).toHaveAttribute('aria-pressed', 'true')
    expect(heads()).toEqual(['Thread', 'ISO', 'DIN', 'JIS'])
    expect(sizes('M3')).toEqual(['5.5', '5.5', '–'])
    expect(sizes('M8')).toEqual(['13', '13', '12'])
    expect(sizes('M10')).toEqual(['16', '17', '14'])
    expect(cell('M10', 1)).toHaveClass('font-semibold')
    expect(cell('M8', 1)).not.toHaveClass('font-semibold')

    await userEvent.click(button('Inch'))
    expect(sizes('7/16″')).toEqual(['5/8″', '11/16″'])
    expect(cell('7/16″', 1)).toHaveClass('font-semibold')
    expect(sizes('3/4″')).toEqual(['1 1/8″', '1 1/8″'])
  })

  it('uses the user\'s number format', () => {
    renderPage('?topic=sockets', { number_format: 'comma' })
    expect(sizes('M3')).toEqual(['5,5', '5,5', '–'])
  })
})

describe('HexKeyTable', () => {
  it('starts with inch sizes for users who measure in inches', async () => {
    renderPage('?topic=hexkeys', { length_unit: 'in', number_format: 'comma' })
    expect(button('Inch')).toHaveAttribute('aria-pressed', 'true')
    expect(sizes('#4')).toEqual(['3/32″', '1/16″', '1/16″', '0,05″'])
    expect(sizes('7/16″')).toEqual(['3/8″', '–', '1/4″', '7/32″'])
    await userEvent.click(button('Metric'))
    expect(sizes('M2,5')).toEqual(['2', '1,5', '1,5', '1,3'])
    expect(sizes('M14')).toEqual(['12', '–', '–', '–'])
  })
})

describe('TyreSidewall', () => {
  const size = () => screen.getByRole('textbox', { name: 'Tyre size' })
  const dot = () => screen.getByRole('textbox', { name: 'DOT code' })
  /** What a marking or computed value means. */
  const meaning = (term: string) => screen.getByText(term, { selector: 'dt' }).nextElementSibling?.textContent

  it('explains every part of a size', async () => {
    renderPage('?topic=sidewall')
    expect(size()).toHaveAttribute('placeholder', '205/55 R16 91V')
    await userEvent.type(size(), '205/55 R16 91V')
    expect(meaning('205')).toBe('Width205 mm (8.1 in)')
    expect(meaning('55')).toContain('55%')
    expect(meaning('R')).toBe('ConstructionRadial')
    expect(meaning('16')).toBe('Rim diameter16 in')
    expect(meaning('91')).toContain('615 kg (1,356 lb)')
    expect(meaning('V')).toContain('240 km/h (149 mph)')
    expect(meaning('Sidewall height')).toBe('113 mm (4.4 in)')
    expect(meaning('Overall diameter')).toBe('632 mm (24.9 in)')
  })

  it('explains twin tyres, speeds above the scale and unlisted load indexes', async () => {
    renderPage('?topic=sidewall')
    await userEvent.type(size(), '225/75 R16C 121/120R')
    expect(meaning('121/120')).toContain('1,450 kg (3,197 lb) as a single tyre, 1,400 kg (3,086 lb) as a twin tyre')
    expect(meaning('C')).toContain('Commercial')
    await userEvent.clear(size())
    await userEvent.type(size(), '255/35 ZR19 (96Y)')
    expect(meaning('ZR')).toContain('Radial, over 240 km/h (149 mph)')
    expect(meaning('(Y)')).toContain('over 300 km/h (186 mph)')
    await userEvent.clear(size())
    await userEvent.type(size(), '315/80 R22.5 156/150L')
    expect(meaning('156/150')).toContain('load index 156, not in this table')
  })

  it('says when it does not recognise a size', async () => {
    renderPage('?topic=sidewall')
    expect(screen.queryByText(/Not recognised/)).toBeNull()
    await userEvent.type(size(), '205/55 R16 91X')
    expect(screen.getByText('Not recognised. Enter the size like 205/55 R16 91V.')).toBeInTheDocument()
    expect(screen.queryByText('Overall diameter')).toBeNull()
  })

  it('shows when a tyre was made and how old it is', async () => {
    renderPage('?topic=sidewall')
    await userEvent.type(dot(), 'DOT XXXX XXXX 0114')
    expect(screen.getByText('Made in week 1 of 2014')).toBeInTheDocument()
    expect(screen.getByText(/^DOT 0114 \(\d+ yrs\)$/)).toBeInTheDocument()
    expect(screen.getByText('Old (10+ yrs)')).toBeInTheDocument()
    await userEvent.clear(dot())
    await userEvent.type(dot(), '319')
    expect(screen.getByText(/^Not recognised\. Enter the week/)).toBeInTheDocument()
  })
})
