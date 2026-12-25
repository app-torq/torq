import { describe, expect, it } from 'vitest'
import { createFormatter, defaultPrefs } from '../../lib/format'
import { UNIT_PRESETS, type UnitKey } from '../../lib/units'
import { conversionTypes, conversionUnits, convert, defaultUnits, findUnit, readType, readValue, resultDecimals, type ConversionType } from './converter'

const fmt = createFormatter(defaultPrefs, (u) => u)

function shown(type: ConversionType, value: number, from: UnitKey, to: UnitKey): string {
  const result = convert(value, findUnit(type, from), findUnit(type, to))
  return fmt.number(result, { maxDecimals: resultDecimals(result) })
}

describe('convert', () => {
  it.each<[ConversionType, number, UnitKey, string, UnitKey]>([
    ['torque', 100, 'nm', '73.756', 'lbft'],
    ['torque', 100, 'lbft', '135.58', 'nm'],
    ['torque', 1, 'lbft', '12', 'lbin'],
    ['torque', 12, 'lbin', '1', 'lbft'],
    ['torque', 1, 'nm', '10.197', 'kgfcm'],
    ['torque', 10, 'kgfcm', '0.98067', 'nm'],
    ['volume', 1, 'gal', '3.7854', 'l'],
    ['volume', 1, 'l', '1.0567', 'qt'],
    ['volume', 1, 'qt', '32', 'fl_oz'],
    ['volume', 1, 'fl_oz', '29.574', 'ml'],
    ['volume', 4, 'qt', '1', 'gal'],
    ['temperature', 25, 'c', '77', 'f'],
    ['temperature', 212, 'f', '100', 'c'],
    ['temperature', 32, 'f', '0', 'c'],
    ['temperature', -40, 'f', '-40', 'c'],
    ['temperature', -273.15, 'c', '-459.67', 'f'],
    ['distance', 100, 'km', '62.137', 'mi'],
    ['distance', 1, 'mi', '1.6093', 'km'],
    ['pressure', 2.5, 'bar', '36.259', 'psi'],
    ['pressure', 32, 'psi', '2.2063', 'bar'],
    ['pressure', 1, 'bar', '100', 'kpa'],
    ['pressure', 250, 'kpa', '2.5', 'bar'],
    ['power', 110, 'kw', '149.56', 'ps'],
    ['power', 150, 'ps', '110.32', 'kw'],
    ['power', 300, 'hp', '223.71', 'kw'],
  ])('%s: %d %s is %s %s', (type, value, from, expected, to) => {
    expect(shown(type, value, from, to)).toBe(expected)
  })

  it('returns to the starting value for every pair of units', () => {
    for (const type of conversionTypes) {
      for (const from of conversionUnits[type]) {
        for (const to of conversionUnits[type]) {
          expect(convert(convert(12.5, from, to), to, from)).toBeCloseTo(12.5, 6)
        }
      }
    }
  })
})

describe('precision', () => {
  it('keeps tiny and large values useful, without scientific notation', () => {
    expect(shown('volume', 0.001, 'ml', 'gal')).toBe('0.00000026417')
    expect(shown('volume', 1, 'gal', 'ml')).toBe('3,785.4')
    expect(shown('volume', 123456, 'l', 'ml')).toBe('123,456,000')
    expect(shown('distance', 123456, 'mi', 'km')).toBe('198,683')
  })

  it('hides floating point noise and never shows -0', () => {
    expect(shown('volume', 0.3, 'l', 'ml')).toBe('300')
    expect(shown('temperature', -17.7777777777778, 'c', 'f')).toBe('0')
    expect(shown('torque', -0, 'nm', 'lbft')).toBe('0')
  })
})

describe('readValue', () => {
  const read = (raw: string, type: ConversionType, from: UnitKey) => readValue(raw, type, findUnit(type, from), 'point')

  it('allows negative values for temperatures down to absolute zero only', () => {
    expect(read('-40', 'temperature', 'c')).toEqual({ value: -40 })
    expect(read('-273.15', 'temperature', 'c')).toEqual({ value: -273.15 })
    expect(read('-273.16', 'temperature', 'c')).toEqual({ error: 'absoluteZero' })
    expect(read('-459.67', 'temperature', 'f')).toEqual({ value: -459.67 })
    expect(read('-459.68', 'temperature', 'f')).toEqual({ error: 'absoluteZero' })
    expect(read('-1', 'torque', 'nm')).toEqual({ error: 'negative' })
  })

  it('tells empty from unreadable input and follows the number format', () => {
    expect(read(' ', 'torque', 'nm')).toBeNull()
    expect(read('abc', 'torque', 'nm')).toEqual({ error: 'invalid' })
    expect(readValue('2,5', 'torque', findUnit('torque', 'nm'), 'comma')).toEqual({ value: 2.5 })
  })
})

describe('decimal comma in the point format', () => {
  it.each([['2,5', 2.5], ['-2,75', undefined], ['1,250', 1250], ['1,250.5', 1250.5], ['0,0625', 0.0625]])('reads %s', (raw, value) => {
    const read = readValue(raw, 'torque', findUnit('torque', 'nm'), 'point')
    expect(read).toEqual(value === undefined ? { error: 'negative' } : { value })
  })
})

describe('defaults', () => {
  it('converts into the preferred unit from the other system', () => {
    const { metric, us } = UNIT_PRESETS
    expect(defaultUnits('torque', metric)).toEqual({ from: 'lbft', to: 'nm' })
    expect(defaultUnits('torque', us)).toEqual({ from: 'nm', to: 'lbft' })
    expect(defaultUnits('volume', us)).toEqual({ from: 'l', to: 'qt' })
    expect(defaultUnits('temperature', metric)).toEqual({ from: 'f', to: 'c' })
    expect(defaultUnits('temperature', us)).toEqual({ from: 'c', to: 'f' })
    expect(defaultUnits('pressure', { ...metric, pressure_unit: 'kpa' })).toEqual({ from: 'psi', to: 'kpa' })
    expect(defaultUnits('power', { ...metric, power_unit: 'ps' })).toEqual({ from: 'kw', to: 'ps' })
  })

  it('falls back to torque for an unknown type', () => {
    expect(readType('pressure')).toBe('pressure')
    expect(readType('toString')).toBe('torque')
    expect(readType(null)).toBe('torque')
  })
})
