import { afterEach, describe, expect, it, vi } from 'vitest'
import { useState } from 'react'
import { fireEvent, screen, within } from '@testing-library/react'
import { api, ApiError } from '../lib/api'
import { renderWithApp, testSession } from '../test/render'
import { PendingAttachments, usePendingAttachments, type FailedUpload } from './PendingAttachments'

afterEach(() => { vi.restoreAllMocks() })

function Harness() {
  const pending = usePendingAttachments()
  const [failed, setFailed] = useState<FailedUpload[] | null>(null)
  if (!pending.enabled) return <p>no files</p>
  return (
    <>
      <PendingAttachments pending={pending} />
      <button type="button" onClick={() => void pending.upload('/service-logs/7/attachments').then(setFailed)}>Upload</button>
      {failed && <p>failed: {failed.map((f) => f.name).join(', ')}</p>}
    </>
  )
}

const file = (name: string, size: number) => new File([new Uint8Array(size)], name, { type: 'application/pdf', lastModified: 1 })
const pick = (files: File[]) => {
  const input = document.querySelector('input[type=file]')
  if (!input) throw new Error('no file input')
  fireEvent.change(input, { target: { files } })
}

describe('PendingAttachments', () => {
  it('queues picked files, skips duplicates and too large files, and removes them again', () => {
    renderWithApp(<Harness />, { ...testSession, instance: { ...testSession.instance, max_upload_mb: 1 } })
    const invoice = file('invoice.pdf', 2048)
    pick([invoice, file('manual.pdf', 2 * 1024 * 1024)])
    expect(screen.getByText('manual.pdf is larger than 1 MB.')).toBeInTheDocument()
    pick([invoice])
    const list = screen.getByRole('list', { name: 'Files to upload' })
    expect(within(list).getAllByRole('listitem')).toHaveLength(1)
    expect(within(list).getByText('invoice.pdf')).toBeInTheDocument()
    expect(within(list).getByText('2 KB')).toBeInTheDocument()

    fireEvent.click(screen.getByRole('button', { name: 'Remove invoice.pdf' }))
    expect(screen.queryByRole('list', { name: 'Files to upload' })).toBeNull()
  })

  it('uploads every queued file and reports the ones that failed', async () => {
    const sent: string[] = []
    vi.spyOn(api, 'upload').mockImplementation((_method, path, f) => {
      sent.push(`${path} ${f.name}`)
      return f.name === 'broken.pdf' ? Promise.reject(new ApiError(415, { code: 'attachment.unsupported_type' })) : Promise.resolve({})
    })
    renderWithApp(<Harness />)
    pick([file('invoice.pdf', 10), file('broken.pdf', 10)])
    fireEvent.click(screen.getByRole('button', { name: 'Upload' }))
    expect(await screen.findByText('failed: broken.pdf')).toBeInTheDocument()
    expect(sent).toEqual(['/service-logs/7/attachments invoice.pdf', '/service-logs/7/attachments broken.pdf'])
  })

  it('is off in the demo', () => {
    renderWithApp(<Harness />, { ...testSession, instance: { ...testSession.instance, demo_mode: true } })
    expect(screen.getByText('no files')).toBeInTheDocument()
  })
})
