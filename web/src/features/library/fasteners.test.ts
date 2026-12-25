import { describe, expect, it } from 'vitest'
import { inchHexKeys, inchSockets, metricHexKeys, metricSockets } from './fasteners'

describe('fastener sizes', () => {
  it('knows the sizes that are easily mixed up', () => {
    expect(metricSockets.find((r) => r.thread === 10)).toEqual({ thread: 10, iso: 16, din: 17, jis: 14 })
    expect(inchSockets.find((r) => r.thread === 7 / 16)).toEqual({ thread: 7 / 16, bolt: 5 / 8, nut: 11 / 16 })
    expect(metricSockets.filter((r) => r.din !== r.iso).map((r) => r.thread)).toEqual([10, 12, 14, 22])
    expect(inchSockets.filter((r) => r.nut !== r.bolt).map((r) => r.thread)).toEqual([7 / 16, 9 / 16])
  })

  it('has bigger keys for bigger screws', () => {
    for (const rows of [metricHexKeys, inchHexKeys]) {
      for (let col = 0; col < 4; col++) {
        const keys = rows.map((r) => r.keys[col]).filter((k) => typeof k === 'number')
        expect(keys).toEqual([...keys].sort((a, b) => a - b))
      }
    }
  })
})
