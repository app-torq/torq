import { describe, expect, it } from 'vitest'
import type { TFunction } from 'i18next'
import type { Formatter } from '../../lib/format'
import { tyreSetDetails } from './tyreLines'

const t = ((key: string) => key.replace('tyres:fields.', '')) as unknown as TFunction
const fmt = { date: (d: string) => d, distance: (km: number) => `${String(km)} km` } as unknown as Formatter

const set = {
  name: 'Summer 18', season: 'summer' as const, brand: '', model: '', size_front: '', size_rear: '', dot_front: '', dot_rear: '',
  wheel_details: '', storage_location: 'Garage rack', purchase_date: null, retired: false, mounted: false, distance_km: null,
}

describe('tyreSetDetails', () => {
  it('names the storage location of a stored set', () => {
    expect(tyreSetDetails(set, true, 'km', fmt, t)).toBe('storageLocation: Garage rack')
  })

  it('leaves the storage location out for a mounted set', () => {
    expect(tyreSetDetails({ ...set, mounted: true }, true, 'km', fmt, t)).toBe('')
  })
})
