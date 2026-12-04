import { describe, expect, it } from 'vitest'
import cases from '../../testdata/format-cases.json'
import { createFormatter, type FormatPrefs } from './format'
import type { DisplacementUnit, DistanceUnit, LengthKind, PowerUnit, QuantityUnit } from './units'

// The server formats the same values for history PDFs (internal/i18n/units.go);
// both sides check this fixture so they can't drift apart (#62).

interface Case {
  prefs: string
  fn: string
  args: (string | number | null)[]
  want: string
}
interface Fixture {
  _comment: string
  prefs: Record<string, FormatPrefs>
  cases: Case[]
}

const units = (u: string) =>
  ({ km: 'km', mi: 'mi', l: 'L', ml: 'mL', qt: 'qt', gal: 'gal', fl_oz: 'fl oz', nm: 'Nm', lbft: 'lb-ft', bar: 'bar', psi: 'psi', kpa: 'kPa', cc: 'cm³', ci: 'ci', kw: 'kW', ps: 'PS', hp: 'hp', h: 'h', mm: 'mm', in: 'in' })[u] ?? u
// ICU versions differ in which no-break space they use; the fixture has U+00A0.
const nbsp = (s: string) => s.replace(/\u202f/g, '\u00a0')

function run(prefs: FormatPrefs, c: Case): string {
  const f = createFormatter(prefs, units)
  const a = c.args
  switch (c.fn) {
    case 'money': return f.money(a[0] as number)
    case 'distance': return f.distance(a[0] as number, a[1] as DistanceUnit)
    case 'volume': return f.volume(a[0] as number)
    case 'quantity': return f.quantity(a[0] as number, a[1] as QuantityUnit)
    case 'torque': return f.torque(a[0] as number)
    case 'pressure': return f.pressure(a[0] as number)
    case 'pressureRange': return f.pressureRange(a[0] as number, a[1] as number | null)
    case 'displacement': return f.displacement(a[0] as number, a[1] as DisplacementUnit | null)
    case 'power': return f.power(a[0] as number, a[1] as PowerUnit | null)
    case 'hours': return f.hours(a[0] as number)
    case 'lengthRange': return f.lengthRange(a[0] as number, a[1] as number | null, a[2] as LengthKind)
    case 'date': return f.date(a[0] as string)
    case 'number': return f.number(a[0] as number, { decimals: a[1] as number, maxDecimals: a[2] as number })
  }
  throw new Error(`unknown fn ${c.fn}`)
}

const fixture = cases as Fixture

function prefsOf(c: Case): FormatPrefs {
  const p = fixture.prefs[c.prefs]
  if (!p) throw new Error(`unknown prefs ${c.prefs}`)
  return p
}

// The app has no Node types; the update mode reaches Node's fs at run time.
// UPDATE_FORMAT_CASES=1 npx vitest run src/lib/format.cases.test.ts (in web/)
// rewrites the expected values from this formatter.
interface NodeProcess { env: Record<string, string | undefined>; cwd: () => string }
const proc = (globalThis as { process?: NodeProcess }).process

describe('shared format cases', () => {
  if (proc?.env.UPDATE_FORMAT_CASES) {
    it('updates the fixture', async () => {
      for (const c of fixture.cases) c.want = nbsp(run(prefsOf(c), c))
      const fsName = 'node:fs'
      const fs = (await import(/* @vite-ignore */ fsName)) as { writeFileSync: (path: string, data: string) => void }
      fs.writeFileSync(`${proc.cwd()}/testdata/format-cases.json`, JSON.stringify(fixture, null, 1) + '\n')
    })
    return
  }
  it.each(fixture.cases.map((c) => [`${c.prefs} ${c.fn}(${JSON.stringify(c.args)})`, c] as const))('%s', (_, c) => {
    expect(nbsp(run(prefsOf(c), c))).toBe(c.want)
  })
})
