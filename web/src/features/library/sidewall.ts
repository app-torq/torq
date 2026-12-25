// Reads the markings on a tyre's sidewall (#255).

import { parseDotAge, type DotAge } from '../tyres/dot'

export interface TyreSize {
  /** P (US passenger), LT (light truck), ST (trailer) or T (temporary spare). */
  prefix: 'P' | 'LT' | 'ST' | 'T' | null
  widthMm: number
  /** Sidewall height in % of the width; null when it isn't marked. */
  aspect: number | null
  /** The construction as marked: "R", "ZR", "RF", "D", "-", "B". */
  constructionCode: string
  construction: 'radial' | 'diagonal' | 'belted'
  /** ZR: made for more than 240 km/h. */
  highSpeed: boolean
  runFlat: boolean
  rimIn: number
  /** A "C" after the rim: a tyre for vans and light trucks. */
  commercial: boolean
  /** Load index, or two for a single and a twin tyre. */
  loadIndexes: number[]
  speed: { code: string; kmh: number; /** (W), (Y): above kmh. */ above: boolean } | null
  /** XL or Reinforced as marked. */
  extraLoad: string | null
  /** M+S as marked. */
  mudSnow: string | null
  /** M/C: for motorcycles. */
  motorcycle: boolean
  /** TL (tubeless) or TT (needs a tube). */
  tube: 'TL' | 'TT' | null
}

const FIRST_LOAD_INDEX = 30
/** Load in kg from load index 30 to 130. */
const loadsKg = [
  106, 109, 112, 115, 118, 121, 125, 128, 132, 136,
  140, 145, 150, 155, 160, 165, 170, 175, 180, 185,
  190, 195, 200, 206, 212, 218, 224, 230, 236, 243,
  250, 257, 265, 272, 280, 290, 300, 307, 315, 325,
  335, 345, 355, 365, 375, 387, 400, 412, 425, 437,
  450, 462, 475, 487, 500, 515, 530, 545, 560, 580,
  600, 615, 630, 650, 670, 690, 710, 730, 750, 775,
  800, 825, 850, 875, 900, 925, 950, 975, 1000, 1030,
  1060, 1090, 1120, 1150, 1180, 1215, 1250, 1285, 1320, 1360,
  1400, 1450, 1500, 1550, 1600, 1650, 1700, 1750, 1800, 1850,
  1900,
]

/** The load per tyre for a load index; null outside 30 to 130. */
export function loadKg(index: number): number | null {
  return loadsKg[index - FIRST_LOAD_INDEX] ?? null
}

const speedsKmh: Partial<Record<string, number>> = {
  B: 50, C: 60, D: 65, E: 70, F: 80, G: 90, J: 100, K: 110, L: 120, M: 130, N: 140, P: 150,
  Q: 160, R: 170, S: 180, T: 190, U: 200, H: 210, V: 240, W: 270, Y: 300,
}

const sizePattern = /^(P|LT|ST|T)? ?(\d{2,3})(?: ?\/ ?(\d{2,3}))? ?(Z?RF?|D|B|-) ?(\d{2}(?:[.,]\d)?)( ?C(?![A-Z]))?(?: ?(.+))?$/
/** Load index and speed symbol: "91", "91V", "104/102T", "96 (Y)", "(96Y)" or "(Y)". */
const servicePattern = /^(?:(\d{2,3})(?: ?\/ ?(\d{2,3}))?(?: ?([A-Z]|\([WY]\)))?|\((\d{2,3}) ?([WY])\)|(\([WY]\)))(?= |$)/
const extraPattern = /^(?:(XL|EXTRA ?LOAD|REINFORCED)|(M ?[+&] ?S)|(M\/C)|(TL|TUBELESS|TT|TUBE ?TYPE))(?: |$)/

const within = (n: number, min: number, max: number) => n >= min && n <= max

/**
 * Reads a size marking like "205/55 R16 91V", tolerant of case and spacing.
 * Null when any part isn't understood, so a typo never gets a wrong meaning.
 */
export function parseTyreSize(input: string): TyreSize | null {
  const m = sizePattern.exec(input.trim().toUpperCase().replace(/\s+/g, ' ').replace('–', '-'))
  if (!m) return null
  const code = m[4] ?? ''
  const size: TyreSize = {
    prefix: (m[1] as TyreSize['prefix'] | undefined) ?? null,
    widthMm: Number(m[2]),
    aspect: m[3] === undefined ? null : Number(m[3]),
    constructionCode: code,
    construction: code.includes('R') ? 'radial' : code === 'B' ? 'belted' : 'diagonal',
    highSpeed: code.startsWith('Z'),
    runFlat: code.endsWith('F'),
    rimIn: Number(m[5]?.replace(',', '.')),
    commercial: m[6] !== undefined,
    loadIndexes: [],
    speed: null,
    extraLoad: null,
    mudSnow: null,
    motorcycle: false,
    tube: null,
  }
  if (!within(size.widthMm, 50, 500) || !within(size.rimIn, 8, 30)) return null
  if (size.aspect !== null && !within(size.aspect, 20, 100)) return null

  // Load index and speed come first or, on motorcycle tyres, after "M/C".
  let rest = m[7] ?? ''
  let serviceRead = false
  while (rest !== '') {
    const extra = extraPattern.exec(rest)
    if (extra) {
      if (extra[1]) size.extraLoad = extra[1]
      if (extra[2]) size.mudSnow = extra[2]
      if (extra[3]) size.motorcycle = true
      if (extra[4]) size.tube = extra[4] === 'TL' || extra[4] === 'TUBELESS' ? 'TL' : 'TT'
      rest = rest.slice(extra[0].length)
      continue
    }
    const service = serviceRead ? null : servicePattern.exec(rest)
    if (!service) return null
    serviceRead = true
    size.loadIndexes = [service[1] ?? service[4], service[2]].filter((v) => v !== undefined).map(Number)
    const symbol = service[3] ?? service[6] ?? (service[5] ? `(${service[5]})` : undefined)
    if (symbol) {
      const kmh = speedsKmh[symbol.replace(/[()]/g, '')]
      if (kmh === undefined) return null
      size.speed = { code: symbol, kmh, above: symbol.startsWith('(') }
    }
    rest = rest.slice(service[0].length).trimStart()
  }
  return size
}

/** Sidewall height and overall diameter in mm; null without an aspect ratio. */
export function tyreDimensions(size: Pick<TyreSize, 'widthMm' | 'aspect' | 'rimIn'>): { sidewallMm: number; diameterMm: number } | null {
  if (size.aspect === null) return null
  const sidewallMm = (size.widthMm * size.aspect) / 100
  return { sidewallMm, diameterMm: 2 * sidewallMm + size.rimIn * 25.4 }
}

/**
 * The production date from a DOT code: its four digits (WWYY) alone or a full
 * code ending in them, which has 8 to 13 characters after "DOT". Null when it
 * isn't one or its week is still to come.
 */
export function parseDotCode(input: string, now = new Date()): (DotAge & { code: string }) | null {
  const body = input.trim().toUpperCase().replace(/^DOT/, '')
  const length = body.replace(/[\s-]/g, '').length
  const code = /^[A-Z0-9\s-]*?(\d{4})$/.exec(body)?.[1]
  if (code === undefined || (length !== 4 && !within(length, 8, 13))) return null
  const age = parseDotAge(code, now)
  if (!age || Date.UTC(age.year, 0, 1 + (age.week - 1) * 7) > now.getTime()) return null
  return { ...age, code }
}
