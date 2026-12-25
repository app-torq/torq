import { describe, expect, it } from 'vitest'
import { isLibraryReaderPath } from './nav'

describe('isLibraryReaderPath', () => {
  it('matches documents only, not the library sections', () => {
    expect(isLibraryReaderPath('/library/12')).toBe(true)
    expect(isLibraryReaderPath('/library/12/')).toBe(true)
    expect(isLibraryReaderPath('/library')).toBe(false)
    expect(isLibraryReaderPath('/library/converter')).toBe(false)
    expect(isLibraryReaderPath('/library/references')).toBe(false)
  })
})
