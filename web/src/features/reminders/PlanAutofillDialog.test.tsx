import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import type { ServiceCategory } from '../../lib/types'
import { renderWithApp } from '../../test/render'
import { PlanAutofillDialog, type SuggestionRow } from './PlanAutofillDialog'

const cat = (id: number, key: string): ServiceCategory => ({
  id, builtin_key: key, custom_name: null, is_fluid: false, default_interval_km: null, default_interval_months: null, archived: false, vehicle_type: null,
})

const rows: SuggestionRow[] = [
  { categoryId: 1, km: 10000, months: 12, hours: null, sourceUrl: 'https://a.test/x', sourceName: 'a.test', current: { km: 8000, months: null, hours: null } },
  { categoryId: 4, km: null, months: 36, hours: null, sourceUrl: 'https://b.test/y', sourceName: 'b.test', current: null },
]

describe('PlanAutofillDialog', () => {
  it('ticks nothing, shows sources and passes only ticked suggestions', async () => {
    const user = userEvent.setup()
    const onApply = vi.fn()
    renderWithApp(<PlanAutofillDialog rows={rows} categories={new Map([[1, cat(1, 'engine_oil')], [4, cat(4, 'coolant')]])} unit="km" onApply={onApply} onClose={() => undefined} />)
    const boxes = screen.getAllByRole('checkbox')
    expect(boxes).toHaveLength(2)
    for (const b of boxes) expect(b).not.toBeChecked()
    expect(screen.getByText('In your plan: Every 8,000 km')).toBeInTheDocument()
    expect(screen.getByText('Not in your plan yet')).toBeInTheDocument()
    expect(screen.getByRole('link', { name: /Source: b.test/ })).toHaveAttribute('href', 'https://b.test/y')
    expect(screen.getByRole('button', { name: 'Use 0 suggestions' })).toBeDisabled()

    await user.click(boxes[1] as HTMLElement)
    await user.click(screen.getByRole('button', { name: 'Use 1 suggestion' }))
    expect(onApply).toHaveBeenCalledWith([expect.objectContaining({ categoryId: 4, months: 36 })])
  })
})
