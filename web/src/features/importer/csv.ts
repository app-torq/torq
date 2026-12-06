// Dependency-free RFC 4180 CSV parser with delimiter auto-detection and formula unquoting.

export type CsvDelimiter = ',' | ';'

export interface ParsedCsv {
  delimiter: CsvDelimiter
  headers: string[]
  rows: string[][]
}

function stripBom(text: string): string {
  return text.startsWith('\uFEFF') ? text.slice(1) : text
}

/**
 * Reverses spreadsheet formula neutralization (`'=`, `'+`, `'-`, `'@`, `'\t`, `'\r`)
 * produced by torq exports and spreadsheets.
 */
function unneutralizeFormula(value: string): string {
  if (value.length >= 2 && value[0] === "'" && '=+-@\t\r'.includes(value[1] ?? '')) {
    return value.slice(1)
  }
  return value
}

/**
 * Inspects the first line outside quotes and chooses `;` when there are more
 * semicolons than commas, otherwise `,`.
 */
export function detectDelimiter(text: string): CsvDelimiter {
  const clean = stripBom(text)
  let commas = 0
  let semicolons = 0
  let inQuotes = false

  for (let i = 0; i < clean.length; i++) {
    const ch = clean[i]
    if (inQuotes) {
      if (ch === '"') {
        if (clean[i + 1] === '"') {
          i++
        } else {
          inQuotes = false
        }
      }
      continue
    }
    if (ch === '"') {
      inQuotes = true
    } else if (ch === ',') {
      commas++
    } else if (ch === ';') {
      semicolons++
    } else if (ch === '\r' || ch === '\n') {
      break
    }
  }

  return semicolons > commas ? ';' : ','
}

/** Parses RFC 4180 CSV text into headers and data rows. */
export function parseCSV(text: string, delimiter?: CsvDelimiter): ParsedCsv {
  const clean = stripBom(text)
  const resolvedDelimiter = delimiter ?? detectDelimiter(clean)
  if (clean.length === 0) {
    return { delimiter: resolvedDelimiter, headers: [], rows: [] }
  }

  const records: string[][] = []
  let row: string[] = []
  let field = ''
  let inQuotes = false
  let atFieldStart = true

  for (let i = 0; i < clean.length; i++) {
    const ch = clean[i] ?? ''
    if (inQuotes) {
      if (ch === '"') {
        if (clean[i + 1] === '"') {
          field += '"'
          i++
        } else {
          inQuotes = false
        }
      } else {
        field += ch
      }
      continue
    }

    if (atFieldStart && ch === '"') {
      inQuotes = true
      atFieldStart = false
    } else if (ch === resolvedDelimiter) {
      row.push(unneutralizeFormula(field))
      field = ''
      atFieldStart = true
    } else if (ch === '\r' || ch === '\n') {
      if (ch === '\r' && clean[i + 1] === '\n') {
        i++
      }
      row.push(unneutralizeFormula(field))
      records.push(row)
      row = []
      field = ''
      atFieldStart = true
    } else {
      field += ch
      atFieldStart = false
    }
  }

  if (!atFieldStart || row.length > 0 || field.length > 0) {
    row.push(unneutralizeFormula(field))
    records.push(row)
  }

  while (records.length > 0 && records[records.length - 1]?.every((cell) => cell === '')) {
    records.pop()
  }

  if (records.length === 0) {
    return { delimiter: resolvedDelimiter, headers: [], rows: [] }
  }

  const [headers = [], ...rows] = records
  return { delimiter: resolvedDelimiter, headers, rows }
}
