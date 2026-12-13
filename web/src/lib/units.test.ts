import { describe, expect, it } from 'vitest'
import { createFormatter, defaultPrefs, distanceField, metricField, metricToInput, parseDistance, readDistance, readMetricField } from './format'
import { DISPLACEMENT, DISTANCE, FUEL_VOLUME, LENGTH, POWER, PRESSURE, QUANTITY, TORQUE, UNIT_PRESETS, economyIn, formatToolSize, fromMetric, fuelPriceSpec, fuelVolumeUnit, kmIn, parseToolSize, presetOf, toMetric, toolSizeInput, toolSizeUnitFor, toolSizeUnits, type UnitKey } from './units'

describe('unit conversion', () => {
  it('round-trips whole numbers in the larger unit through integer storage', () => {
    for (let mi = 0; mi < 300_000; mi += 997) {
      expect(Math.round(fromMetric(toMetric(mi, DISTANCE.mi, true), DISTANCE.mi))).toBe(mi)
    }
    for (let ci = 1; ci < 1000; ci += 7) {
      expect(Math.round(fromMetric(toMetric(ci, DISPLACEMENT.ci, true), DISPLACEMENT.ci))).toBe(ci)
    }
    for (let hp = 1; hp < 2000; hp += 3) {
      expect(Math.round(fromMetric(toMetric(hp, POWER.hp, true), POWER.hp))).toBe(hp)
    }
  })

  it('keeps psi and lb-ft stable at four decimals', () => {
    expect(fromMetric(toMetric(33, PRESSURE.psi, false), PRESSURE.psi).toFixed(1)).toBe('33.0')
    expect(fromMetric(toMetric(88.5, TORQUE.lbft, false), TORQUE.lbft).toFixed(1)).toBe('88.5')
    expect(toMetric(5, QUANTITY.qt, true)).toBe(4732)
  })

  it('parses distances in the vehicle unit', () => {
    expect(parseDistance('12,345', 'mi', 'point')).toBe(19867)
    expect(parseDistance('12345', 'km', 'point')).toBe(12345)
    expect(parseDistance('1.5', 'mi', 'point')).toBeNull()
    expect(parseDistance('-1', 'km', 'point')).toBeNull()
    expect(kmIn(19868, 'mi')).toBe(12345)
  })

  it('keeps the stored value of untouched fields', () => {
    const cc = metricField(1998, DISPLACEMENT.l, 'point')
    expect(cc.text).toBe('2')
    expect(readMetricField('2', cc, DISPLACEMENT.l, 'point', true)).toBe(1998)
    expect(readMetricField('2.5', cc, DISPLACEMENT.l, 'point', true)).toBe(2500)
    expect(readMetricField('x', cc, DISPLACEMENT.l, 'point', true)).toBeUndefined()
    const km = distanceField(15000, 'mi', 'point')
    expect(km.text).toBe('9321')
    expect(readDistance('9321', km, 'mi', 'point')).toBe(15000)
    expect(readDistance('9000', km, 'mi', 'point')).toBe(14484)
  })

  it('recognizes presets', () => {
    expect(presetOf(UNIT_PRESETS.us)).toBe('us')
    expect(presetOf({ ...UNIT_PRESETS.metric, power_unit: 'ps' })).toBeNull()
  })
})

describe('small lengths (#28)', () => {
  it('converts mm and inches with sensible precision', () => {
    expect(fromMetric(25.4, LENGTH.fine.in)).toBe(1)
    expect(toMetric(0.035, LENGTH.fine.in, false)).toBe(0.889)
    expect(metricToInput(0.1, LENGTH.fine.in, 'point')).toBe('0.004')
    expect(metricToInput(35, LENGTH.sag.in, 'point')).toBe('1.38')
    expect(metricToInput(0.1, LENGTH.fine.mm, 'comma')).toBe('0,1')
  })

  it('saves an untouched value unchanged and reads typed inches back the same', () => {
    const field = metricField(0.15, LENGTH.fine.in, 'point')
    expect(readMetricField(field.text, field, LENGTH.fine.in, 'point', false)).toBe(0.15)
    const typed = readMetricField('0.035', field, LENGTH.fine.in, 'point', false) ?? 0
    expect(metricToInput(typed, LENGTH.fine.in, 'point')).toBe('0.035')
  })

  it('shows brake pad and disc thickness with one decimal in mm and three in inches (#186)', () => {
    expect(metricToInput(10.5, LENGTH.wear.mm, 'comma')).toBe('10,5')
    expect(metricToInput(22, LENGTH.wear.in, 'point')).toBe('0.866')
    expect(toMetric(0.866, LENGTH.wear.in, false)).toBe(21.9964)
    const field = metricField(22, LENGTH.wear.in, 'point')
    expect(readMetricField(field.text, field, LENGTH.wear.in, 'point', false)).toBe(22)
  })

  it('presets: US uses inches, metric and UK millimetres', () => {
    expect(UNIT_PRESETS.us.length_unit).toBe('in')
    expect(UNIT_PRESETS.metric.length_unit).toBe('mm')
    expect(UNIT_PRESETS.uk.length_unit).toBe('mm')
  })
})

describe('fuel (#184)', () => {
  it('shows fuel in litres, or US gallons for quart users', () => {
    expect(fuelVolumeUnit('l')).toBe('l')
    expect(fuelVolumeUnit('qt')).toBe('gal')
    expect(fuelVolumeUnit(undefined)).toBe('l')
    expect(toMetric(10, FUEL_VOLUME.gal, true)).toBe(37854)
    expect(metricToInput(42150, FUEL_VOLUME.l, 'comma')).toBe('42,15')
  })

  it('converts the price per litre to the price per gallon and back', () => {
    // 179.9 cents per litre is €1.799/L, or 6.81 per US gallon.
    expect(fromMetric(179.9, fuelPriceSpec('l'))).toBeCloseTo(1.799, 6)
    expect(fromMetric(179.9, fuelPriceSpec('gal'))).toBeCloseTo(6.8099, 3)
    expect(toMetric(1.799, fuelPriceSpec('l'), false)).toBe(179.9)
    expect(toMetric(3.499, fuelPriceSpec('gal'), false)).toBe(92.4338)
    const field = metricField(92.4337, fuelPriceSpec('gal'), 'point')
    expect(field.text).toBe('3.499')
    expect(readMetricField('3.499', field, fuelPriceSpec('gal'), 'point', false)).toBe(92.4337)
  })

  it('computes fuel economy in every unit', () => {
    // 35 L over 500 km.
    expect(economyIn(500, 35_000, 'l_per_100km')).toBeCloseTo(7, 6)
    expect(economyIn(500, 35_000, 'km_per_l')).toBeCloseTo(14.2857, 3)
    expect(economyIn(500, 35_000, 'mpg_us')).toBeCloseTo(33.6024, 3)
    expect(economyIn(500, 35_000, 'mpg_uk')).toBeCloseTo(40.3549, 3)
    expect(economyIn(0, 35_000, 'l_per_100km')).toBeNull()
    expect(economyIn(500, 0, 'mpg_us')).toBeNull()
  })
})

describe('tool sizes', () => {
  const fmtFor = (numberFormat: 'point' | 'comma') => {
    const f = createFormatter({ ...defaultPrefs, numberFormat }, (u) => u)
    return { number: f.number, unit: (u: UnitKey) => u as string }
  }
  const point = fmtFor('point')
  const comma = fmtFor('comma')

  it('shows SAE sizes as reduced fractions of an inch', () => {
    expect(formatToolSize(9.525, 'sae', point)).toBe('3/8″')
    expect(formatToolSize(12.7, 'sae', point)).toBe('1/2″')
    expect(formatToolSize(31.75, 'sae', point)).toBe('1 1/4″')
    expect(formatToolSize(0.396875, 'sae', point)).toBe('1/64″')
    expect(formatToolSize(25.4, 'sae', point)).toBe('1″')
    // Within 0.01 mm of 3/8″.
    expect(formatToolSize(9.53, 'sae', point)).toBe('3/8″')
  })

  it('shows SAE sizes off the 1/64″ steps as decimal inches and whole feet in ft', () => {
    expect(formatToolSize(10, 'sae', point)).toBe('0.39″')
    expect(formatToolSize(10, 'sae', comma)).toBe('0,39″')
    expect(formatToolSize(304.8, 'sae', point)).toBe('1 ft')
    expect(formatToolSize(609.6, 'sae', point)).toBe('2 ft')
    expect(formatToolSize(457.2, 'sae', point)).toBe('18″')
  })

  it('shows metric sizes and sizes without a standard in mm, from 1000 mm in m', () => {
    expect(formatToolSize(10, 'metric', point)).toBe('10 mm')
    expect(formatToolSize(12.5, '', point)).toBe('12.5 mm')
    expect(formatToolSize(12.5, '', comma)).toBe('12,5 mm')
    expect(formatToolSize(5.555, 'metric', point)).toBe('5.56 mm')
    expect(formatToolSize(1000, 'metric', point)).toBe('1 m')
    expect(formatToolSize(1250, '', comma)).toBe('1,25 m')
  })

  it('parses decimals in any unit, with either decimal separator', () => {
    expect(parseToolSize('10', 'mm')).toBe(10)
    expect(parseToolSize('12,5', 'mm')).toBe(12.5)
    expect(parseToolSize('1.5', 'cm')).toBe(15)
    expect(parseToolSize('1,2', 'm')).toBe(1200)
    expect(parseToolSize('0.375', 'in')).toBe(9.525)
    expect(parseToolSize('2', 'ft')).toBe(609.6)
    expect(parseToolSize('', 'mm')).toBeNull()
    expect(parseToolSize('  ', 'in')).toBeNull()
    expect(parseToolSize('abc', 'mm')).toBeUndefined()
    expect(parseToolSize('0', 'mm')).toBeUndefined()
    expect(parseToolSize('-3', 'mm')).toBeUndefined()
    expect(parseToolSize('3/8', 'mm')).toBeUndefined()
  })

  it('parses inch fractions', () => {
    expect(parseToolSize('3/8', 'in')).toBe(9.525)
    expect(parseToolSize('1 1/4', 'in')).toBe(31.75)
    expect(parseToolSize('1-1/4', 'in')).toBe(31.75)
    expect(parseToolSize('3/8″', 'in')).toBe(9.525)
    expect(parseToolSize('1/2"', 'in')).toBe(12.7)
    expect(parseToolSize('1/0', 'in')).toBeUndefined()
  })

  it('edits a stored size in the unit it is shown in', () => {
    expect(toolSizeUnitFor(9.525, 'sae')).toBe('in')
    expect(toolSizeUnitFor(609.6, 'sae')).toBe('ft')
    expect(toolSizeUnitFor(null, 'sae')).toBe('in')
    expect(toolSizeUnitFor(10, 'metric')).toBe('mm')
    expect(toolSizeUnitFor(1500, '')).toBe('m')
    expect(toolSizeInput(31.75, 'in')).toBe('1 1/4')
    expect(toolSizeInput(10, 'in')).toBe('0.3937')
    expect(toolSizeInput(12.5, 'mm', ',')).toBe('12,5')
    expect(toolSizeInput(1500, 'm')).toBe('1.5')
    expect(toolSizeInput(null, 'mm')).toBe('')
    expect(toolSizeUnits('sae')).toEqual(['in', 'ft'])
    expect(toolSizeUnits('')).toEqual(['mm', 'cm', 'm'])
  })
})
