// Wear over time from the condition report list (#186): tread depth per wheel,
// pad and disc thickness per axle, as plain SVG lines like the fuel economy
// and reading charts (no chart library, Constitution VI). Pads and discs get
// their own charts: their scales differ too much to share an axis.

import { useId, useLayoutEffect, useRef, useState, type KeyboardEvent, type PointerEvent, type RefObject } from 'react'
import { useTranslation } from 'react-i18next'
import { useSession } from '../../app/session'
import { useFormat } from '../../lib/useFormat'
import { LENGTH, fromMetric } from '../../lib/units'
import type { ConditionReportSummary } from '../../lib/types'
import { Card } from '../../components/ui'
import { PALETTE } from '../reports/ReadingChart'
import { dayNumber } from '../reports/readingSeries'
import { groupKind, measurementGroups, wearSeries, type MeasurementGroup } from './measurements'

interface LinePoint {
  date: string
  /** In the display unit. */
  value: number
  /** With its unit, e.g. "6.5 mm". */
  text: string
}

interface LineSeries {
  key: string
  label: string
  colorIndex: number
  /** Oldest first. */
  points: LinePoint[]
}

const HEIGHT = 200
const DEFAULT_WIDTH = 640
const M = { top: 20, right: 16, bottom: 28, left: 48 }

const color = (index: number) => PALETTE[index % PALETTE.length] ?? PALETTE[0]

/** Ticks covering lo..hi in steps of 1, 2 or 5 times a power of ten. */
function niceTicks(lo: number, hi: number): { ticks: number[]; decimals: number } {
  const span = hi - lo > 0 ? hi - lo : Math.max(1, Math.abs(hi))
  const raw = span / 4
  const mag = 10 ** Math.floor(Math.log10(raw))
  const step = [1, 2, 5, 10].map((m) => m * mag).find((s) => s >= raw) ?? 10 * mag
  const start = Math.max(0, Math.floor(lo / step) * step)
  const end = Math.ceil(hi / step) * step
  const n = Math.max(1, Math.round((end - start) / step))
  return {
    ticks: Array.from({ length: n + 1 }, (_, i) => start + i * step),
    decimals: Number.isInteger(step) ? 0 : Math.max(0, -Math.floor(Math.log10(step))),
  }
}

/** Width of the element, following resizes; a default where ResizeObserver is missing (jsdom). */
function useWidth(ref: RefObject<HTMLDivElement | null>): number {
  const [width, setWidth] = useState(DEFAULT_WIDTH)
  useLayoutEffect(() => {
    const el = ref.current
    if (!el || typeof ResizeObserver === 'undefined') return
    const ro = new ResizeObserver((entries) => {
      const w = entries[0]?.contentRect.width
      if (w) setWidth(Math.max(240, Math.floor(w)))
    })
    ro.observe(el)
    return () => { ro.disconnect() }
  }, [ref])
  return width
}

/** Lines over report dates; the tooltip and keyboard step through the dates. */
function LineChart({ label, unitLabel, series }: { label: string; unitLabel: string; series: LineSeries[] }) {
  const { t } = useTranslation('condition')
  const fmt = useFormat()
  const ref = useRef<HTMLDivElement>(null)
  const width = useWidth(ref)
  const hintId = useId()
  const [active, setActive] = useState<number | null>(null)
  const [fromKeyboard, setFromKeyboard] = useState(false)

  const dates = [...new Set(series.flatMap((s) => s.points.map((p) => p.date)))].sort()
  const days = dates.map(dayNumber)
  const d0 = days[0] ?? 0
  const d1 = days[days.length - 1] ?? 0
  const plotW = width - M.left - M.right
  const plotH = HEIGHT - M.top - M.bottom
  const x = (date: string) => {
    const day = dayNumber(date)
    return d1 === d0 ? M.left + plotW / 2 : M.left + ((day - d0) / (d1 - d0)) * plotW
  }
  const values = series.flatMap((s) => s.points.map((p) => p.value))
  const { ticks, decimals } = niceTicks(Math.min(...values), Math.max(...values))
  const lo = ticks[0] ?? 0
  const hi = ticks[ticks.length - 1] ?? 1
  const y = (v: number) => HEIGHT - M.bottom - ((v - lo) / (hi - lo || 1)) * plotH

  const current = active !== null && active < dates.length ? active : null
  const date = current === null ? undefined : dates[current]
  const entries = date === undefined ? [] : series.flatMap((s) => {
    const p = s.points.find((q) => q.date === date)
    return p ? [{ s, p, line: t('wear.seriesValue', { series: s.label, value: p.text }) }] : []
  })
  const tipY = entries.length > 0 ? Math.min(...entries.map((e) => y(e.p.value))) : M.top
  const first = dates[0]
  const last = dates[dates.length - 1]
  const xLabels = first !== undefined && last !== undefined
    ? [{ x: x(first), date: first, anchor: 'start' as const }, ...(last !== first ? [{ x: x(last), date: last, anchor: 'end' as const }] : [])]
    : []

  const onKeyDown = (e: KeyboardEvent<HTMLDivElement>) => {
    const end = dates.length - 1
    let next: number | null
    switch (e.key) {
      case 'ArrowRight':
        next = current === null ? 0 : Math.min(end, current + 1)
        break
      case 'ArrowLeft':
        next = current === null ? end : Math.max(0, current - 1)
        break
      case 'Home':
        next = 0
        break
      case 'End':
        next = end
        break
      case 'Escape':
        next = null
        break
      default:
        return
    }
    e.preventDefault()
    setActive(next)
    setFromKeyboard(true)
  }
  const onPointer = (e: PointerEvent<HTMLDivElement>) => {
    const mx = e.clientX - e.currentTarget.getBoundingClientRect().left
    let best = 0
    dates.forEach((d, i) => { if (Math.abs(x(d) - mx) < Math.abs(x(dates[best] ?? d) - mx)) best = i })
    setActive(best)
    setFromKeyboard(false)
  }

  return (
    <div className="space-y-2">
      <div ref={ref} className="relative">
        <div
          role="group"
          aria-label={label}
          aria-describedby={hintId}
          tabIndex={0}
          className="focus-ring rounded"
          onKeyDown={onKeyDown}
          onPointerMove={onPointer}
          onPointerDown={onPointer}
          onPointerLeave={() => { if (!fromKeyboard) setActive(null) }}
        >
          <svg width={width} height={HEIGHT} viewBox={`0 0 ${width} ${HEIGHT}`} aria-hidden="true" focusable="false" className="block select-none">
            <text x={M.left - 8} y={M.top - 8} textAnchor="end" className="fill-zinc-400 text-[11px]">{unitLabel}</text>
            {ticks.map((v) => (
              <g key={v}>
                <line x1={M.left} x2={width - M.right} y1={y(v)} y2={y(v)} className="stroke-zinc-800" />
                <text x={M.left - 8} y={y(v)} dy="0.32em" textAnchor="end" className="fill-zinc-400 text-[11px] tabular-nums">
                  {fmt.number(v, { maxDecimals: decimals })}
                </text>
              </g>
            ))}
            <line x1={M.left} x2={width - M.right} y1={HEIGHT - M.bottom} y2={HEIGHT - M.bottom} className="stroke-zinc-600" />
            {xLabels.map((l) => (
              <text key={l.anchor} x={l.x} y={HEIGHT - M.bottom + 16} textAnchor={l.anchor} className="fill-zinc-400 text-[11px]">{fmt.date(l.date)}</text>
            ))}
            {date !== undefined && <line x1={x(date)} x2={x(date)} y1={M.top} y2={HEIGHT - M.bottom} className="stroke-zinc-600" strokeDasharray="2 3" />}
            {series.map((s) => {
              const c = color(s.colorIndex)
              return (
                <g key={s.key} data-series={s.label}>
                  <polyline points={s.points.map((p) => `${String(x(p.date))},${String(y(p.value))}`).join(' ')} fill="none" className={c.stroke} strokeWidth={2} strokeLinejoin="round" />
                  {s.points.map((p) => <circle key={p.date} cx={x(p.date)} cy={y(p.value)} r={3} className={c.fill} />)}
                </g>
              )
            })}
            {entries.map((e) => (
              <circle key={e.s.key} cx={x(e.p.date)} cy={y(e.p.value)} r={5} className={`${color(e.s.colorIndex).fill} stroke-zinc-50`} strokeWidth={2} />
            ))}
          </svg>
        </div>
        {date !== undefined && (
          <div
            className="pointer-events-none absolute z-10 max-w-64 rounded-md border border-zinc-700 bg-zinc-950/95 px-2 py-1 text-xs text-zinc-200 shadow-lg"
            style={{
              left: x(date),
              top: tipY,
              transform: `translate(${x(date) > width / 2 ? 'calc(-100% - 10px)' : '10px'}, ${tipY > HEIGHT / 2 ? 'calc(-100% - 10px)' : '10px'})`,
            }}
          >
            <div className="font-medium text-zinc-100">{fmt.date(date)}</div>
            {entries.map((e) => <div key={e.s.key} className="tabular-nums">{e.line}</div>)}
          </div>
        )}
        <p id={hintId} className="sr-only">{t('wear.keyboardHint')}</p>
        <p aria-live="polite" className="sr-only">
          {fromKeyboard && date !== undefined ? t('wear.announce', { date: fmt.date(date), values: entries.map((e) => e.line).join(', ') }) : ''}
        </p>
      </div>
      <ul aria-label={t('wear.legend', { chart: label })} className="flex flex-wrap gap-x-4 gap-y-1 text-sm">
        {series.map((s) => (
          <li key={s.key} className="flex items-center gap-2">
            <span className={`h-2.5 w-2.5 rounded-sm ${color(s.colorIndex).bg}`} />
            <span className="text-zinc-300">{s.label}</span>
          </li>
        ))}
      </ul>
    </div>
  )
}

/** The Wear card on the Condition tab: one chart per measurement group with at least one series of two points. */
export function WearChart({ reports }: { reports: Pick<ConditionReportSummary, 'id' | 'report_date' | 'measurements'>[] }) {
  const { t } = useTranslation('condition')
  const { user } = useSession()
  const fmt = useFormat()
  const charts = measurementGroups.flatMap((group: MeasurementGroup) => {
    const series = wearSeries(reports, group)
    if (series.length === 0) return []
    const kind = groupKind[group]
    const spec = LENGTH[kind][user.length_unit]
    return [{
      group,
      unitLabel: t(`common:units.${spec.label}`),
      series: series.map((s, i): LineSeries => ({
        key: s.key,
        label: t(`measurements.positions.${s.position}`),
        colorIndex: i,
        points: s.points.map((p) => ({ date: p.date, value: fromMetric(p.value, spec), text: fmt.lengthRange(p.value, null, kind) })),
      })),
    }]
  })

  return (
    <Card title={t('wear.title')}>
      {charts.length === 0 ? (
        <p className="text-sm text-zinc-400">{t('wear.needMore')}</p>
      ) : (
        <div className="space-y-6">
          {charts.map((c) => {
            const name = t(`measurements.groups.${c.group}`)
            return (
              <section key={c.group} aria-label={name} className="space-y-2">
                <h3 className="text-xs uppercase tracking-wide text-zinc-400">{name}</h3>
                <LineChart label={t('wear.chartLabel', { measurement: name })} unitLabel={c.unitLabel} series={c.series} />
              </section>
            )
          })}
        </div>
      )}
    </Card>
  )
}
