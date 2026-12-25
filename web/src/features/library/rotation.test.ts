import { describe, expect, it } from 'vitest'
import { crosses, drives, patternFor, patterns, positions } from './rotation'

describe('rotation patterns', () => {
  it.each(Object.entries(patterns))('%s moves every tyre to a place of its own', (_, moves) => {
    expect(moves.map((m) => m.from).sort()).toEqual([...positions].sort())
    expect(moves.map((m) => m.to).sort()).toEqual([...positions].sort())
    expect(moves.every((m) => m.from !== m.to)).toBe(true)
  })

  it('picks the pattern by drive and tread', () => {
    expect(patternFor('fwd', 'nonDirectional')).toBe('forwardCross')
    expect(patternFor('rwd', 'nonDirectional')).toBe('rearwardCross')
    expect(patternFor('awd', 'nonDirectional')).toBe('rearwardCross')
    for (const d of drives) expect(patternFor(d, 'directional')).toBe('frontToBack')
  })

  it('moves the driven axle straight and keeps directional tyres on their side', () => {
    expect(patterns.forwardCross.filter((m) => !crosses(m)).map((m) => m.from)).toEqual(['fl', 'fr'])
    expect(patterns.rearwardCross.filter((m) => !crosses(m)).map((m) => m.from)).toEqual(['rl', 'rr'])
    expect(patterns.frontToBack.some(crosses)).toBe(false)
  })
})
