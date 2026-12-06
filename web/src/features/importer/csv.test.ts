import { describe, expect, it } from 'vitest'
import { detectDelimiter, parseCSV } from './csv'

describe('detectDelimiter', () => {
  it('defaults to comma for standard CSV headers', () => {
    expect(detectDelimiter('Date,Odometer,Description,Cost\n2024-01-01,1000,Oil,50')).toBe(',')
  })

  it('picks semicolon when header has more semicolons than commas', () => {
    expect(detectDelimiter('Datum;Kilometerstand;Beschreibung;Kosten\n15.05.2024;125.000;Öl;89,90')).toBe(';')
  })

  it('ignores delimiters inside quoted header fields', () => {
    expect(detectDelimiter('"Notes; details, etc.",Date,Cost\n"a;b;c",2024-01-01,10')).toBe(',')
  })

  it('strips UTF-8 BOM before detecting delimiter', () => {
    expect(detectDelimiter('\uFEFFDatum;Kosten\n2024-01-01;10')).toBe(';')
  })
})

describe('parseCSV', () => {
  it('strips UTF-8 BOM and parses CRLF line endings', () => {
    const input = '\uFEFFDate,Odometer,Description\r\n2024-05-01,120000,Oil change\r\n2024-06-01,125000,Air filter\r\n'
    const parsed = parseCSV(input)
    expect(parsed.delimiter).toBe(',')
    expect(parsed.headers).toEqual(['Date', 'Odometer', 'Description'])
    expect(parsed.rows).toEqual([
      ['2024-05-01', '120000', 'Oil change'],
      ['2024-06-01', '125000', 'Air filter'],
    ])
  })

  it('handles quoted fields with commas, escaped quotes, and embedded newlines', () => {
    const input = [
      'Date,Description,Notes',
      '2024-05-01,"Oil, ""synthetic"" 5W-30","Line 1\nLine 2"',
      '2024-06-01,"Brake pads","OK"',
    ].join('\n')
    const parsed = parseCSV(input)
    expect(parsed.rows).toEqual([
      ['2024-05-01', 'Oil, "synthetic" 5W-30', 'Line 1\nLine 2'],
      ['2024-06-01', 'Brake pads', 'OK'],
    ])
  })

  it('auto-detects semicolon delimiter and supports explicit override', () => {
    const input = 'Datum;Beschreibung;Kosten\r\n15.05.2024;"Öl; Filter";45,50\r\n'
    const parsed = parseCSV(input)
    expect(parsed.delimiter).toBe(';')
    expect(parsed.headers).toEqual(['Datum', 'Beschreibung', 'Kosten'])
    expect(parsed.rows).toEqual([['15.05.2024', 'Öl; Filter', '45,50']])

    const forced = parseCSV('a;b\n1;2', ',')
    expect(forced.delimiter).toBe(',')
    expect(forced.headers).toEqual(['a;b'])
  })

  it('reverses spreadsheet formula neutralization prefixes', () => {
    const input = [
      'A,B,C,D,E,F,G',
      `'=SUM(A1),'+123,'-note,'@mention,'\ttab,"'\rcr",'normal`,
    ].join('\n')
    const parsed = parseCSV(input)
    expect(parsed.rows[0]).toEqual([
      '=SUM(A1)',
      '+123',
      '-note',
      '@mention',
      '\ttab',
      '\rcr',
      "'normal",
    ])
  })

  it('skips completely blank trailing lines and handles empty input', () => {
    expect(parseCSV('')).toEqual({ delimiter: ',', headers: [], rows: [] })
    expect(parseCSV('\uFEFF')).toEqual({ delimiter: ',', headers: [], rows: [] })

    const parsed = parseCSV('Date,Cost\n2024-01-01,10\n\n\r\n')
    expect(parsed.rows).toEqual([['2024-01-01', '10']])
  })

  it('handles standalone CR line endings', () => {
    const parsed = parseCSV('Date,Cost\r2024-01-01,10\r2024-02-01,20')
    expect(parsed.rows).toEqual([
      ['2024-01-01', '10'],
      ['2024-02-01', '20'],
    ])
  })
})
