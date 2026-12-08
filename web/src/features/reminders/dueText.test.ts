import { describe, expect, it } from 'vitest'
import i18n from '../../i18n'
import type { Formatter } from '../../lib/format'
import { lastDoneText } from './dueText'

const fmt = {
  date: (iso: string) => `D(${iso})`,
  distance: (km: number, unit: string) => `${String(km)} ${unit}`,
  hours: (h: number) => `${String(h)} h`,
} as unknown as Formatter

describe('lastDoneText', () => {
  const t = i18n.getFixedT('en')

  it('says when a plan item was never done', () => {
    expect(lastDoneText(null, t, fmt, 'km')).toBe('Never done')
  })

  it('gives the date and the readings that were recorded', () => {
    expect(lastDoneText({ date: '2025-03-12', odometer_km: 48200, hours: null }, t, fmt, 'mi')).toBe('Last done D(2025-03-12) at 48200 mi')
    expect(lastDoneText({ date: '2025-03-12', odometer_km: null, hours: 1234 }, t, fmt, 'km')).toBe('Last done D(2025-03-12) at 1234 h')
    expect(lastDoneText({ date: '2025-03-12', odometer_km: 48200, hours: 1234 }, t, fmt, 'km')).toBe('Last done D(2025-03-12) at 48200 km · 1234 h')
    expect(lastDoneText({ date: '2025-03-12', odometer_km: null, hours: null }, t, fmt, 'km')).toBe('Last done D(2025-03-12)')
  })
})
