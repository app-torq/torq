import { describe, expect, it, vi } from 'vitest'
import { screen } from '@testing-library/react'
import { renderWithApp } from '../test/render'
import { DropZone } from './FileDrop'

const accept = () => document.querySelector('input[type=file]')?.getAttribute('accept') ?? ''

describe('DropZone', () => {
  it('accepts ZIP archives and says so with allowZip', () => {
    renderWithApp(<DropZone onFiles={vi.fn()} allowZip />)
    expect(accept()).toContain('.zip')
    expect(accept()).toContain('application/pdf')
    expect(screen.getByText(/PDF or ZIP, up to/)).toBeInTheDocument()
  })

  it('does not accept ZIP archives by default', () => {
    renderWithApp(<DropZone onFiles={vi.fn()} />)
    expect(accept()).not.toContain('zip')
    expect(screen.getByText(/HEIC or PDF, up to/)).toBeInTheDocument()
    expect(screen.queryByText(/ZIP/)).not.toBeInTheDocument()
  })

  it('lets imagesOnly take precedence over allowZip', () => {
    renderWithApp(<DropZone onFiles={vi.fn()} imagesOnly allowZip />)
    expect(accept()).not.toContain('zip')
    expect(accept()).not.toContain('pdf')
  })
})
