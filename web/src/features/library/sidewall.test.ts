import { describe, expect, it } from 'vitest'
import { loadKg, parseDotCode, parseTyreSize, tyreDimensions } from './sidewall'

describe('parseTyreSize', () => {
  it('reads a full marking', () => {
    expect(parseTyreSize('205/55R16 91V')).toEqual({
      prefix: null, widthMm: 205, aspect: 55, constructionCode: 'R', construction: 'radial', highSpeed: false, runFlat: false,
      rimIn: 16, commercial: false, loadIndexes: [91], speed: { code: 'V', kmh: 240, above: false }, extraLoad: null, mudSnow: null, motorcycle: false, tube: null,
    })
  })

  it.each(['205/55 R16 91V', ' 205 / 55  r 16 91 v ', '205/55r1691v'])('tolerates case and spacing: %s', (text) => {
    expect(parseTyreSize(text)).toEqual(parseTyreSize('205/55R16 91V'))
  })

  it.each([
    ['P215/65 R15 95H', { prefix: 'P', loadIndexes: [95] }],
    ['LT245/75R16 120/116S', { prefix: 'LT', loadIndexes: [120, 116], speed: { code: 'S', kmh: 180, above: false } }],
    ['ST205/75R15', { prefix: 'ST', loadIndexes: [], speed: null }],
    ['T125/70 D17 98M', { prefix: 'T', construction: 'diagonal' }],
    ['225/75 R16C 121/120R', { commercial: true, loadIndexes: [121, 120], speed: { code: 'R', kmh: 170, above: false } }],
    ['255/35 ZR19 (96Y) XL', { highSpeed: true, construction: 'radial', loadIndexes: [96], speed: { code: '(Y)', kmh: 300, above: true }, extraLoad: 'XL' }],
    ['255/35 ZR19 96 (Y)', { loadIndexes: [96], speed: { code: '(Y)', kmh: 300, above: true } }],
    ['190/50 ZR17 (73W)', { loadIndexes: [73], speed: { code: '(W)', kmh: 270, above: true } }],
    ['255/35 ZR19 (Y)', { loadIndexes: [], speed: { code: '(Y)', kmh: 300, above: true } }],
    ['120/70 ZR17 58W', { highSpeed: true, speed: { code: 'W', kmh: 270, above: false } }],
    ['205/55 RF16 91W', { runFlat: true, construction: 'radial' }],
    ['120/70 ZR17 M/C 58W', { motorcycle: true, loadIndexes: [58], speed: { code: 'W', kmh: 270, above: false } }],
    ['180/55 ZR17 M/C (73W) TL', { motorcycle: true, tube: 'TL', loadIndexes: [73] }],
    ['90/90-21 54H M/C TT', { motorcycle: true, tube: 'TT', loadIndexes: [54] }],
    ['90/90-21 54H', { constructionCode: '-', construction: 'diagonal', rimIn: 21 }],
    ['130/90B16 73H', { construction: 'belted' }],
    ['165 R13 82T', { aspect: null, rimIn: 13 }],
    ['245/70 R19.5', { rimIn: 19.5 }],
    ['245/70 R19,5', { rimIn: 19.5 }],
    ['205/55 R16 91', { loadIndexes: [91], speed: null }],
    ['205/55 R16 94V Extra Load M+S', { extraLoad: 'EXTRA LOAD', mudSnow: 'M+S' }],
    ['205/55 R16 M+S reinforced', { extraLoad: 'REINFORCED', mudSnow: 'M+S' }],
  ])('reads %s', (text, expected) => {
    expect(parseTyreSize(text)).toMatchObject(expected)
  })

  it.each(['', 'abc', '205', '205/55', '205/55 R', '205/55 R1', '205/5 R16', '20/55 R16', '205/55 R99', '205/55 R161', '5.50-17', '205/55 R16 91X', '205/55 R16 91(V)', '205/55 R16 V', '205/55 R16 91VV', '205/55 R16 91V foo', '205/55 R16 91V 58W', 'X205/55 R16'])('does not guess at "%s"', (text) => {
    expect(parseTyreSize(text)).toBeNull()
  })
})

describe('loadKg', () => {
  it('covers load index 30 to 130', () => {
    expect([30, 58, 91, 100, 121, 130].map(loadKg)).toEqual([106, 236, 615, 800, 1450, 1900])
    expect(loadKg(29)).toBeNull()
    expect(loadKg(131)).toBeNull()
  })
})

describe('tyreDimensions', () => {
  it('computes sidewall height and overall diameter', () => {
    const d = tyreDimensions({ widthMm: 205, aspect: 55, rimIn: 16 })
    expect(d?.sidewallMm).toBeCloseTo(112.75)
    expect(d?.diameterMm).toBeCloseTo(631.9)
    expect(tyreDimensions({ widthMm: 165, aspect: null, rimIn: 13 })).toBeNull()
  })
})

describe('parseDotCode', () => {
  const now = new Date('2026-06-15T12:00:00Z') // week 24

  it.each(['2319', ' 2319 ', 'DOT 2319', 'DOT XXXX XXXX 2319', 'dot u2ll lmlr 2319', 'DOTU2LLLML12319', '4B08 4DHR 2319'])('reads %s', (text) => {
    expect(parseDotCode(text, now)).toMatchObject({ code: '2319', week: 23, year: 2019, ageYears: 7 })
  })

  it.each(['', '319', 'DOT XXXX XXXX 319', '12319', '0019', '5419', 'DOT', 'DOT XXXX', '2526', '0127', '1085'])('does not guess at "%s"', (text) => {
    expect(parseDotCode(text, now)).toBeNull()
  })

  it('accepts the current week', () => {
    expect(parseDotCode('2426', now)).toMatchObject({ week: 24, year: 2026, ageYears: 0 })
  })
})
