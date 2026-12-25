import { describe, expect, it } from 'vitest'
import { distanceSince, hoursSince } from './readings'

describe('distanceSince', () => {
  it('matches the two values on screen in miles', () => {
    // 1,000 km and 1,002 km show as 621 mi and 623 mi; 2 km alone would be 1 mi.
    expect(distanceSince(1002, 1000, 'mi')).toBe(2)
    expect(distanceSince(1002, 1000, 'km')).toBe(2)
  })

  it('is zero for the same value and null for a first or lower reading', () => {
    expect(distanceSince(1000, 1000, 'km')).toBe(0)
    expect(distanceSince(1000, undefined, 'km')).toBeNull()
    expect(distanceSince(999, 1000, 'km')).toBeNull()
    // Lower, even where both round to the same mile.
    expect(distanceSince(1000, 1001, 'mi')).toBeNull()
  })
})

describe('hoursSince', () => {
  it('subtracts without float noise', () => {
    expect(hoursSince(0.3, 0.1)).toBe(0.2)
    expect(hoursSince(1250.4, 1247.9)).toBe(2.5)
    expect(hoursSince(20, 20)).toBe(0)
  })

  it('is null for a first or lower reading', () => {
    expect(hoursSince(20, undefined)).toBeNull()
    expect(hoursSince(19.9, 20)).toBeNull()
  })
})
