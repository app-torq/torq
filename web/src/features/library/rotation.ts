// Tyre rotation patterns (#255).

export const drives = ['fwd', 'rwd', 'awd'] as const
export type Drive = (typeof drives)[number]

export const treads = ['nonDirectional', 'directional'] as const
export type Tread = (typeof treads)[number]

export const positions = ['fl', 'fr', 'rl', 'rr'] as const
export type Position = (typeof positions)[number]

export interface Move {
  from: Position
  to: Position
}

export type PatternName = 'forwardCross' | 'rearwardCross' | 'frontToBack'

export const patterns: Record<PatternName, readonly Move[]> = {
  forwardCross: [
    { from: 'fl', to: 'rl' },
    { from: 'fr', to: 'rr' },
    { from: 'rl', to: 'fr' },
    { from: 'rr', to: 'fl' },
  ],
  rearwardCross: [
    { from: 'rl', to: 'fl' },
    { from: 'rr', to: 'fr' },
    { from: 'fl', to: 'rr' },
    { from: 'fr', to: 'rl' },
  ],
  frontToBack: [
    { from: 'fl', to: 'rl' },
    { from: 'rl', to: 'fl' },
    { from: 'fr', to: 'rr' },
    { from: 'rr', to: 'fr' },
  ],
}

/** Directional tyres stay on their side; otherwise the driven axle's tyres move straight. */
export function patternFor(drive: Drive, tread: Tread): PatternName {
  if (tread === 'directional') return 'frontToBack'
  return drive === 'fwd' ? 'forwardCross' : 'rearwardCross'
}

export const isFront = (p: Position) => p.startsWith('f')
export const isLeft = (p: Position) => p.endsWith('l')
/** Whether a tyre changes sides. */
export const crosses = (m: Move) => isLeft(m.from) !== isLeft(m.to)
