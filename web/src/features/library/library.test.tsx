import { afterEach, describe, expect, it, vi } from 'vitest'
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { Link, MemoryRouter, Route, Routes, useLocation } from 'react-router'
import type { LibraryDocument, LibraryPage, Permission, Vehicle } from '../../lib/types'
import { renderWithApp, testSession } from '../../test/render'
import { LibraryPage as LibraryListPage } from './LibraryPage'
import { DocumentViewer } from './DocumentViewer'
import { openPdf, renderPage } from './pdf'

vi.mock('./pdf', () => ({
  openPdf: vi.fn(() => ({ promise: Promise.resolve({ numPages: 3, doc: {} }), cancel: vi.fn() })),
  renderPage: vi.fn(() => ({ promise: Promise.resolve(), cancel: vi.fn() })),
  renderTextLayer: vi.fn(() => ({ promise: Promise.resolve({ runs: [], spans: [] }), cancel: vi.fn() })),
}))

function vehicle(id: number, model: string, permissions: Permission[]): Vehicle {
  return {
    id, vehicle_type: 'car', make: 'VW', model, chassis_code: '', model_year: null, engine_code: '',
    vin: null, license_plate: null, hsn: null, tsn: null, displacement_cc: null, power_kw: null, power_w: null, fuel_type: null,
    current_odometer_km: 84000, odometer_unit: 'km', has_odometer: true, hour_meters: [], displacement_unit: null, power_unit: null,
    avatar_url: null, archived: false, reminder_counts: { due_soon: 0, overdue: 0 }, created_at: 'x', updated_at: 'x', permissions,
  }
}

function doc(p: Partial<LibraryDocument>): LibraryDocument {
  return {
    id: 1, vehicle_id: 4, title: 'Golf workshop manual', note: '', file_name: 'golf.pdf', size_bytes: 12 * 1024 * 1024,
    page_count: 120, pages_without_text: 0, source: 'upload', source_path: '', status: 'ready', failure: '', bookmark_count: 0,
    created_by_id: 1, created_at: '2026-12-01T10:00:00Z', updated_at: '2026-12-01T10:00:00Z', indexed_at: '2026-12-01T10:01:00Z',
    can_edit: true, can_delete: true, ...p,
  }
}

function json(body: unknown, status = 200) {
  return new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } })
}

/** Answers API calls by path; unknown paths fail the test loudly. */
function mockApi(routes: Record<string, unknown>) {
  return vi.spyOn(globalThis, 'fetch').mockImplementation((input) => {
    const url = new URL(typeof input === 'string' ? input : input instanceof URL ? input.href : input.url, 'http://torq.test')
    const path = url.pathname.replace('/api/v1', '')
    if (path in routes) return Promise.resolve(json(routes[path]))
    return Promise.resolve(json({ error: { code: 'not_found' } }, 404))
  })
}

function Location() {
  const loc = useLocation()
  return <output data-testid="location">{loc.pathname + loc.search}</output>
}

const vehicles = { items: [vehicle(4, 'Golf', ['library.write', 'library.delete']), vehicle(5, 'Polo', [])], total: 2 }

afterEach(() => { vi.restoreAllMocks() })

describe('LibraryPage', () => {
  it('lists documents with vehicle, pages, status and pages without text', async () => {
    mockApi({
      '/vehicles': vehicles,
      '/library/documents': {
        items: [
          doc({ pages_without_text: 4 }),
          doc({ id: 2, vehicle_id: null, title: 'Fuse box diagram', status: 'indexing', page_count: 0 }),
          doc({ id: 3, title: 'Old TSB', status: 'failed', failure: 'library.encrypted', page_count: 0, can_edit: false, can_delete: false }),
        ],
      },
    })
    renderWithApp(<MemoryRouter initialEntries={['/library']}><LibraryListPage /></MemoryRouter>)
    const rows = await screen.findAllByTestId('library-document')
    expect(rows).toHaveLength(3)
    const [manual, fuse, tsb] = rows as [HTMLElement, HTMLElement, HTMLElement]
    expect(within(manual).getByRole('link', { name: /Golf workshop manual/ })).toHaveAttribute('href', '/library/1')
    expect(within(manual).getByText(/VW Golf · 120 pages · 12 MB · Uploaded/)).toBeInTheDocument()
    expect(within(manual).getByText('Ready')).toBeInTheDocument()
    expect(within(manual).getByText('4 of 120 pages have no text')).toBeInTheDocument()
    expect(within(manual).getByRole('link', { name: 'Download' })).toHaveAttribute('href', '/api/v1/library/documents/1/file?download=1')
    expect(within(manual).getByRole('button', { name: 'Index again' })).toBeInTheDocument()
    expect(within(fuse).getByText(/All vehicles/)).toBeInTheDocument()
    expect(within(fuse).getByText('Indexing…')).toBeInTheDocument()
    expect(within(fuse).queryByRole('button', { name: 'Index again' })).toBeNull()
    expect(within(tsb).getByText('Could not be read')).toBeInTheDocument()
    expect(within(tsb).getByText(/password-protected/)).toBeInTheDocument()
    expect(within(tsb).queryByRole('button', { name: 'Edit' })).toBeNull()
    expect(within(tsb).queryByRole('button', { name: 'Delete' })).toBeNull()
  })

  it('explains the library when it is empty', async () => {
    mockApi({ '/vehicles': vehicles, '/library/documents': { items: [] } })
    renderWithApp(<MemoryRouter initialEntries={['/library']}><LibraryListPage /></MemoryRouter>)
    expect(await screen.findByText(/workshop manuals, wiring diagrams/)).toBeInTheDocument()
  })

  it('links search hits to their page', async () => {
    const fetch = mockApi({
      '/vehicles': vehicles,
      '/library/documents': { items: [doc({})] },
      '/library/search': {
        items: [{ document_id: 1, document_title: 'Golf workshop manual', vehicle_id: 4, page: 412, excerpt: '…tighten the caliper bolt to 35 Nm…', match: 'caption' }],
        truncated: false,
      },
    })
    renderWithApp(<MemoryRouter initialEntries={['/library?vehicle=4']}><LibraryListPage /></MemoryRouter>)
    await userEvent.type(screen.getByRole('searchbox', { name: 'Search the library' }), 'caliper')
    const hit = await screen.findByTestId('library-hit')
    expect(hit).toHaveAttribute('href', '/library/1?page=412&q=caliper')
    expect(within(hit).getByText('Page 412')).toBeInTheDocument()
    expect(within(hit).getByText('Caption')).toBeInTheDocument()
    expect(within(hit).getByText('caliper').tagName).toBe('MARK')
    const searchCall = fetch.mock.calls.map(([u]) => (typeof u === 'string' ? u : '')).find((u) => u.includes('/library/search'))
    expect(searchCall).toContain('q=caliper')
    expect(searchCall).toContain('vehicle_id=4')
  })

  it('clears the search when the URL drops ?q= (the Library nav link)', async () => {
    mockApi({
      '/vehicles': vehicles,
      '/library/documents': { items: [doc({})] },
      '/library/search': {
        items: [{ document_id: 1, document_title: 'Golf workshop manual', vehicle_id: 4, page: 12, excerpt: 'blinker relay', match: 'text' }],
        truncated: false,
      },
    })
    renderWithApp(
      <MemoryRouter initialEntries={['/library?q=blinker']}>
        <Link to="/library">Library</Link>
        <LibraryListPage />
        <Location />
      </MemoryRouter>,
    )
    const box = screen.getByRole('searchbox', { name: 'Search the library' })
    expect(box).toHaveValue('blinker')
    expect(await screen.findByTestId('library-hit')).toBeInTheDocument()

    await userEvent.click(screen.getByRole('link', { name: 'Library' }))
    expect(box).toHaveValue('')
    expect(await screen.findByTestId('library-document')).toBeInTheDocument()
    await new Promise((r) => setTimeout(r, 400))
    expect(screen.getByTestId('location')).toHaveTextContent(/^\/library$/)
    expect(box).toHaveValue('')
  })

  describe('document filter', () => {
    const docs = [
      doc({ id: 3, title: 'Owner\'s manual' }),
      doc({ id: 7, title: 'MBUX manual' }),
      doc({ id: 9, vehicle_id: null, title: 'Fuse box diagram' }),
    ]
    const searchCalls = (fetch: ReturnType<typeof mockApi>) =>
      fetch.mock.calls.map(([u]) => (typeof u === 'string' ? u : '')).filter((u) => u.includes('/library/search'))

    it('limits the search to the chosen documents and keeps them in the URL', async () => {
      const fetch = mockApi({
        '/vehicles': vehicles,
        '/library/documents': { items: docs },
        '/library/search': { items: [{ document_id: 7, document_title: 'MBUX manual', vehicle_id: 4, page: 3, excerpt: 'blinker', match: 'text' }], truncated: false },
      })
      renderWithApp(<MemoryRouter initialEntries={['/library']}><LibraryListPage /><Location /></MemoryRouter>)
      await screen.findAllByTestId('library-document')
      await userEvent.click(screen.getByRole('button', { name: 'All documents' }))
      const dialog = screen.getByRole('dialog')
      await userEvent.click(within(dialog).getByRole('checkbox', { name: 'Owner\'s manual' }))
      await userEvent.click(within(dialog).getByRole('checkbox', { name: 'MBUX manual' }))
      await userEvent.click(within(dialog).getByRole('button', { name: 'Done' }))
      expect(screen.getByTestId('location')).toHaveTextContent('/library?doc=3&doc=7')
      expect(screen.getByRole('button', { name: '2 documents' })).toBeInTheDocument()

      await userEvent.type(screen.getByRole('searchbox', { name: 'Search the library' }), 'blinker')
      await screen.findByTestId('library-hit')
      const call = searchCalls(fetch).at(-1) ?? ''
      expect(new URL(call, 'http://torq.test').searchParams.getAll('document_id')).toEqual(['3', '7'])
      expect(call).not.toContain('general=')
    })

    it('shows chosen documents as chips that can be removed', async () => {
      const fetch = mockApi({ '/vehicles': vehicles, '/library/documents': { items: docs }, '/library/search': { items: [], truncated: false } })
      renderWithApp(<MemoryRouter initialEntries={['/library?q=blinker&doc=3&doc=7']}><LibraryListPage /><Location /></MemoryRouter>)
      const chips = await screen.findByRole('list', { name: 'Searched documents' })
      expect(within(chips).getAllByRole('listitem').map((li) => li.textContent)).toEqual(['Owner\'s manual', 'MBUX manual'])
      await userEvent.click(screen.getByRole('button', { name: 'Remove Owner\'s manual from the search' }))
      expect(screen.getByTestId('location')).toHaveTextContent('/library?q=blinker&doc=7')
      await waitFor(() => {
        expect(new URL(searchCalls(fetch).at(-1) ?? '', 'http://torq.test').searchParams.getAll('document_id')).toEqual(['7'])
      })
    })

    it('drops chosen documents when the vehicle filter changes', async () => {
      mockApi({ '/vehicles': vehicles, '/library/documents': { items: docs } })
      renderWithApp(<MemoryRouter initialEntries={['/library?doc=3']}><LibraryListPage /><Location /></MemoryRouter>)
      await screen.findByRole('list', { name: 'Searched documents' })
      await userEvent.selectOptions(screen.getByRole('combobox', { name: 'Vehicle' }), '5')
      expect(screen.getByTestId('location')).toHaveTextContent(/^\/library\?vehicle=5$/)
    })

    it('asks the server for general documents and shows its hits as they are', async () => {
      const fetch = mockApi({
        '/vehicles': vehicles,
        '/library/documents': { items: [docs[2]] },
        '/library/search': {
          items: [
            { document_id: 9, document_title: 'Fuse box diagram', vehicle_id: null, page: 1, excerpt: 'blinker fuse', match: 'text' },
            { document_id: 3, document_title: 'Owner\'s manual', vehicle_id: 4, page: 2, excerpt: 'blinker', match: 'text' },
          ],
          truncated: false,
        },
      })
      renderWithApp(<MemoryRouter initialEntries={['/library?vehicle=general&q=blinker']}><LibraryListPage /></MemoryRouter>)
      await waitFor(() => { expect(screen.getAllByTestId('library-hit')).toHaveLength(2) })
      expect(searchCalls(fetch).at(-1)).toContain('general=true')
    })

    it('clears documents and query when the Library link is followed', async () => {
      mockApi({ '/vehicles': vehicles, '/library/documents': { items: docs }, '/library/search': { items: [], truncated: false } })
      renderWithApp(
        <MemoryRouter initialEntries={['/library?q=blinker&doc=3']}>
          <Link to="/library">Library</Link>
          <LibraryListPage />
          <Location />
        </MemoryRouter>,
      )
      await screen.findByRole('list', { name: 'Searched documents' })
      await userEvent.click(screen.getByRole('link', { name: 'Library' }))
      expect(screen.queryByRole('list', { name: 'Searched documents' })).toBeNull()
      expect(screen.getByRole('button', { name: 'All documents' })).toBeInTheDocument()
      expect(screen.getByRole('searchbox', { name: 'Search the library' })).toHaveValue('')
      await new Promise((r) => setTimeout(r, 400))
      expect(screen.getByTestId('location')).toHaveTextContent(/^\/library$/)
    })
  })

  it('offers only allowed targets and checks the size before uploading', async () => {
    mockApi({ '/vehicles': vehicles, '/library/documents': { items: [] } })
    const session = {
      user: { ...testSession.user, role: 'member' as const, permissions: ['library.view', 'library.write'] as Permission[] },
      instance: { ...testSession.instance, library_max_upload_mb: 1 },
    }
    const xhr = vi.spyOn(XMLHttpRequest.prototype, 'send')
    renderWithApp(<MemoryRouter initialEntries={['/library']}><LibraryListPage /></MemoryRouter>, session)
    await userEvent.click(await screen.findByRole('button', { name: 'Upload PDF' }))
    const dialog = screen.getByRole('dialog')
    const target = within(dialog).getByRole('combobox', { name: 'Vehicle' })
    await waitFor(() => { expect(within(target).getAllByRole('option').map((o) => o.textContent)).toEqual(['VW Golf']) })

    const big = new File([new Uint8Array(2 * 1024 * 1024)], 'Golf manual.pdf', { type: 'application/pdf' })
    await userEvent.upload(within(dialog).getByLabelText('PDF file'), big)
    expect(within(dialog).getByRole('textbox', { name: 'Title' })).toHaveValue('Golf manual')
    expect(within(dialog).getByRole('alert')).toHaveTextContent('The PDF is larger than 1 MB.')
    await userEvent.click(within(dialog).getByRole('button', { name: 'Upload' }))
    expect(xhr).not.toHaveBeenCalled()
  })

  it('offers all vehicles to library managers', async () => {
    mockApi({ '/vehicles': vehicles, '/library/documents': { items: [] } })
    renderWithApp(<MemoryRouter initialEntries={['/library']}><LibraryListPage /></MemoryRouter>)
    await userEvent.click(await screen.findByRole('button', { name: 'Upload PDF' }))
    const target = within(screen.getByRole('dialog')).getByRole('combobox', { name: 'Vehicle' })
    await waitFor(() => { expect(within(target).getAllByRole('option').map((o) => o.textContent)).toEqual(['All vehicles', 'VW Golf']) })
  })
})

describe('DocumentViewer', () => {
  const pages: LibraryPage[] = [
    { page: 1, has_text: true, text_source: 'pdf', caption: '' },
    { page: 2, has_text: false, text_source: 'none', caption: '' },
    { page: 3, has_text: true, text_source: 'pdf', caption: '' },
  ]

  function renderViewer(entry: string, session = testSession) {
    mockApi({
      '/vehicles': vehicles,
      '/library/documents/7': { document: doc({ id: 7, page_count: 3, pages_without_text: 1 }) },
      '/library/documents/7/pages': { items: pages },
      '/library/documents/7/bookmarks': { items: [] },
    })
    return renderWithApp(
      <MemoryRouter initialEntries={[entry]}>
        <Routes>
          <Route path="/library/:id" element={<><DocumentViewer /><Location /></>} />
        </Routes>
      </MemoryRouter>,
      session,
    )
  }

  it('opens the requested page and keeps ?page= in sync', async () => {
    renderViewer('/library/7?page=2')
    expect(await screen.findByRole('heading', { name: 'Golf workshop manual' })).toBeInTheDocument()
    await waitFor(() => { expect(openPdf).toHaveBeenCalledWith('/api/v1/library/documents/7/file') })
    expect(await screen.findByText('of 3')).toBeInTheDocument()
    expect(screen.getByRole('textbox', { name: 'Page number' })).toHaveValue('2')

    await userEvent.click(screen.getByRole('button', { name: 'Next page' }))
    expect(screen.getByTestId('location')).toHaveTextContent('/library/7?page=3')
    expect(screen.getByRole('button', { name: 'Next page' })).toBeDisabled()

    await userEvent.keyboard('{ArrowLeft}')
    expect(screen.getByTestId('location')).toHaveTextContent('/library/7?page=2')

    const list = screen.getByRole('navigation', { name: 'Pages' })
    await userEvent.click(within(list).getByRole('button', { name: /Page 1/ }))
    expect(screen.getByTestId('location')).toHaveTextContent('/library/7?page=1')
    expect(within(list).getByRole('button', { name: /Page 1/ })).toHaveAttribute('aria-current', 'page')

    const input = screen.getByRole('textbox', { name: 'Page number' })
    await userEvent.clear(input)
    await userEvent.type(input, '3{Enter}')
    expect(screen.getByTestId('location')).toHaveTextContent('/library/7?page=3')
    expect(renderPage).not.toHaveBeenCalledWith(expect.anything(), 4, expect.anything(), expect.anything())
  })

  it('ignores a failure from a cancelled PDF load', async () => {
    // The first load never settles until cancelled, then rejects; switching documents cancels it.
    vi.mocked(openPdf).mockImplementationOnce(() => {
      let reject: (e: unknown) => void = () => undefined
      const promise = new Promise<never>((_, rej) => { reject = rej })
      return { promise, cancel: vi.fn(() => { reject(new Error('cancelled')) }) }
    })
    mockApi({
      '/vehicles': vehicles,
      '/library/documents/7': { document: doc({ id: 7, page_count: 3 }) },
      '/library/documents/7/pages': { items: pages },
      '/library/documents/7/bookmarks': { items: [] },
      '/library/documents/8': { document: doc({ id: 8, title: 'Fuse box diagram', page_count: 3 }) },
      '/library/documents/8/pages': { items: pages },
      '/library/documents/8/bookmarks': { items: [] },
    })
    renderWithApp(
      <MemoryRouter initialEntries={['/library/7']}>
        <Link to="/library/8">Other</Link>
        <Routes><Route path="/library/:id" element={<DocumentViewer />} /></Routes>
      </MemoryRouter>,
    )
    await waitFor(() => { expect(openPdf).toHaveBeenCalledWith('/api/v1/library/documents/7/file') })
    await userEvent.click(screen.getByRole('link', { name: 'Other' }))
    expect(await screen.findByRole('heading', { name: 'Fuse box diagram' })).toBeInTheDocument()
    await waitFor(() => { expect(openPdf).toHaveBeenCalledWith('/api/v1/library/documents/8/file') })
    await waitFor(() => { expect(screen.queryByText('Loading the document…')).toBeNull() })
    expect(screen.queryByText("The PDF couldn't be shown.")).toBeNull()
  })

  it('marks pages without text and explains that OCR is not available', async () => {
    renderViewer('/library/7?page=2')
    const list = await screen.findByRole('navigation', { name: 'Pages' })
    expect(await within(list).findByLabelText('No text')).toBeInTheDocument()
    expect(await screen.findByText(/This page has no text/)).toHaveTextContent(/OCRmyPDF/)
    await userEvent.click(screen.getByRole('button', { name: 'Next page' }))
    expect(screen.queryByText(/This page has no text/)).toBeNull()
  })

  it('points to reindexing when OCR is available', async () => {
    renderViewer('/library/7?page=2', { ...testSession, instance: { ...testSession.instance, ocr: true } })
    expect(await screen.findByText(/This page has no text/)).toHaveTextContent(/Index again/)
  })

  it('shows the highlighted term while flipping pages and clears it', async () => {
    renderViewer('/library/7?page=1&q=blinker')
    const control = await screen.findByTestId('library-highlight')
    expect(control).toHaveTextContent('Highlighting: blinker')
    await userEvent.click(screen.getByRole('button', { name: 'Next page' }))
    expect(screen.getByTestId('location')).toHaveTextContent('/library/7?page=2&q=blinker')
    expect(screen.getByTestId('library-highlight')).toBeInTheDocument()
    await userEvent.click(within(control).getByRole('button', { name: 'Clear highlighting' }))
    expect(screen.getByTestId('location')).toHaveTextContent(/^\/library\/7\?page=2$/)
    expect(screen.queryByTestId('library-highlight')).toBeNull()
  })

  it('shows no highlighting control without a query', async () => {
    renderViewer('/library/7?page=1')
    expect(await screen.findByText('of 3')).toBeInTheDocument()
    expect(screen.queryByTestId('library-highlight')).toBeNull()
  })

  it('clamps a page beyond the end', async () => {
    renderViewer('/library/7?page=99')
    await waitFor(() => { expect(screen.getByTestId('location')).toHaveTextContent('/library/7?page=3') })
  })

  describe('captions and bookmarks', () => {
    interface Call { method: string; path: string; body: unknown }

    /** A small in-memory server for the document's pages and bookmarks that records every write. */
    function renderNotes(entry: string, opts: { canEdit?: boolean; session?: typeof testSession } = {}) {
      const state = {
        pages: pages.map((p) => (p.page === 3 ? { ...p, caption: 'fuse box' } : p)),
        bookmarks: [{ id: 50, page: 3, label: 'Fuses', created_at: '2026-12-01T10:00:00Z' }],
      }
      const calls: Call[] = []
      vi.spyOn(globalThis, 'fetch').mockImplementation((input, init) => {
        const url = new URL(typeof input === 'string' ? input : input instanceof URL ? input.href : input.url, 'http://torq.test')
        const path = url.pathname.replace('/api/v1', '')
        const method = init?.method ?? 'GET'
        const body: unknown = typeof init?.body === 'string' ? JSON.parse(init.body) : undefined
        if (method !== 'GET') calls.push({ method, path, body })
        if (path === '/vehicles') return Promise.resolve(json(vehicles))
        if (path === '/library/documents/7') {
          return Promise.resolve(json({ document: doc({ id: 7, page_count: 3, bookmark_count: state.bookmarks.length, can_edit: opts.canEdit ?? true }) }))
        }
        if (path === '/library/documents/7/pages') return Promise.resolve(json({ items: state.pages }))
        const caption = /^\/library\/documents\/7\/pages\/(\d+)\/caption$/.exec(path)
        if (caption && method === 'PUT') {
          const n = Number(caption[1])
          state.pages = state.pages.map((p) => (p.page === n ? { ...p, caption: (body as { caption: string }).caption } : p))
          return Promise.resolve(json({ page: state.pages.find((p) => p.page === n) }))
        }
        if (path === '/library/documents/7/bookmarks') {
          if (method === 'POST') {
            const b = { id: 51, created_at: '2026-12-02T10:00:00Z', ...(body as { page: number; label: string }) }
            state.bookmarks = [...state.bookmarks, b].sort((x, y) => x.page - y.page)
            return Promise.resolve(json({ bookmark: b }, 201))
          }
          return Promise.resolve(json({ items: state.bookmarks }))
        }
        const bookmark = /^\/library\/bookmarks\/(\d+)$/.exec(path)
        if (bookmark && method === 'DELETE') {
          state.bookmarks = state.bookmarks.filter((b) => b.id !== Number(bookmark[1]))
          return Promise.resolve(new Response(null, { status: 204 }))
        }
        return Promise.resolve(json({ error: { code: 'not_found' } }, 404))
      })
      renderWithApp(
        <MemoryRouter initialEntries={[entry]}>
          <Routes>
            <Route path="/library/:id" element={<><DocumentViewer /><Location /></>} />
          </Routes>
        </MemoryRouter>,
        opts.session ?? testSession,
      )
      return calls
    }

    it('saves and clears the caption of the current page', async () => {
      const calls = renderNotes('/library/7?page=1')
      const box = await screen.findByRole('textbox', { name: 'Caption' })
      expect(screen.getByText('0 / 500')).toBeInTheDocument()
      await userEvent.type(box, '  rear light wiring ')
      await userEvent.click(screen.getByRole('button', { name: 'Save' }))
      await waitFor(() => {
        expect(calls).toContainEqual({ method: 'PUT', path: '/library/documents/7/pages/1/caption', body: { caption: 'rear light wiring' } })
      })
      const list = screen.getByRole('navigation', { name: 'Pages' })
      await waitFor(() => {
        expect(within(within(list).getByRole('button', { name: /Page 1/ })).getByLabelText('Has a caption')).toBeInTheDocument()
      })

      await userEvent.click(screen.getByRole('button', { name: 'Clear' }))
      await waitFor(() => {
        expect(calls).toContainEqual({ method: 'PUT', path: '/library/documents/7/pages/1/caption', body: { caption: '' } })
      })
    })

    it('bookmarks the current page with a label, lists it and deletes bookmarks', async () => {
      const calls = renderNotes('/library/7?page=2')
      const list = await screen.findByRole('navigation', { name: 'Pages' })
      expect(await within(within(list).getByRole('button', { name: /Page 3/ })).findByLabelText('Bookmarked')).toBeInTheDocument()
      expect(within(within(list).getByRole('button', { name: /Page 3/ })).getByLabelText('Has a caption')).toBeInTheDocument()
      expect(screen.getAllByTestId('library-bookmark')).toHaveLength(1)

      await userEvent.click(screen.getByRole('button', { name: 'Bookmark this page' }))
      await userEvent.type(screen.getByRole('textbox', { name: 'Bookmark label' }), 'Rear lights')
      await userEvent.click(screen.getByRole('button', { name: 'Add bookmark' }))
      await waitFor(() => {
        expect(calls).toContainEqual({ method: 'POST', path: '/library/documents/7/bookmarks', body: { page: 2, label: 'Rear lights' } })
      })
      await waitFor(() => { expect(screen.getAllByTestId('library-bookmark')).toHaveLength(2) })
      expect(screen.getByRole('button', { name: 'Remove bookmark' })).toBeInTheDocument()

      // The bookmark list jumps to its page.
      await userEvent.click(screen.getByRole('button', { name: /Page 3\s*Fuses/ }))
      expect(screen.getByTestId('location')).toHaveTextContent('/library/7?page=3')

      await userEvent.click(screen.getByRole('button', { name: 'Delete the bookmark on page 3' }))
      await waitFor(() => { expect(calls).toContainEqual({ method: 'DELETE', path: '/library/bookmarks/50', body: undefined }) })
      await waitFor(() => { expect(screen.getAllByTestId('library-bookmark')).toHaveLength(1) })
    })

    it('shows captions and bookmarks read-only without can_edit', async () => {
      renderNotes('/library/7?page=3', { canEdit: false })
      expect(await screen.findByText('fuse box')).toBeInTheDocument()
      expect(await screen.findByTestId('library-bookmark')).toBeInTheDocument()
      expect(screen.queryByRole('textbox', { name: 'Caption' })).toBeNull()
      expect(screen.queryByRole('button', { name: 'Remove bookmark' })).toBeNull()
      expect(screen.queryByRole('button', { name: /Delete the bookmark/ })).toBeNull()
      expect(screen.queryByRole('button', { name: /Edit the bookmark/ })).toBeNull()
    })

    it('hides write controls in the demo', async () => {
      renderNotes('/library/7?page=1', { session: { ...testSession, instance: { ...testSession.instance, demo_mode: true } } })
      expect(await screen.findByTestId('library-bookmark')).toBeInTheDocument()
      expect(screen.queryByRole('textbox', { name: 'Caption' })).toBeNull()
      expect(screen.queryByRole('button', { name: 'Bookmark this page' })).toBeNull()
    })
  })
})

describe('WebdavImportDialog', () => {
  const session = { ...testSession, instance: { ...testSession.instance, webdav: { label: 'Nextcloud' } } }

  /** Answers by path and method; listings by their ?path=, imports by the file. */
  function mockDav(opts: { creds: unknown; listings?: Record<string, unknown>; imports?: Record<string, { status: number; body: unknown }> }) {
    return vi.spyOn(globalThis, 'fetch').mockImplementation((input, init) => {
      const url = new URL(typeof input === 'string' ? input : input instanceof URL ? input.href : input.url, 'http://torq.test')
      const path = url.pathname.replace('/api/v1', '')
      if (path === '/vehicles') return Promise.resolve(json(vehicles))
      if (path === '/library/documents') return Promise.resolve(json({ items: [] }))
      if (path === '/me/webdav') return Promise.resolve(json(opts.creds))
      if (path === '/library/webdav/files') {
        const listing = opts.listings?.[url.searchParams.get('path') ?? '']
        return Promise.resolve(listing ? json(listing) : json({ error: { code: 'not_found' } }, 404))
      }
      if (path === '/library/webdav/import' && init?.method === 'POST') {
        const { path: file } = JSON.parse(init.body as string) as { path: string }
        const answer = opts.imports?.[file] ?? { status: 404, body: { error: { code: 'not_found' } } }
        return Promise.resolve(json(answer.body, answer.status))
      }
      return Promise.resolve(json({ error: { code: 'not_found' } }, 404))
    })
  }

  function open() {
    renderWithApp(<MemoryRouter initialEntries={['/library']}><LibraryListPage /></MemoryRouter>, session)
    return screen.findByRole('button', { name: 'Import from Nextcloud' })
  }

  it('is not offered when the integration is off', async () => {
    mockApi({ '/vehicles': vehicles, '/library/documents': { items: [] } })
    renderWithApp(<MemoryRouter initialEntries={['/library']}><LibraryListPage /></MemoryRouter>)
    expect(await screen.findByRole('button', { name: 'Upload PDF' })).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /Import from/ })).toBeNull()
  })

  it('points to the settings without stored credentials', async () => {
    mockDav({ creds: { configured: false } })
    await userEvent.click(await open())
    const dialog = screen.getByRole('dialog')
    expect(await within(dialog).findByText(/Connect your Nextcloud account first/)).toBeInTheDocument()
    expect(within(dialog).getByRole('link', { name: 'Open settings' })).toHaveAttribute('href', '/settings/security')
  })

  it('browses into folders and back up', async () => {
    mockDav({
      creds: { configured: true, username: 'kim', verified_at: '2026-12-10T09:00:00Z' },
      listings: {
        '': { path: '', items: [{ name: 'Cars', path: 'Cars', type: 'folder' }] },
        Cars: { path: 'Cars', items: [{ name: 'Golf manual.pdf', path: 'Cars/Golf manual.pdf', type: 'file', size_bytes: 3 * 1024 * 1024, modified_at: '2026-11-02T08:00:00Z' }] },
      },
    })
    await userEvent.click(await open())
    const dialog = screen.getByRole('dialog')
    await userEvent.click(await within(dialog).findByRole('button', { name: 'Cars' }))
    const file = await within(dialog).findByRole('checkbox', { name: /Golf manual\.pdf/ })
    expect(within(dialog).getByText(/3 MB/)).toBeInTheDocument()
    const crumbs = within(dialog).getByRole('navigation', { name: 'Folder' })
    expect(within(crumbs).getByRole('button', { name: 'Nextcloud' })).toBeInTheDocument()
    expect(within(crumbs).getByText('Cars')).toHaveAttribute('aria-current', 'location')
    await userEvent.click(file)
    expect(within(dialog).getByRole('button', { name: 'Import 1 file' })).toBeEnabled()
    await userEvent.click(within(dialog).getByRole('button', { name: 'Up' }))
    expect(await within(dialog).findByRole('button', { name: 'Cars' })).toBeInTheDocument()
    expect(within(dialog).getByRole('button', { name: 'Import 0 files' })).toBeDisabled()
  })

  it('imports files one by one and reports each result', async () => {
    const fetch = mockDav({
      creds: { configured: true, username: 'kim', verified_at: '2026-12-10T09:00:00Z' },
      listings: {
        '': { path: '', items: [
          { name: 'a.pdf', path: 'a.pdf', type: 'file', size_bytes: 2048 },
          { name: 'b.pdf', path: 'b.pdf', type: 'file', size_bytes: 4096 },
        ] },
      },
      imports: {
        'a.pdf': { status: 201, body: { document: doc({ source: 'webdav', source_path: 'a.pdf' }) } },
        'b.pdf': { status: 415, body: { error: { code: 'library.not_pdf' } } },
      },
    })
    await userEvent.click(await open())
    const dialog = screen.getByRole('dialog')
    await userEvent.click(await within(dialog).findByRole('checkbox', { name: /a\.pdf/ }))
    await userEvent.click(within(dialog).getByRole('checkbox', { name: /b\.pdf/ }))
    const target = within(dialog).getByRole('combobox', { name: 'Vehicle' })
    await waitFor(() => { expect(within(target).getAllByRole('option')).toHaveLength(2) })
    await userEvent.selectOptions(target, 'VW Golf')
    const listCalls = () => fetch.mock.calls.filter(([u]) => typeof u === 'string' && u.startsWith('/api/v1/library/documents')).length
    const before = listCalls()
    await userEvent.click(within(dialog).getByRole('button', { name: 'Import 2 files' }))

    expect(await within(dialog).findByText('1 of 2 files imported.')).toBeInTheDocument()
    const results = within(dialog).getAllByTestId('webdav-result')
    expect(results[0]).toHaveTextContent('a.pdfImported')
    expect(results[1]).toHaveTextContent('b.pdfOnly PDF files can be added to the library.')
    const bodies = fetch.mock.calls
      .filter(([u, i]) => u === '/api/v1/library/webdav/import' && i?.method === 'POST')
      .map(([, i]) => JSON.parse(i?.body as string) as unknown)
    expect(bodies).toEqual([{ path: 'a.pdf', vehicle_id: 4 }, { path: 'b.pdf', vehicle_id: 4 }])
    await waitFor(() => { expect(listCalls()).toBeGreaterThan(before) })
    // The footer's Close, after the header's close icon.
    const close = within(dialog).getAllByRole('button', { name: 'Close' }).at(-1)
    if (close) await userEvent.click(close)
    expect(screen.queryByRole('dialog')).toBeNull()
  })
})
