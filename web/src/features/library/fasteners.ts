// Spanner, socket and hex key sizes by thread (#255). Metric sizes are in mm,
// inch sizes in inches; null where a standard has no such size.

export type Size = number | null

/** Across flats of hex bolts: ISO (current), DIN (older) and JIS small head. */
export const metricSockets: readonly { thread: number; iso: number; din: number; jis: Size }[] = [
  { thread: 3, iso: 5.5, din: 5.5, jis: null },
  { thread: 4, iso: 7, din: 7, jis: null },
  { thread: 5, iso: 8, din: 8, jis: null },
  { thread: 6, iso: 10, din: 10, jis: null },
  { thread: 7, iso: 11, din: 11, jis: null },
  { thread: 8, iso: 13, din: 13, jis: 12 },
  { thread: 10, iso: 16, din: 17, jis: 14 },
  { thread: 12, iso: 18, din: 19, jis: 17 },
  { thread: 14, iso: 21, din: 22, jis: 19 },
  { thread: 16, iso: 24, din: 24, jis: 22 },
  { thread: 18, iso: 27, din: 27, jis: null },
  { thread: 20, iso: 30, din: 30, jis: null },
  { thread: 22, iso: 34, din: 32, jis: null },
  { thread: 24, iso: 36, din: 36, jis: null },
  { thread: 27, iso: 41, din: 41, jis: null },
  { thread: 30, iso: 46, din: 46, jis: null },
]

/** Across flats of inch hex bolts and nuts. */
export const inchSockets: readonly { thread: number; bolt: number; nut: number }[] = [
  { thread: 1 / 4, bolt: 7 / 16, nut: 7 / 16 },
  { thread: 5 / 16, bolt: 1 / 2, nut: 1 / 2 },
  { thread: 3 / 8, bolt: 9 / 16, nut: 9 / 16 },
  { thread: 7 / 16, bolt: 5 / 8, nut: 11 / 16 },
  { thread: 1 / 2, bolt: 3 / 4, nut: 3 / 4 },
  { thread: 9 / 16, bolt: 13 / 16, nut: 7 / 8 },
  { thread: 5 / 8, bolt: 15 / 16, nut: 15 / 16 },
  { thread: 3 / 4, bolt: 1 + 1 / 8, nut: 1 + 1 / 8 },
  { thread: 7 / 8, bolt: 1 + 5 / 16, nut: 1 + 5 / 16 },
  { thread: 1, bolt: 1 + 1 / 2, nut: 1 + 1 / 2 },
]

/** Hex key per screw type, in the order of the table's columns. */
export const screwTypes = ['cap', 'button', 'countersunk', 'grub'] as const

/** A thread (number sizes like "#10" as text) and its keys in the order of screwTypes. */
export interface HexKeyRow {
  thread: number | string
  keys: readonly [Size, Size, Size, Size]
}

/** ISO 4762, 7380, 10642 and 4026. */
export const metricHexKeys: readonly HexKeyRow[] = [
  { thread: 2, keys: [1.5, 1.3, 1.3, 0.9] },
  { thread: 2.5, keys: [2, 1.5, 1.5, 1.3] },
  { thread: 3, keys: [2.5, 2, 2, 1.5] },
  { thread: 4, keys: [3, 2.5, 2.5, 2] },
  { thread: 5, keys: [4, 3, 3, 2.5] },
  { thread: 6, keys: [5, 4, 4, 3] },
  { thread: 8, keys: [6, 5, 5, 4] },
  { thread: 10, keys: [8, 6, 6, 5] },
  { thread: 12, keys: [10, 8, 8, 6] },
  { thread: 14, keys: [12, null, null, null] },
  { thread: 16, keys: [14, 10, 10, 8] },
  { thread: 20, keys: [17, null, 12, 10] },
  { thread: 24, keys: [19, null, 14, 12] },
]

/** ASME B18.3. */
export const inchHexKeys: readonly HexKeyRow[] = [
  { thread: '#4', keys: [3 / 32, 1 / 16, 1 / 16, 0.05] },
  { thread: '#5', keys: [3 / 32, 5 / 64, 5 / 64, 1 / 16] },
  { thread: '#6', keys: [7 / 64, 5 / 64, 5 / 64, 1 / 16] },
  { thread: '#8', keys: [9 / 64, 3 / 32, 3 / 32, 5 / 64] },
  { thread: '#10', keys: [5 / 32, 1 / 8, 1 / 8, 3 / 32] },
  { thread: 1 / 4, keys: [3 / 16, 5 / 32, 5 / 32, 1 / 8] },
  { thread: 5 / 16, keys: [1 / 4, 3 / 16, 3 / 16, 5 / 32] },
  { thread: 3 / 8, keys: [5 / 16, 7 / 32, 7 / 32, 3 / 16] },
  { thread: 7 / 16, keys: [3 / 8, null, 1 / 4, 7 / 32] },
  { thread: 1 / 2, keys: [3 / 8, 5 / 16, 5 / 16, 1 / 4] },
  { thread: 5 / 8, keys: [1 / 2, 3 / 8, 3 / 8, 5 / 16] },
  { thread: 3 / 4, keys: [5 / 8, null, null, null] },
]
