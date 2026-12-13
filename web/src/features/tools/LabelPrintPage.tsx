import { useState, type ReactNode } from 'react'
import { Link, useSearchParams } from 'react-router'
import { useTranslation } from 'react-i18next'
import { ArrowLeft, Printer } from 'lucide-react'
import { useErrorText } from '../../lib/errors'
import type { ToolStorage } from '../../lib/types'
import { Button } from '../../components/Button'
import { Checkbox, SelectField } from '../../components/Field'
import { QrCode } from '../../components/QrCode'
import { ErrorBanner, Loading } from '../../components/ui'
import { useToolStorage } from './hooks'
import { GonePanel, storageQrUrl, toolPaths, type StorageLevel } from './parts'

export type LabelSize = 'small' | 'medium' | 'large'
export type LabelPaper = 'a4' | 'letter'

const sizes: readonly LabelSize[] = ['small', 'medium', 'large']
const papers: readonly LabelPaper[] = ['a4', 'letter']
const SETTINGS_KEY = 'torq.toolLabels'

/** The label width of each size; the QR code fills it. */
export const labelWidth: Record<LabelSize, string> = {
  small: 'w-[2.5cm]',
  medium: 'w-[4cm]',
  large: 'w-[7cm]',
}

const depth: Record<StorageLevel, number> = { location: 0, unit: 1, compartment: 2 }
const indent = ['', 'ml-6', 'ml-12']

/** The printable width of each paper with 10 mm margins, for the preview. */
const paperWidth: Record<LabelPaper, string> = { a4: '190mm', letter: '195.9mm' }

interface Settings {
  size: LabelSize
  paper: LabelPaper
}

function readSettings(): Settings {
  const out: Settings = { size: 'medium', paper: 'a4' }
  try {
    const raw = JSON.parse(localStorage.getItem(SETTINGS_KEY) ?? '{}') as Partial<Record<keyof Settings, unknown>>
    if (sizes.includes(raw.size as LabelSize)) out.size = raw.size as LabelSize
    if (papers.includes(raw.paper as LabelPaper)) out.paper = raw.paper as LabelPaper
  } catch {
    // Unavailable or unreadable storage: the defaults apply.
  }
  return out
}

function storeSettings(s: Settings) {
  try {
    localStorage.setItem(SETTINGS_KEY, JSON.stringify(s))
  } catch {
    // Storage may be unavailable; the choice then lasts for this page only.
  }
}

/** One label: a storage level, its name and the names of the levels above it. */
export interface StorageLabel {
  key: string
  level: StorageLevel
  id: number
  name: string
  place: string[]
}

/** The level and id the page prints, from ?location=, ?unit= or ?compartment=. */
function target(params: URLSearchParams): { level: StorageLevel; id: number } | null {
  for (const level of ['compartment', 'unit', 'location'] as const) {
    const v = params.get(level)
    if (v !== null) {
      const id = Number(v)
      return Number.isInteger(id) && id > 0 ? { level, id } : null
    }
  }
  return null
}

/**
 * The labels for a storage level from the storage tree: the level itself,
 * and unless one is set every level below it (a unit's compartments; a
 * location's units and their compartments). Null when the level is gone.
 */
export function storageLabels(storage: ToolStorage, level: StorageLevel, id: number, one: boolean): StorageLabel[] | null {
  for (const loc of storage.locations) {
    const locLabel: StorageLabel = { key: `location-${String(loc.id)}`, level: 'location', id: loc.id, name: loc.name, place: [] }
    const unitLabels = loc.units.map((u) => {
      const unitLabel: StorageLabel = { key: `unit-${String(u.id)}`, level: 'unit', id: u.id, name: u.name, place: [loc.name] }
      const compLabels = u.compartments.map((c): StorageLabel => ({
        key: `compartment-${String(c.id)}`, level: 'compartment', id: c.id, name: c.name, place: [loc.name, u.name],
      }))
      return { unit: unitLabel, compartments: compLabels }
    })
    if (level === 'location' && loc.id === id) {
      return one ? [locLabel] : [locLabel, ...unitLabels.flatMap((u) => [u.unit, ...u.compartments])]
    }
    for (const u of unitLabels) {
      if (level === 'unit' && u.unit.id === id) return one ? [u.unit] : [u.unit, ...u.compartments]
      const c = level === 'compartment' ? u.compartments.find((x) => x.id === id) : undefined
      if (c) return [c]
    }
  }
  return null
}

/**
 * Printable QR labels for tool storage (#185), rendered outside the app
 * layout like the vehicle label: one label, or a sheet with a location's or
 * unit's labels and every level below. The browser's print dialog prints it
 * or saves it as PDF.
 */
export function LabelPrintPage() {
  const { t } = useTranslation('tools')
  const errorText = useErrorText()
  const [params] = useSearchParams()
  const want = target(params)
  const one = params.get('mode') === 'one'
  const storage = useToolStorage()
  const [settings, setSettings] = useState(readSettings)
  const [left, setLeft] = useState<ReadonlySet<string>>(() => new Set())

  const update = (s: Partial<Settings>) => {
    const next = { ...settings, ...s }
    setSettings(next)
    storeSettings(next)
  }

  const shell = (children: ReactNode) => <div className="mx-auto max-w-5xl px-4 py-6 print:max-w-none print:p-0">{children}</div>

  if (!want) return shell(<GonePanel />)
  if (storage.isPending) return shell(<Loading />)
  if (storage.isError) return shell(<ErrorBanner message={errorText(storage.error)} onRetry={() => void storage.refetch()} />)
  const labels = storageLabels(storage.data, want.level, want.id, one)
  if (!labels) return shell(<GonePanel />)
  const sheet = !one && want.level !== 'compartment'
  const shown = labels.filter((l) => !left.has(l.key))
  const { size, paper } = settings

  return shell(
    <>
      <style>{`@page { size: ${paper === 'letter' ? 'letter' : 'A4'}; margin: 10mm }`}</style>
      <div className="mb-6 space-y-4 rounded-lg border border-zinc-800 bg-zinc-900 p-3 print:hidden">
        <div className="flex flex-wrap items-center gap-3">
          <Link to={toolPaths[want.level](want.id)} className="focus-ring inline-flex items-center gap-1 text-sm text-sky-300 hover:underline">
            <ArrowLeft size={15} aria-hidden />
            {t('labels.back')}
          </Link>
          <h1 className="flex-1 text-base font-semibold text-zinc-100">{t(sheet ? 'labels.titleSheet' : 'labels.titleOne')}</h1>
          <Button variant="primary" disabled={shown.length === 0} onClick={() => { window.print() }}>
            <Printer size={15} aria-hidden />
            {t('labels.print')}
          </Button>
        </div>
        <div className="flex flex-wrap gap-3">
          <SelectField
            label={t('labels.size')}
            value={size}
            onChange={(v) => { update({ size: v as LabelSize }) }}
            options={sizes.map((s) => ({ value: s, label: t(`labels.sizes.${s}`) }))}
            className="w-48"
          />
          <SelectField
            label={t('labels.paper')}
            value={paper}
            onChange={(v) => { update({ paper: v as LabelPaper }) }}
            options={papers.map((p) => ({ value: p, label: t(`labels.papers.${p}`) }))}
            className="w-48"
          />
        </div>
        {sheet && (
          <fieldset className="space-y-1.5">
            <legend className="mb-1 text-sm text-zinc-300">{t('labels.include')}</legend>
            {labels.map((l) => (
              <div key={l.key} className={indent[depth[l.level] - depth[want.level]]}>
                <Checkbox
                  label={l.name}
                  checked={!left.has(l.key)}
                  onChange={(on) => {
                    setLeft((prev) => {
                      const next = new Set(prev)
                      if (on) next.delete(l.key)
                      else next.add(l.key)
                      return next
                    })
                  }}
                />
              </div>
            ))}
          </fieldset>
        )}
      </div>
      {shown.length === 0 ? (
        <p className="text-sm text-zinc-400 print:hidden">{t('labels.none')}</p>
      ) : (
        <div className="max-w-full overflow-x-auto print:overflow-visible">
          <ul
            aria-label={t('labels.sheet')}
            style={{ width: paperWidth[paper] }}
            className="flex max-w-full flex-wrap content-start bg-white p-2 text-black print:max-w-none print:p-0"
          >
            {shown.map((l) => <LabelCard key={l.key} label={l} size={size} />)}
          </ul>
        </div>
      )}
    </>,
  )
}

/** One label with dashed cut lines, never split across pages. */
function LabelCard({ label, size }: { label: StorageLabel; size: LabelSize }) {
  const { t } = useTranslation('tools')
  const pad = size === 'small' ? 'p-1' : size === 'medium' ? 'p-1.5' : 'p-2.5'
  return (
    <li
      aria-label={label.name}
      className={`${labelWidth[size]} ${pad} flex shrink-0 flex-col items-center gap-0.5 border border-dashed border-zinc-400 bg-white text-center text-black [break-inside:avoid]`}
    >
      <QrCode value={storageQrUrl(label.level, label.id)} label={t('labels.qr', { name: label.name })} className="w-full" />
      {size === 'small' && <span className="block w-full truncate text-[7px] leading-tight">{label.name}</span>}
      {size === 'medium' && <span className="block w-full text-[10px] font-semibold leading-tight [overflow-wrap:anywhere]">{label.name}</span>}
      {size === 'large' && (
        <>
          <span className="block w-full text-sm font-semibold leading-tight [overflow-wrap:anywhere]">{label.name}</span>
          {label.place.length > 0 && <span className="block w-full text-[10px] leading-tight [overflow-wrap:anywhere]">{label.place.join(' › ')}</span>}
        </>
      )}
    </li>
  )
}
