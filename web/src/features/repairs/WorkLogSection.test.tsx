import { afterEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, screen, waitFor, within } from '@testing-library/react'
import { api } from '../../lib/api'
import type { Attachment, Permission, Repair, RepairWorkLogEntry } from '../../lib/types'
import { renderWithApp, testSession } from '../../test/render'
import type { Session } from '../../app/session'
import { WorkLogSection, parseDurationInputs } from './WorkLogSection'

afterEach(() => {
  vi.restoreAllMocks()
})

const baseRepair: Repair = {
  id: 42,
  vehicle_id: 7,
  title: 'Valve cover gasket',
  status: 'in_progress',
  priority_id: null,
  started_on: '2026-11-01',
  completed_on: null,
  completion_odometer_km: null,
  completion_odometer_recorded: false,
  completion_meter_readings: [],
  fault_codes: [],
  tags: [],
  parts_total_cents: 0,
  part_status_counts: { needed: 0, ordered: 0, in_stock: 0, installed: 0 },
  total_minutes: 0,
  updated_at: '2026-11-01T10:00:00Z',
  symptom: '',
  root_cause: '',
  procedure_notes: '',
  special_tools: '',
  torque_specs: [],
  parts: [],
  work_log: [],
  attachments: [],
  tools: [],
  created_at: '2026-11-01T10:00:00Z',
}

function makeEntry(overrides: Partial<RepairWorkLogEntry> = {}): RepairWorkLogEntry {
  return {
    id: 1,
    repair_log_id: 42,
    logged_on: '2026-11-01',
    note: 'Removed cover',
    duration_minutes: 90,
    created_at: '2026-11-01T12:00:00Z',
    updated_at: '2026-11-01T12:00:00Z',
    ...overrides,
  }
}

function makePhoto(overrides: Partial<Attachment> = {}): Attachment {
  return {
    id: 10,
    original_name: 'gasket.png',
    mime_type: 'image/png',
    size_bytes: 1024,
    caption: '',
    url: '/api/v1/attachments/10',
    work_log_entry_id: null,
    created_at: '2026-11-01T12:00:00Z',
    ...overrides,
  }
}

function sessionWithout(perm: Permission): Session {
  return {
    ...testSession,
    user: {
      ...testSession.user,
      role: 'member',
      role_builtin_key: 'member',
      permissions: (testSession.user.permissions ?? []).filter((p) => p !== perm),
    },
  }
}

describe('parseDurationInputs', () => {
  it('accepts blank inputs and valid hour/minute combinations', () => {
    expect(parseDurationInputs('', '')).toEqual({ minutes: null })
    expect(parseDurationInputs('1', '30')).toEqual({ minutes: 90 })
    expect(parseDurationInputs('', '45')).toEqual({ minutes: 45 })
    expect(parseDurationInputs('24', '0')).toEqual({ minutes: 1440 })
  })

  it('rejects out-of-range or non-integer inputs with the range error key', () => {
    for (const [h, m] of [
      ['0', '0'],
      ['24', '1'],
      ['1', '60'],
      ['-1', '10'],
      ['1.5', ''],
    ] as const) {
      expect(parseDurationInputs(h, m)).toEqual({
        minutes: null,
        error: 'repairs:workLog.timeRangeError',
      })
    }
  })
})

describe('WorkLogSection', () => {
  it('renders the empty state and quick-add form when editable and notes are visible', () => {
    renderWithApp(<WorkLogSection repair={baseRepair} canEdit />)

    expect(screen.getByText('No work log entries yet.')).toBeInTheDocument()
    expect(screen.getByRole('heading', { name: 'Log a session' })).toBeInTheDocument()
    expect(screen.getByLabelText('Date')).toBeInTheDocument()
    expect(screen.getByLabelText('Hours')).toBeInTheDocument()
    expect(screen.getByLabelText('Minutes')).toBeInTheDocument()
    expect(screen.getByLabelText('What was done')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Add entry' })).toBeInTheDocument()
  })

  it('renders entry notes as Markdown only when the instance turns it on', () => {
    const repair: Repair = { ...baseRepair, work_log: [makeEntry({ note: 'Torqued **all** bolts' })] }
    const { unmount } = renderWithApp(<WorkLogSection repair={repair} canEdit />)
    expect(screen.getByText('Torqued **all** bolts')).toBeInTheDocument()
    expect(screen.queryByText('Markdown: **bold**, *italic*, ~~strikethrough~~, lists, `code`')).toBeNull()
    unmount()

    const on: Session = { ...testSession, instance: { ...testSession.instance, markdown: true } }
    renderWithApp(<WorkLogSection repair={repair} canEdit />, on)
    expect(screen.getByText('all').tagName).toBe('STRONG')
    expect(screen.queryByText(/\*\*all\*\*/)).toBeNull()
    expect(screen.getByText('Markdown: **bold**, *italic*, ~~strikethrough~~, lists, `code`')).toBeInTheDocument()
  })

  it('displays entries chronologically with durations, total time, notes, and only matching entry photos', () => {
    const entry1 = makeEntry({
      id: 1,
      logged_on: '2026-11-01',
      duration_minutes: 90,
      note: 'Pulled valve cover',
    })
    const entry2 = makeEntry({
      id: 2,
      logged_on: '2026-11-03',
      duration_minutes: 45,
      note: 'Torqued bolts',
    })
    const repair: Repair = {
      ...baseRepair,
      total_minutes: 135,
      work_log: [entry1, entry2],
      attachments: [
        makePhoto({ id: 10, original_name: 'cover-photo.png', work_log_entry_id: 1 }),
        makePhoto({ id: 11, original_name: 'project-only.png', work_log_entry_id: null }),
      ],
    }

    renderWithApp(<WorkLogSection repair={repair} canEdit />)

    expect(screen.getByText('2 entries')).toBeInTheDocument()
    expect(screen.getByText('2 h 15 min')).toBeInTheDocument()

    const item1 = screen.getByText('Pulled valve cover').closest('li')
    const item2 = screen.getByText('Torqued bolts').closest('li')
    expect(item1).not.toBeNull()
    expect(item2).not.toBeNull()
    if (!item1 || !item2) return

    // Chronological order (oldest first in DOM).
    expect(item1.compareDocumentPosition(item2) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()

    expect(within(item1).getByText('2026-11-01')).toBeInTheDocument()
    expect(within(item1).getByText('1 h 30 min')).toBeInTheDocument()
    expect(within(item1).getByText('cover-photo.png')).toBeInTheDocument()
    expect(within(item1).queryByText('project-only.png')).toBeNull()

    expect(within(item2).getByText('2026-11-03')).toBeInTheDocument()
    expect(within(item2).getByText('45 min')).toBeInTheDocument()
    expect(within(item2).queryByText('cover-photo.png')).toBeNull()
    expect(within(item2).queryByText('project-only.png')).toBeNull()
    expect(screen.queryByText('project-only.png')).toBeNull()
  })

  it('submits quick-add entry and rejects out-of-range duration client-side without calling the API', async () => {
    const postSpy = vi.spyOn(api, 'post').mockResolvedValue({ entry: makeEntry({ id: 99 }) })

    renderWithApp(<WorkLogSection repair={baseRepair} canEdit />)

    fireEvent.change(screen.getByLabelText('Date'), { target: { value: '2026-11-10' } })
    fireEvent.change(screen.getByLabelText('Hours'), { target: { value: '24' } })
    fireEvent.change(screen.getByLabelText('Minutes'), { target: { value: '1' } })
    fireEvent.change(screen.getByLabelText('What was done'), { target: { value: 'Too long' } })
    fireEvent.click(screen.getByRole('button', { name: 'Add entry' }))

    expect(screen.getByText('Enter between 1 minute and 24 hours.')).toBeInTheDocument()
    expect(postSpy).not.toHaveBeenCalled()

    fireEvent.change(screen.getByLabelText('Hours'), { target: { value: '1' } })
    fireEvent.change(screen.getByLabelText('Minutes'), { target: { value: '30' } })
    fireEvent.change(screen.getByLabelText('What was done'), { target: { value: 'Replaced gasket' } })
    fireEvent.click(screen.getByRole('button', { name: 'Add entry' }))

    await waitFor(() => {
      expect(postSpy).toHaveBeenCalledWith('/repairs/42/work-log', {
        logged_on: '2026-11-10',
        note: 'Replaced gasket',
        duration_minutes: 90,
      })
    })
  })

  it('creates the work log entry first and then uploads pending files linked to the created entry id', async () => {
    const order: string[] = []
    const postSpy = vi.spyOn(api, 'post').mockImplementation(() => {
      order.push('post')
      return Promise.resolve({ entry: makeEntry({ id: 77 }) })
    })
    const uploadSpy = vi.spyOn(api, 'upload').mockImplementation(() => {
      order.push('upload')
      return Promise.resolve({})
    })

    renderWithApp(<WorkLogSection repair={baseRepair} canEdit />)

    const file = new File([new Uint8Array([1, 2, 3])], 'gasket.png', { type: 'image/png', lastModified: 1 })
    const input = document.querySelector('input[type=file]')
    if (!input) throw new Error('no file input')
    fireEvent.change(input, { target: { files: [file] } })

    fireEvent.change(screen.getByLabelText('Date'), { target: { value: '2026-11-10' } })
    fireEvent.change(screen.getByLabelText('Hours'), { target: { value: '' } })
    fireEvent.change(screen.getByLabelText('Minutes'), { target: { value: '45' } })
    fireEvent.change(screen.getByLabelText('What was done'), { target: { value: 'Took photos' } })
    fireEvent.click(screen.getByRole('button', { name: 'Add entry' }))

    await waitFor(() => {
      expect(uploadSpy).toHaveBeenCalledTimes(1)
    })

    expect(order).toEqual(['post', 'upload'])
    expect(postSpy).toHaveBeenCalledWith('/repairs/42/work-log', {
      logged_on: '2026-11-10',
      note: 'Took photos',
      duration_minutes: 45,
    })
    expect(uploadSpy).toHaveBeenCalledWith(
      'POST',
      '/repairs/42/attachments',
      file,
      { work_log_entry_id: '77' },
      expect.any(Function),
    )
  })

  it('pre-populates Edit dialog and sends PATCH including duration_minutes: null when cleared', async () => {
    const patchSpy = vi.spyOn(api, 'patch').mockResolvedValue({})
    const entry = makeEntry({
      id: 5,
      logged_on: '2026-11-05',
      duration_minutes: 90,
      note: 'Initial note',
    })

    renderWithApp(<WorkLogSection repair={{ ...baseRepair, total_minutes: 90, work_log: [entry] }} canEdit />)

    fireEvent.click(screen.getByRole('button', { name: 'Edit' }))

    const dialog = screen.getByRole('dialog')
    expect(within(dialog).getByLabelText('Date')).toHaveValue('2026-11-05')
    expect(within(dialog).getByLabelText('Hours')).toHaveValue('1')
    expect(within(dialog).getByLabelText('Minutes')).toHaveValue('30')
    expect(within(dialog).getByLabelText('What was done')).toHaveValue('Initial note')

    fireEvent.change(within(dialog).getByLabelText('Hours'), { target: { value: '' } })
    fireEvent.change(within(dialog).getByLabelText('Minutes'), { target: { value: '' } })
    fireEvent.change(within(dialog).getByLabelText('What was done'), { target: { value: 'Updated note' } })
    fireEvent.click(within(dialog).getByRole('button', { name: 'Save' }))

    await waitFor(() => {
      expect(patchSpy).toHaveBeenCalledWith('/repair-work-log/5', {
        logged_on: '2026-11-05',
        duration_minutes: null,
        note: 'Updated note',
      })
    })
  })

  it('shows the keep-photos notice in Delete confirmation when entry has photos and sends DELETE on confirm', async () => {
    const delSpy = vi.spyOn(api, 'del').mockResolvedValue(undefined)
    const entry = makeEntry({ id: 7, logged_on: '2026-11-07', note: 'Checked seal' })
    const repair: Repair = {
      ...baseRepair,
      total_minutes: 90,
      work_log: [entry],
      attachments: [makePhoto({ id: 20, original_name: 'seal.png', work_log_entry_id: 7 })],
    }

    renderWithApp(<WorkLogSection repair={repair} canEdit />)

    const entryLi = screen.getByText('Checked seal').closest('li')
    expect(entryLi).not.toBeNull()
    const header = entryLi?.firstElementChild as HTMLElement
    fireEvent.click(within(header).getByRole('button', { name: 'Delete' }))

    const dialog = screen.getByRole('dialog')
    expect(within(dialog).getByText('Photos attached to this entry stay on the project.')).toBeInTheDocument()

    fireEvent.click(within(dialog).getByRole('button', { name: 'Delete' }))

    await waitFor(() => {
      expect(delSpy).toHaveBeenCalledWith('/repair-work-log/7')
    })
  })

  it('hides Add/Edit/Delete controls and quick-add form when canEdit is false', () => {
    const entry = makeEntry({ id: 1, logged_on: '2026-11-01', duration_minutes: 90, note: 'Read-only work' })
    renderWithApp(
      <WorkLogSection repair={{ ...baseRepair, total_minutes: 90, work_log: [entry] }} canEdit={false} />,
    )

    expect(screen.getByText('2026-11-01')).toBeInTheDocument()
    expect(screen.getAllByText('1 h 30 min')).toHaveLength(2)
    expect(screen.getByText('Read-only work')).toBeInTheDocument()

    expect(screen.queryByRole('heading', { name: 'Log a session' })).toBeNull()
    expect(screen.queryByRole('button', { name: 'Add entry' })).toBeNull()
    expect(screen.queryByRole('button', { name: 'Add photos' })).toBeNull()
    expect(screen.queryByRole('button', { name: 'Edit' })).toBeNull()
    expect(screen.queryByRole('button', { name: 'Delete' })).toBeNull()
  })

  it('hides notes, quick-add form, and note field in Edit dialog when notes.view is missing', async () => {
    const patchSpy = vi.spyOn(api, 'patch').mockResolvedValue({})
    const entry = makeEntry({ id: 1, logged_on: '2026-11-01', duration_minutes: 90, note: 'Secret note' })

    renderWithApp(
      <WorkLogSection repair={{ ...baseRepair, total_minutes: 90, work_log: [entry] }} canEdit />,
      sessionWithout('notes.view'),
    )

    expect(screen.getByText('2026-11-01')).toBeInTheDocument()
    expect(screen.getAllByText('1 h 30 min')).toHaveLength(2)
    expect(screen.getByText('Note hidden by your role.')).toBeInTheDocument()
    expect(screen.queryByText('Secret note')).toBeNull()
    expect(screen.queryByRole('heading', { name: 'Log a session' })).toBeNull()
    expect(screen.queryByRole('button', { name: 'Add entry' })).toBeNull()

    fireEvent.click(screen.getByRole('button', { name: 'Edit' }))
    const dialog = screen.getByRole('dialog')
    expect(within(dialog).queryByLabelText('What was done')).toBeNull()

    fireEvent.click(within(dialog).getByRole('button', { name: 'Save' }))

    await waitFor(() => {
      expect(patchSpy).toHaveBeenCalledTimes(1)
    })
    const [path, body] = patchSpy.mock.calls[0] as [string, Record<string, unknown>]
    expect(path).toBe('/repair-work-log/1')
    expect(body).toEqual({ logged_on: '2026-11-01', duration_minutes: 90 })
    expect('note' in body).toBe(false)
  })

  it('hides linked photos, Add photos button, and pending photo picker when attachments.view is missing', () => {
    const entry = makeEntry({ id: 1, logged_on: '2026-11-01', duration_minutes: 90, note: 'Visible note' })
    const repair: Repair = {
      ...baseRepair,
      total_minutes: 90,
      work_log: [entry],
      attachments: [makePhoto({ id: 10, original_name: 'hidden-photo.png', work_log_entry_id: 1 })],
    }

    renderWithApp(<WorkLogSection repair={repair} canEdit />, sessionWithout('attachments.view'))

    expect(screen.getByText('Visible note')).toBeInTheDocument()
    expect(screen.queryByText('hidden-photo.png')).toBeNull()
    expect(screen.queryByRole('button', { name: 'Add photos' })).toBeNull()
    expect(screen.queryByText('Drop files here or click to choose')).toBeNull()
    expect(document.querySelector('input[type=file]')).toBeNull()
  })
})
