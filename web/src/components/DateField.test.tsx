import { describe, expect, it, vi } from 'vitest'
import { useState } from 'react'
import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithApp, testSession } from '../test/render'
import { DateField, parseDateInput } from './DateField'

describe('parseDateInput', () => {
  it('reads the user format and always ISO', () => {
    expect(parseDateInput('01.03.2026', 'DD.MM.YYYY')).toBe('2026-03-01')
    expect(parseDateInput('1.3.2026', 'DD.MM.YYYY')).toBe('2026-03-01')
    expect(parseDateInput('03/01/2026', 'MM/DD/YYYY')).toBe('2026-03-01')
    expect(parseDateInput('2026-03-01', 'DD.MM.YYYY')).toBe('2026-03-01')
    expect(parseDateInput(' 2026-3-1 ', 'YYYY-MM-DD')).toBe('2026-03-01')
  })
  it('refuses what is not a date', () => {
    expect(parseDateInput('31.02.2026', 'DD.MM.YYYY')).toBeNull()
    expect(parseDateInput('13/01/2026', 'MM/DD/YYYY')).toBeNull()
    expect(parseDateInput('01.03.2026', 'YYYY-MM-DD')).toBeNull()
    expect(parseDateInput('01.03.26', 'DD.MM.YYYY')).toBeNull()
    expect(parseDateInput('soon', 'DD.MM.YYYY')).toBeNull()
  })
})

function Harness({ onChange }: { onChange: (v: string) => void }) {
  const [value, setValue] = useState('2026-03-01')
  return <DateField label="Fitted on" value={value} onChange={(v) => { setValue(v); onChange(v) }} />
}

describe('DateField', () => {
  it('shows and takes dates in the user format', async () => {
    const onChange = vi.fn()
    renderWithApp(<Harness onChange={onChange} />, { ...testSession, user: { ...testSession.user, date_format: 'DD.MM.YYYY' } })
    const input = screen.getByLabelText('Fitted on')
    expect(input).toHaveValue('01.03.2026')
    expect(input).toHaveAttribute('placeholder', 'DD.MM.YYYY')
    await userEvent.clear(input)
    await userEvent.type(input, '15.10.2026')
    expect(onChange).toHaveBeenLastCalledWith('2026-10-15')
    // Not a date yet: passed through, so saving shows the server's error.
    await userEvent.clear(input)
    await userEvent.type(input, '15.13.2026')
    expect(onChange).toHaveBeenLastCalledWith('15.13.2026')
    expect(screen.getByRole('button', { name: 'Choose a date' })).toBeInTheDocument()
  })
})
