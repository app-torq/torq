import { describe, expect, it } from 'vitest'
import type { TFunction } from 'i18next'
import type { Formatter } from '../../lib/format'
import { tyreSetDetails, tyreSetTitle, tyreSwapSetsLine } from './tyreLines'

const t = ((key: string) => key.replace('tyres:fields.', '')) as unknown as TFunction
const fmt = { date: (d: string) => d, distance: (km: number) => `${String(km)} km` } as unknown as Formatter

const set = {
  name: 'Summer 18', season: 'summer' as const, brand: '', model: '', size_front: '', size_rear: '', dot_front: '', dot_rear: '',
  wheel_details: '', storage_location: 'Garage rack', purchase_date: null, retired: false, mounted: false, mounted_axle: null, distance_km: null,
}

describe('tyreSetDetails', () => {
  it('names the storage location of a stored set', () => {
    expect(tyreSetDetails(set, true, 'km', fmt, t)).toBe('storageLocation: Garage rack')
  })

  it('leaves the storage location out for a mounted set', () => {
    expect(tyreSetDetails({ ...set, mounted: true, mounted_axle: 'all' as const }, true, 'km', fmt, t)).toBe('')
  })
})

const keys = ((key: string, opts?: { name?: string }) => (opts?.name ? `${key}(${opts.name})` : key)) as unknown as TFunction

describe('tyreSetTitle', () => {
  it('names the axle of a set mounted on one axle only', () => {
    expect(tyreSetTitle({ ...set, mounted: true, mounted_axle: 'all' }, keys)).toBe('Summer 18 · tyres:seasons.summer · tyres:status.mounted')
    expect(tyreSetTitle({ ...set, mounted: true, mounted_axle: 'front' }, keys)).toBe('Summer 18 · tyres:seasons.summer · tyres:status.mountedFront')
    expect(tyreSetTitle({ ...set, mounted: true, mounted_axle: 'rear' }, keys)).toBe('Summer 18 · tyres:seasons.summer · tyres:status.mountedRear')
  })
})

describe('tyreSwapSetsLine', () => {
  it('adds the axle of a front or rear swap and nothing for both axles', () => {
    const sw = { mounted_set_name: 'A', unmounted_set_name: 'B' }
    expect(tyreSwapSetsLine({ ...sw, axle: 'all' }, keys)).toBe('tyres:swaps.mountedLabel(A) · tyres:swaps.unmountedLabel(B)')
    expect(tyreSwapSetsLine({ ...sw, axle: 'rear' }, keys)).toBe('tyres:swaps.mountedLabel(A) · tyres:swaps.unmountedLabel(B) · tyres:axles.rear')
    expect(tyreSwapSetsLine({ mounted_set_name: '', unmounted_set_name: '', axle: 'front' }, keys)).toBe('')
  })
})
