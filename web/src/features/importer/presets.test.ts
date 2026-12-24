import { describe, expect, it } from 'vitest'
import type { ServiceCategory } from '../../lib/types'
import { parseCSV } from './csv'
import {
  classifySkipReason,
  matchCategory,
  parseCostCents,
  parseDate,
  parseOdometerKm,
  parseVolumeMl,
} from './parse'
import {
  buildRowsFromCSV,
  guessColumnMapping,
  isFuelCSV,
  parseHammondJSON,
  toBatchImportRequest,
} from './presets'

function makeCat(id: number, builtinKey: string | null, customName: string | null = null): ServiceCategory {
  return {
    id,
    builtin_key: builtinKey,
    custom_name: customName,
    is_fluid: builtinKey === 'engine_oil' || builtinKey === 'brake_fluid' || builtinKey === 'coolant',
    default_interval_km: null,
    default_interval_months: null,
    archived: false,
    vehicle_type: null,
  }
}

const CATEGORIES: ServiceCategory[] = [
  makeCat(1, 'engine_oil'),
  makeCat(2, 'transmission_fluid'),
  makeCat(3, 'brake_fluid'),
  makeCat(4, 'coolant'),
  makeCat(5, 'air_filter'),
  makeCat(6, 'cabin_filter'),
  makeCat(7, 'fuel_filter'),
  makeCat(8, 'spark_glow_plugs'),
  { ...makeCat(9, 'brake_pads_rotors'), archived: true },
  makeCat(10, 'timing_belt_chain'),
  makeCat(11, 'tyres'),
  makeCat(12, 'other'),
  makeCat(13, null, 'Battery'),
  makeCat(14, 'brake_pads'),
  makeCat(15, 'brake_rotors'),
  makeCat(17, 'v_belt'),
  makeCat(18, 'drive_belt'),
]

const OTHER_ID = 12

describe('parse utilities', () => {
  it('parses ISO, EU dot, DMY, and MDY dates and rejects invalid calendar dates', () => {
    expect(parseDate('2024-05-15', 'auto')).toBe('2024-05-15')
    expect(parseDate('2024-05-15T14:30:00Z', 'auto')).toBe('2024-05-15')
    expect(parseDate('15.05.2024', 'auto')).toBe('2024-05-15')
    expect(parseDate('05/06/2024', 'dmy')).toBe('2024-06-05')
    expect(parseDate('05/06/2024', 'mdy')).toBe('2024-05-06')
    expect(parseDate('2024-02-29', 'ymd')).toBe('2024-02-29')
    expect(parseDate('2023-02-29', 'ymd')).toBeNull()
    expect(parseDate('31.04.2024', 'dmy')).toBeNull()
    expect(parseDate('', 'auto')).toBeNull()
  })

  it('parses US and EU currency strings to cents', () => {
    expect(parseCostCents('')).toBeNull()
    expect(parseCostCents('$1,234.56')).toBe(123456)
    expect(parseCostCents('1.234,56 €')).toBe(123456)
    expect(parseCostCents('45,50 €')).toBe(4550)
    expect(parseCostCents('CHF 89.90')).toBe(8990)
    expect(parseCostCents("CHF 1'250.00")).toBe(125000)
    expect(parseCostCents('£42')).toBe(4200)
    expect(Number.isNaN(parseCostCents('-10.00'))).toBe(true)
    expect(Number.isNaN(parseCostCents('free'))).toBe(true)
  })

  it('parses odometers with separators and converts miles to km', () => {
    expect(parseOdometerKm('', 'km')).toBeNull()
    expect(parseOdometerKm('125,000 km', 'km')).toBe(125000)
    expect(parseOdometerKm('125.000', 'km')).toBe(125000)
    expect(parseOdometerKm('125 000 km', 'km')).toBe(125000)
    expect(parseOdometerKm('100,000 miles', 'mi')).toBe(160934)
    expect(parseOdometerKm('1000 mi', 'mi')).toBe(1609)
    expect(Number.isNaN(parseOdometerKm('-500', 'km'))).toBe(true)
  })

  it('classifies fuel and compliance rows while sparing fuel components', () => {
    expect(classifySkipReason('Fuel fill-up')).toBe('fuel')
    expect(classifySkipReason('Gasoline')).toBe('fuel')
    expect(classifySkipReason('Diesel')).toBe('fuel')
    expect(classifySkipReason('Tanken Super E10')).toBe('fuel')
    expect(classifySkipReason('Fuel filter')).toBeNull()
    expect(classifySkipReason('Fuel pump replacement')).toBeNull()
    expect(classifySkipReason('Kraftstofffilter')).toBeNull()

    expect(classifySkipReason('Road Tax')).toBe('compliance')
    expect(classifySkipReason('Car Insurance')).toBe('compliance')
    expect(classifySkipReason('TÜV / HU/AU')).toBe('compliance')
    expect(classifySkipReason('MOT Inspection')).toBe('compliance')
    expect(classifySkipReason('Highway Toll / Vignette')).toBe('compliance')
    expect(classifySkipReason('Kfz-Steuer')).toBe('compliance')
    expect(classifySkipReason('Engine Oil Change')).toBeNull()
  })

  it('matches categories in English and German including Fuel filter', () => {
    expect(matchCategory('Engine Oil & Filter', CATEGORIES, OTHER_ID)).toBe(1)
    expect(matchCategory('Motorölwechsel 5W-30', CATEGORIES, OTHER_ID)).toBe(1)
    expect(matchCategory('Bremsflüssigkeit', CATEGORIES, OTHER_ID)).toBe(3)
    expect(matchCategory('Fuel filter', CATEGORIES, OTHER_ID)).toBe(7)
    expect(matchCategory('Zündkerzen', CATEGORIES, OTHER_ID)).toBe(8)
    expect(matchCategory('Reifen wechseln', CATEGORIES, OTHER_ID)).toBe(11)
    expect(matchCategory('12V Battery replacement', CATEGORIES, OTHER_ID)).toBe(13)
    expect(matchCategory('Unrelated misc task', CATEGORIES, OTHER_ID)).toBe(OTHER_ID)
  })

  it('matches brake pads and rotors separately and never the archived Brake Pads/Rotors', () => {
    expect(matchCategory('Brake Pads', CATEGORIES, OTHER_ID)).toBe(14)
    expect(matchCategory('Brake Rotors', CATEGORIES, OTHER_ID)).toBe(15)
    expect(matchCategory('Replaced front brake discs', CATEGORIES, OTHER_ID)).toBe(15)
    expect(matchCategory('Rotors resurfaced', CATEGORIES, OTHER_ID)).toBe(15)
    expect(matchCategory('Front brake pad swap', CATEGORIES, OTHER_ID)).toBe(14)
    expect(matchCategory('Brakes', CATEGORIES, OTHER_ID)).toBe(14)
    expect(matchCategory('Brake fluid flush', CATEGORIES, OTHER_ID)).toBe(3)
    expect(matchCategory('Bremsscheiben vorne', CATEGORIES, OTHER_ID)).toBe(15)
    expect(matchCategory('Bremsbeläge hinten', CATEGORIES, OTHER_ID)).toBe(14)
    expect(matchCategory('Bremsklötze erneuert', CATEGORIES, OTHER_ID)).toBe(14)
    expect(matchCategory('Bremse geprüft', CATEGORIES, OTHER_ID)).toBe(14)
    // The legacy label and key go to pads, not to the archived category.
    expect(matchCategory('Brake Pads/Rotors', CATEGORIES, OTHER_ID)).toBe(14)
    expect(matchCategory('Bremsbeläge/-scheiben', CATEGORIES, OTHER_ID)).toBe(14)
    expect(matchCategory('brake_pads_rotors', CATEGORIES, OTHER_ID)).toBe(14)
  })

  it('tells the V-belt from the timing belt and the motorcycle drive belt', () => {
    for (const text of ['V-Belt/Serpentine Belt', 'Keilriemen/Keilrippenriemen', 'v_belt', 'V-belt', 'Keilriemen', 'serpentine belt', 'Keilrippenriemen erneuert', 'Replaced alternator belt']) {
      expect(matchCategory(text, CATEGORIES, OTHER_ID), text).toBe(17)
    }
    for (const text of ['Timing belt', 'Timing belt and serpentine belt', 'Zahnriemen', 'Zahnriemen und Keilriemen']) {
      expect(matchCategory(text, CATEGORIES, OTHER_ID), text).toBe(10)
    }
    expect(matchCategory('Drive belt', CATEGORIES, OTHER_ID)).toBe(18)
    expect(matchCategory('Zahnriemen (Antrieb)', CATEGORIES, OTHER_ID)).toBe(18)
  })

  it("prefers the user's own V-belt category on an exact match", () => {
    const cats = [...CATEGORIES, makeCat(19, null, 'V-belt'), makeCat(20, null, 'Keilriemen')]
    expect(matchCategory('V-belt', cats, OTHER_ID)).toBe(19)
    expect(matchCategory('Keilriemen', cats, OTHER_ID)).toBe(20)
    expect(matchCategory('V-Belt/Serpentine Belt', cats, OTHER_ID)).toBe(17)
  })

  it('skips archived categories, custom ones included', () => {
    const cats = [...CATEGORIES, { ...makeCat(16, null, 'Wiper blades'), archived: true }]
    expect(matchCategory('Wiper blades', cats, OTHER_ID)).toBe(OTHER_ID)
  })
})

describe('LubeLogger CSV presets', () => {
  it('turns LubeLogger Fuel CSV rows in US gallons into fill-ups', () => {
    const csv = parseCSV(
      [
        'Date,Odometer,FuelConsumed,Cost,FuelEconomy,IsFillToFull,MissedFuelUp,Notes,Tags',
        '05/12/2024,100000,12.5,$45.00,30.1,True,False,Shell,roadtrip summer',
        '05/20/2024,100300,4.25,$15.30,,False,True,,',
      ].join('\n'),
    )
    expect(isFuelCSV(csv.headers)).toBe(true)
    const mapping = guessColumnMapping(csv.headers, 'lubelogger_service')
    expect(mapping.volume).toBe(2)
    expect(mapping.fullTank).toBe(5)
    expect(mapping.missedPrevious).toBe(6)
    const built = buildRowsFromCSV(csv.headers, csv.rows, {
      source: 'lubelogger_service',
      mapping,
      distanceUnit: 'mi',
      dateFormat: 'mdy',
      defaultKind: 'service',
      defaultCategoryId: OTHER_ID,
      categories: CATEGORIES,
      volumeUnit: 'gal_us',
    })
    expect(built.skippedFuel).toBe(0)
    expect(built.rows.map((r) => r.kind)).toEqual(['fill_up', 'fill_up'])
    expect(toBatchImportRequest(built.rows)).toEqual({
      services: [],
      repairs: [],
      accessories: [],
      fill_ups: [
        {
          row_index: 1,
          fill_date: '2024-05-12',
          odometer_km: 160934,
          volume_ml: 47318,
          total_cost_cents: 4500,
          full_tank: true,
          missed_previous: false,
          notes: 'Shell\nTags: roadtrip, summer',
        },
        {
          row_index: 2,
          fill_date: '2024-05-20',
          odometer_km: 161417,
          volume_ml: 16088,
          total_cost_cents: 1530,
          full_tank: false,
          missed_previous: true,
          notes: '',
        },
      ],
    })
  })

  it('reads litres with a decimal comma, defaults to a full tank and flags bad amounts', () => {
    const csv = parseCSV(
      [
        'Date;Odometer;FuelConsumed;Cost;Notes',
        '01.08.2024;75500;42,5;68,00 €;Aral',
        '02.08.2024;75900;;10,00;',
        '03.08.2024;76300;0;10,00;',
        '04.08.2024;76700;viel;10,00;',
        ';77000;30;50,00;',
      ].join('\n'),
    )
    const built = buildRowsFromCSV(csv.headers, csv.rows, {
      source: 'lubelogger_service',
      mapping: guessColumnMapping(csv.headers, 'lubelogger_service'),
      distanceUnit: 'km',
      dateFormat: 'dmy',
      defaultKind: 'service',
      defaultCategoryId: OTHER_ID,
      categories: CATEGORIES,
      volumeUnit: 'l',
    })
    expect(built.rows[0]).toMatchObject({ kind: 'fill_up', volumeMl: 42500, costCents: 6800, fullTank: true, missedPrevious: false })
    expect(built.rows[0]?.parseError).toBeUndefined()
    expect(built.rows.slice(1).map((r) => r.parseError)).toEqual([
      'validation.positive',
      'validation.positive',
      'validation.positive',
      'validation.required',
    ])
    const batch = toBatchImportRequest(built.rows)
    expect(batch.fill_ups).toHaveLength(1)
    expect(batch.fill_ups?.[0]).toMatchObject({ row_index: 1, volume_ml: 42500, total_cost_cents: 6800, full_tank: true })
  })

  it('reads a partial fill-up column as the inverse of a full tank', () => {
    const csv = parseCSV('Date,Odometer,Gallons,Cost,PartialFuelUp\n2024-05-12,1000,10,40,True\n2024-05-19,1300,10,40,False')
    const mapping = guessColumnMapping(csv.headers, 'lubelogger_service')
    expect(mapping.fullTank).toBeNull()
    const built = buildRowsFromCSV(csv.headers, csv.rows, {
      source: 'lubelogger_service',
      mapping,
      distanceUnit: 'km',
      dateFormat: 'ymd',
      defaultKind: 'service',
      defaultCategoryId: OTHER_ID,
      categories: CATEGORIES,
      volumeUnit: 'gal_uk',
    })
    expect(built.rows.map((r) => r.fullTank)).toEqual([false, true])
    expect(built.rows[0]?.volumeMl).toBe(45461)
  })

  it('parses amounts into mL per unit', () => {
    expect(parseVolumeMl('', 'l')).toBeNull()
    expect(parseVolumeMl('42,5', 'l')).toBe(42500)
    expect(parseVolumeMl('42.50 L', 'l')).toBe(42500)
    expect(parseVolumeMl('10 gal', 'gal_us')).toBe(37854)
    expect(parseVolumeMl('10', 'gal_uk')).toBe(45461)
    expect(Number.isNaN(parseVolumeMl('0', 'l'))).toBe(true)
    expect(Number.isNaN(parseVolumeMl('-5', 'l'))).toBe(true)
    expect(Number.isNaN(parseVolumeMl('lots', 'l'))).toBe(true)
  })

  it('leaves fill_ups out of the batch when there are none', () => {
    const csv = parseCSV('Date,Odometer,Description,Cost\n2024-05-10,1000,Oil change,50')
    const built = buildRowsFromCSV(csv.headers, csv.rows, {
      source: 'lubelogger_service',
      mapping: guessColumnMapping(csv.headers, 'lubelogger_service'),
      distanceUnit: 'km',
      dateFormat: 'ymd',
      defaultKind: 'service',
      defaultCategoryId: OTHER_ID,
      categories: CATEGORIES,
    })
    const batch = toBatchImportRequest(built.rows)
    expect(batch.services).toHaveLength(1)
    expect('fill_ups' in batch).toBe(false)
  })

  it('parses LubeLogger Service CSV with mile-to-km conversion and skips compliance rows', () => {
    const csv = parseCSV(
      [
        'Date,Odometer,Description,Cost,Notes,Tags',
        '03/15/2024,100000,Engine Oil & Filter,$85.50,Liqui Moly 5W-30,maintenance',
        '04/01/2024,100500,Fuel filter,$32.00,Bosch filter,',
        '04/10/2024,100800,Annual Registration Tax,$150.00,DMV,',
      ].join('\n'),
    )
    expect(isFuelCSV(csv.headers)).toBe(false)
    const mapping = guessColumnMapping(csv.headers, 'lubelogger_service')
    const built = buildRowsFromCSV(csv.headers, csv.rows, {
      source: 'lubelogger_service',
      mapping,
      distanceUnit: 'mi',
      dateFormat: 'mdy',
      defaultKind: 'service',
      defaultCategoryId: OTHER_ID,
      categories: CATEGORIES,
    })

    expect(built.skippedFuel).toBe(0)
    expect(built.skippedCompliance).toBe(1)
    expect(built.rows).toHaveLength(3)
    expect(built.rows[2]?.kind).toBe('skip')
    expect(built.rows[2]?.skipReason).toBe('compliance')

    const batch = toBatchImportRequest(built.rows)
    expect(batch.services).toEqual([
      {
        row_index: 1,
        service_date: '2024-03-15',
        odometer_km: 160934,
        category_id: 1,
        category_key: null,
        category_name: null,
        brand: '',
        specification: 'Engine Oil & Filter',
        quantity_ml: null,
        oem_part_number: '',
        aftermarket_part_number: '',
        cost_cents: 8550,
        cost_type: '',
        notes: 'Liqui Moly 5W-30',
      },
      {
        row_index: 2,
        service_date: '2024-04-01',
        odometer_km: 161739,
        category_id: 7,
        category_key: null,
        category_name: null,
        brand: '',
        specification: 'Fuel filter',
        quantity_ml: null,
        oem_part_number: '',
        aftermarket_part_number: '',
        cost_cents: 3200,
        cost_type: '',
        notes: 'Bosch filter',
      },
    ])
    expect(batch.repairs).toEqual([])
    expect(batch.accessories).toEqual([])
  })

  it('parses LubeLogger Repair and Upgrade CSVs into repairs and accessories', () => {
    const repairCsv = parseCSV('Date,Odometer,Description,Cost,Notes\n2024-05-10,145000,Alternator replacement,€320.00,Bosch unit')
    const repairBuilt = buildRowsFromCSV(repairCsv.headers, repairCsv.rows, {
      source: 'lubelogger_repair',
      mapping: guessColumnMapping(repairCsv.headers, 'lubelogger_repair'),
      distanceUnit: 'km',
      dateFormat: 'ymd',
      defaultKind: 'repair',
      defaultCategoryId: OTHER_ID,
      categories: CATEGORIES,
    })
    const repairBatch = toBatchImportRequest(repairBuilt.rows)
    expect(repairBatch.repairs).toEqual([
      {
        row_index: 1,
        title: 'Alternator replacement',
        completed_on: '2024-05-10',
        odometer_km: 145000,
        symptom: '',
        root_cause: '',
        procedure_notes: 'Bosch unit',
        cost_cents: 32000,
        cost_type: '',
      },
    ])

    const upgradeCsv = parseCSV('DatePurchased,Odometer,Description,Cost,Notes\n2024-06-01,146000,Skid Plate,249.99,Aluminum')
    const upgradeBuilt = buildRowsFromCSV(upgradeCsv.headers, upgradeCsv.rows, {
      source: 'lubelogger_upgrade',
      mapping: guessColumnMapping(upgradeCsv.headers, 'lubelogger_upgrade'),
      distanceUnit: 'km',
      dateFormat: 'ymd',
      defaultKind: 'accessory',
      defaultCategoryId: OTHER_ID,
      categories: CATEGORIES,
    })
    const upgradeBatch = toBatchImportRequest(upgradeBuilt.rows)
    expect(upgradeBatch.accessories).toEqual([
      {
        row_index: 1,
        name: 'Skid Plate',
        manufacturer: '',
        model: '',
        part_number: '',
        installed_on: '2024-06-01',
        installed_odometer_km: 146000,
        part_cost_cents: 24999,
        notes: 'Aluminum',
      },
    ])
  })
})

describe('Hammond JSON & CSV and Generic CSV presets', () => {
  it('parses multi-vehicle Hammond JSON, flags fuel_logs without an amount, skips insurance/tax, and separates repairs', () => {
    const hammondJson = JSON.stringify({
      vehicles: [
        { id: 1, year: 2003, make: 'BMW', model: '325i' },
        { id: 2, year: 2018, make: 'Mazda', model: 'MX-5' },
      ],
      fuel_logs: [
        { vehicle_id: 1, date: '2024-01-10', odometer: 180000, cost: 75.5 },
        { vehicle_id: 2, date: '2024-01-12', odometer: 40000, cost: 52.0 },
      ],
      expenses: [
        { vehicle_id: 1, date: '2024-02-01', odometer: 181000, type: 'Maintenance', category: 'Oil', description: 'Oil change', cost: 80 },
        { vehicle_id: 1, date: '2024-02-15', odometer: 181200, type: 'Insurance', description: 'Annual insurance', cost: 620 },
        { vehicle_id: 1, date: '2024-03-01', odometer: 181500, type: 'Repair', description: 'Starter motor fix', cost: 350, notes: 'Replaced starter' },
        { vehicle_id: 2, date: '2024-04-01', odometer: 41000, type: 'Service', description: 'Brake fluid flush', cost: 90 },
      ],
    })

    const parsed = parseHammondJSON(hammondJson)
    expect(parsed.vehicles).toEqual([
      { id: '1', name: '2003 BMW 325i' },
      { id: '2', name: '2018 Mazda MX-5' },
    ])

    const bmw = parsed.extract('1', {
      distanceUnit: 'km',
      defaultCategoryId: OTHER_ID,
      categories: CATEGORIES,
    })
    expect(bmw.skippedFuel).toBe(0)
    expect(bmw.skippedCompliance).toBe(1)
    const bmwFuel = bmw.rows.find((r) => r.kind === 'fill_up')
    expect(bmwFuel?.parseError).toBe('validation.positive')
    const bmwBatch = toBatchImportRequest(bmw.rows)
    expect(bmwBatch.fill_ups).toBeUndefined()
    expect(bmwBatch.services).toHaveLength(1)
    expect(bmwBatch.services[0]?.category_id).toBe(1)
    expect(bmwBatch.services[0]?.cost_cents).toBe(8000)
    expect(bmwBatch.repairs).toHaveLength(1)
    expect(bmwBatch.repairs[0]?.title).toBe('Starter motor fix')
    expect(bmwBatch.repairs[0]?.cost_cents).toBe(35000)
  })

  it('turns Hammond JSON fill-ups into fill-up rows', () => {
    const parsed = parseHammondJSON(
      JSON.stringify({
        vehicles: [{ id: 'abc', make: 'Skoda', model: 'Fabia' }],
        fillups: [
          {
            vehicleId: 'abc',
            date: '2024-03-01T10:00:00Z',
            odoReading: 52000,
            fuelQuantity: 38.4,
            perUnitPrice: 1.789,
            totalAmount: 68.7,
            isTankFull: true,
            hasMissedFillup: false,
            comments: 'Aral',
          },
          { vehicleId: 'abc', date: '2024-03-15', odoReading: 52600, fuelQuantity: '20,5', totalAmount: 37.1, isTankFull: false, hasMissedFillup: true },
        ],
      }),
    )
    const built = parsed.extract('abc', { distanceUnit: 'km', defaultCategoryId: OTHER_ID, categories: CATEGORIES, volumeUnit: 'l' })
    expect(built.skippedFuel).toBe(0)
    expect(toBatchImportRequest(built.rows).fill_ups).toEqual([
      {
        row_index: 1,
        fill_date: '2024-03-01',
        odometer_km: 52000,
        volume_ml: 38400,
        total_cost_cents: 6870,
        full_tank: true,
        missed_previous: false,
        notes: 'Aral',
      },
      {
        row_index: 2,
        fill_date: '2024-03-15',
        odometer_km: 52600,
        volume_ml: 20500,
        total_cost_cents: 3710,
        full_tank: false,
        missed_previous: true,
        notes: '',
      },
    ])
  })

  it('parses Hammond CSV with type column separating services, repairs, and skipped rows', () => {
    const csv = parseCSV(
      [
        'date,mileage,type,description,amount,notes',
        '2024-01-20,50000,Maintenance,Coolant flush,$65.00,Done',
        '2024-02-20,50500,Repair,Water pump leak,$420.00,OEM pump',
        '2024-03-01,51000,Fuel,Gas station,$48.00,Full tank',
      ].join('\n'),
    )
    const mapping = guessColumnMapping(csv.headers, 'hammond_csv')
    const built = buildRowsFromCSV(csv.headers, csv.rows, {
      source: 'hammond_csv',
      mapping,
      distanceUnit: 'mi',
      dateFormat: 'ymd',
      defaultKind: 'service',
      defaultCategoryId: OTHER_ID,
      categories: CATEGORIES,
    })

    expect(built.skippedFuel).toBe(1)
    const batch = toBatchImportRequest(built.rows)
    expect(batch.services).toHaveLength(1)
    expect(batch.services[0]?.category_id).toBe(4)
    expect(batch.services[0]?.odometer_km).toBe(Math.round(50000 * 1.609344))
    expect(batch.repairs).toHaveLength(1)
    expect(batch.repairs[0]?.title).toBe('Water pump leak')
  })

  it('parses Generic semicolon CSV with German headers, EU decimals, and EU dates', () => {
    const csv = parseCSV(
      [
        'Datum;Kilometerstand;Beschreibung;Kosten;Notizen',
        '15.05.2024;125.000;Motoröl & Filter;1.234,56 €;5W-40',
        '20.06.2024;126 500;TÜV / HU/AU;149,00 €;Bestanden',
        '01.07.2024;127.000;Kraftstofffilter;39,95 €;Mann Filter',
      ].join('\n'),
    )
    expect(csv.delimiter).toBe(';')
    const mapping = guessColumnMapping(csv.headers, 'generic_csv')
    const built = buildRowsFromCSV(csv.headers, csv.rows, {
      source: 'generic_csv',
      mapping,
      distanceUnit: 'km',
      dateFormat: 'dmy',
      defaultKind: 'service',
      defaultCategoryId: OTHER_ID,
      categories: CATEGORIES,
    })

    expect(built.skippedCompliance).toBe(1)
    const batch = toBatchImportRequest(built.rows)
    expect(batch.services).toHaveLength(2)
    expect(batch.services[0]?.service_date).toBe('2024-05-15')
    expect(batch.services[0]?.odometer_km).toBe(125000)
    expect(batch.services[0]?.cost_cents).toBe(123456)
    expect(batch.services[0]?.category_id).toBe(1)
    expect(batch.services[1]?.category_id).toBe(7)
    expect(batch.services[1]?.cost_cents).toBe(3995)
  })
})
