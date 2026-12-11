// Plain SVG charts for the Reports page (#167): readings since the start of the
// period as lines, or the amount per day, week, month or year as grouped bars. No
// chart library (Constitution VI). Values arrive in their stored unit (km or
// hours); `ValueFormat` converts them for display.

import { useCallback, useId, useLayoutEffect, useMemo, useRef, useState, type KeyboardEvent, type PointerEvent, type ReactNode, type RefObject } from 'react'
import { useTranslation } from 'react-i18next'
import { useFormat } from '../../lib/useFormat'
import { bucketValues, buckets, dayNumber, ratePer, trend, weekStart, type Granularity, type SeriesPoint } from './readingSeries'

/** Series colours; full class names so Tailwind generates them. */
export const PALETTE = [
  { stroke: 'stroke-sky-400', fill: 'fill-sky-400', bg: 'bg-sky-400' },
  { stroke: 'stroke-emerald-400', fill: 'fill-emerald-400', bg: 'bg-emerald-400' },
  { stroke: 'stroke-amber-400', fill: 'fill-amber-400', bg: 'bg-amber-400' },
  { stroke: 'stroke-violet-400', fill: 'fill-violet-400', bg: 'bg-violet-400' },
  { stroke: 'stroke-rose-400', fill: 'fill-rose-400', bg: 'bg-rose-400' },
  { stroke: 'stroke-teal-400', fill: 'fill-teal-400', bg: 'bg-teal-400' },
  { stroke: 'stroke-orange-400', fill: 'fill-orange-400', bg: 'bg-orange-400' },
  { stroke: 'stroke-lime-400', fill: 'fill-lime-400', bg: 'bg-lime-400' },
] as const

const color = (index: number) => PALETTE[index % PALETTE.length] ?? PALETTE[0]

export type ChartView = 'cumulative' | 'period'

/** One line or bar series; `colorIndex` keeps a vehicle's colour across charts. */
export interface ChartSeries {
  key: string
  label: string
  colorIndex: number
  points: SeriesPoint[]
}

/** How a chart shows its stored values (km or hours). */
export interface ValueFormat {
  /** Stored value in the display unit, for the y scale. */
  toDisplay: (v: number) => number
  /** Stored value with its display unit, e.g. "1,234 mi". */
  text: (v: number) => string
  /** Unit label for the y axis. */
  unitLabel: string
}

interface Props {
  /** Accessible name of the chart. */
  label: string
  series: ChartSeries[]
  span: { from: string; to: string }
  granularity: Granularity
  view: ChartView
  showTrend: boolean
  format: ValueFormat
}

const HEIGHT = 260
const DEFAULT_WIDTH = 640
const M = { top: 20, right: 12, bottom: 28, left: 56 }
/** Rough label widths per granularity, for thinning the x labels. */
const LABEL_WIDTH: Record<Granularity, number> = { day: 80, week: 80, month: 72, year: 44 }

/** A line chart (cumulative) or grouped bars (per period) with its legend. */
export function ReadingChart({ label, series, span, granularity, view, showTrend, format }: Props) {
  const { t } = useTranslation('reports')
  const ref = useRef<HTMLDivElement>(null)
  const width = useWidth(ref)
  const rate = (perDay: number) => t(`charts.rate.${granularity}`, { value: format.text(ratePer(perDay, granularity)) })
  return (
    <div className="space-y-3">
      <div ref={ref} className="relative">
        {view === 'cumulative' ? (
          <CumulativePlot label={label} width={width} series={series} span={span} granularity={granularity} showTrend={showTrend} format={format} />
        ) : (
          <PeriodPlot label={label} width={width} series={series} span={span} granularity={granularity} format={format} />
        )}
      </div>
      <ul aria-label={t('charts.legend')} className="flex flex-wrap gap-x-4 gap-y-1 text-sm">
        {series.map((s) => {
          const tr = showTrend && view === 'cumulative' ? trend(s.points) : null
          return (
            <li key={s.key} className="flex items-center gap-2">
              <span className={`h-2.5 w-2.5 rounded-sm ${color(s.colorIndex).bg}`} />
              <span className="text-zinc-300">{s.label}</span>
              {tr && <span className="tabular-nums text-zinc-400">{rate(tr.perDay)}</span>}
            </li>
          )
        })}
      </ul>
    </div>
  )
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

/** Labels for a date at a granularity: the date (days and weeks), month and year, or the year (locale-aware). */
function useDateLabel(): (date: string, g: Granularity) => string {
  const { i18n } = useTranslation()
  const fmt = useFormat()
  const formats = useMemo(() => ({
    month: new Intl.DateTimeFormat(i18n.language, { month: 'short', year: 'numeric', timeZone: 'UTC' }),
    year: new Intl.DateTimeFormat(i18n.language, { year: 'numeric', timeZone: 'UTC' }),
  }), [i18n.language])
  return useCallback((date: string, g: Granularity) => {
    if (g === 'day' || g === 'week') return fmt.date(date)
    return formats[g].format(new Date(dayNumber(date) * 86_400_000))
  }, [fmt, formats])
}

/** Whether a date is the first day of a calendar bucket, not a clipped start. */
function isBucketStart(date: string, g: Granularity): boolean {
  if (g === 'day') return true
  if (g === 'week') return weekStart(dayNumber(date)) === dayNumber(date)
  return g === 'month' ? date.endsWith('-01') : date.endsWith('-01-01')
}

/** Ticks from 0 to at least max in steps of 1, 2 or 5 times a power of ten. */
function niceTicks(max: number): { ticks: number[]; decimals: number } {
  if (!(max > 0)) return { ticks: [0, 1], decimals: 0 }
  const raw = max / 4
  const mag = 10 ** Math.floor(Math.log10(raw))
  const step = [1, 2, 5, 10].map((m) => m * mag).find((s) => s >= raw) ?? 10 * mag
  const n = Math.max(1, Math.ceil(max / step - 1e-9))
  return { ticks: Array.from({ length: n + 1 }, (_, i) => i * step), decimals: Number.isInteger(step) ? 0 : Math.max(0, -Math.floor(Math.log10(step))) }
}

/** Every k-th index so that labels of the given width fit. */
function thin(count: number, plotWidth: number, labelWidth: number): number {
  return Math.max(1, Math.ceil(count / Math.max(1, Math.floor(plotWidth / labelWidth))))
}

interface Tip {
  x: number
  y: number
  lines: string[]
}

/** The focusable chart frame: axes, tooltip and the live region. */
function Frame(props: {
  label: string
  hint: string
  width: number
  yTicks: number[]
  yDecimals: number
  yScale: (v: number) => number
  unitLabel: string
  xLabels: { x: number; label: string; tick: boolean }[]
  tip: Tip | null
  live: string
  onKeyDown: (e: KeyboardEvent<HTMLDivElement>) => void
  onPointer: (x: number, y: number) => void
  onLeave: () => void
  children: ReactNode
}) {
  const fmt = useFormat()
  const hintId = useId()
  const { width, tip } = props
  const move = (e: PointerEvent<HTMLDivElement>) => {
    const rect = e.currentTarget.getBoundingClientRect()
    props.onPointer(e.clientX - rect.left, e.clientY - rect.top)
  }
  return (
    <>
      <div
        role="group"
        aria-label={props.label}
        aria-describedby={hintId}
        tabIndex={0}
        className="focus-ring rounded"
        onKeyDown={props.onKeyDown}
        onPointerMove={move}
        onPointerDown={move}
        onPointerLeave={props.onLeave}
      >
        <svg width={width} height={HEIGHT} viewBox={`0 0 ${width} ${HEIGHT}`} aria-hidden="true" focusable="false" className="block select-none">
          <text x={M.left - 8} y={M.top - 8} textAnchor="end" className="fill-zinc-400 text-[11px]">{props.unitLabel}</text>
          {props.yTicks.map((v) => (
            <g key={v}>
              <line x1={M.left} x2={width - M.right} y1={props.yScale(v)} y2={props.yScale(v)} className="stroke-zinc-800" />
              <text x={M.left - 8} y={props.yScale(v)} dy="0.32em" textAnchor="end" className="fill-zinc-400 text-[11px] tabular-nums">
                {fmt.number(v, { maxDecimals: props.yDecimals })}
              </text>
            </g>
          ))}
          <line x1={M.left} x2={width - M.right} y1={HEIGHT - M.bottom} y2={HEIGHT - M.bottom} className="stroke-zinc-600" />
          {props.xLabels.map((l) => (
            <g key={`${l.x}-${l.label}`}>
              {l.tick && <line x1={l.x} x2={l.x} y1={HEIGHT - M.bottom} y2={HEIGHT - M.bottom + 4} className="stroke-zinc-600" />}
              <text
                x={l.x}
                y={HEIGHT - M.bottom + 16}
                textAnchor={l.x < M.left + 24 ? 'start' : l.x > width - M.right - 24 ? 'end' : 'middle'}
                className="fill-zinc-400 text-[11px]"
              >
                {l.label}
              </text>
            </g>
          ))}
          {props.children}
        </svg>
      </div>
      {tip && (
        <div
          className="pointer-events-none absolute z-10 max-w-64 rounded-md border border-zinc-700 bg-zinc-950/95 px-2 py-1 text-xs text-zinc-200 shadow-lg"
          style={{
            left: tip.x,
            top: tip.y,
            transform: `translate(${tip.x > width / 2 ? 'calc(-100% - 10px)' : '10px'}, ${tip.y > HEIGHT / 2 ? 'calc(-100% - 10px)' : '10px'})`,
          }}
        >
          {tip.lines.map((line, i) => <div key={i} className={i === 0 ? 'font-medium text-zinc-100' : 'tabular-nums'}>{line}</div>)}
        </div>
      )}
      <p id={hintId} className="sr-only">{props.hint}</p>
      <p aria-live="polite" className="sr-only">{props.live}</p>
    </>
  )
}

function CumulativePlot({ label, width, series, span, granularity, showTrend, format }: Omit<Props, 'view'> & { width: number }) {
  const { t } = useTranslation('reports')
  const fmt = useFormat()
  const dateLabel = useDateLabel()
  const [active, setActive] = useState<{ s: number; p: number } | null>(null)
  const [fromKeyboard, setFromKeyboard] = useState(false)

  const d0 = dayNumber(span.from)
  const d1 = dayNumber(span.to) + 1
  const plotW = width - M.left - M.right
  const x = (day: number) => M.left + ((day - d0) / (d1 - d0)) * plotW
  const max = Math.max(0, ...series.flatMap((s) => s.points.map((p) => format.toDisplay(p.sinceStart))))
  const { ticks, decimals } = niceTicks(max)
  const top = ticks[ticks.length - 1] ?? 1
  const y = (v: number) => {
    const plotH = HEIGHT - M.top - M.bottom
    return Math.min(HEIGHT - M.bottom, Math.max(M.top, HEIGHT - M.bottom - (v / top) * plotH))
  }
  const px = (p: SeriesPoint) => x(p.dayNumber + 0.5)
  const py = (p: SeriesPoint) => y(format.toDisplay(p.sinceStart))

  // Axis ticks at the starts of days, weeks (Mondays), months or years inside the period.
  const starts = buckets(span.from, span.to, granularity)
    .map((b) => b.start)
    .filter((d, i) => i > 0 || isBucketStart(d, granularity))
  const every = thin(starts.length, plotW, LABEL_WIDTH[granularity])
  const xLabels = starts.filter((_, i) => i % every === 0).map((d) => ({ x: x(dayNumber(d)), label: dateLabel(d, granularity), tick: true }))

  const current = active && series[active.s]?.points[active.p] ? active : null
  const s = current ? series[current.s] : undefined
  const point = current ? s?.points[current.p] : undefined
  const tip = s && point ? {
    x: px(point),
    y: py(point),
    lines: [s.label, fmt.date(point.date), format.text(point.value), t('charts.sinceStart', { value: format.text(point.sinceStart) })],
  } : null
  const live = fromKeyboard && s && point
    ? t('charts.announcePoint', { series: s.label, date: fmt.date(point.date), value: format.text(point.value), since: format.text(point.sinceStart) })
    : ''

  const onKeyDown = (e: KeyboardEvent<HTMLDivElement>) => {
    const cur = current ?? { s: 0, p: -1 }
    const len = (si: number) => series[si]?.points.length ?? 0
    let next: { s: number; p: number } | null
    switch (e.key) {
      case 'ArrowRight':
        next = { s: cur.s, p: Math.min(len(cur.s) - 1, cur.p + 1) }
        break
      case 'ArrowLeft':
        next = { s: cur.s, p: current ? Math.max(0, cur.p - 1) : len(cur.s) - 1 }
        break
      case 'Home':
        next = { s: cur.s, p: 0 }
        break
      case 'End':
        next = { s: cur.s, p: len(cur.s) - 1 }
        break
      case 'ArrowUp':
      case 'ArrowDown': {
        const n = series.length
        const si = (cur.s + (e.key === 'ArrowDown' ? 1 : -1) + n) % n
        const day = current ? series[cur.s]?.points[cur.p]?.dayNumber : undefined
        next = { s: si, p: day === undefined ? 0 : nearestIndex(series[si]?.points ?? [], day) }
        break
      }
      case 'Escape':
        next = null
        break
      default:
        return
    }
    e.preventDefault()
    setActive(next && next.p >= 0 ? next : null)
    setFromKeyboard(true)
  }

  const onPointer = (mx: number, my: number) => {
    let best: { s: number; p: number } | null = null
    let bestDist = Infinity
    series.forEach((ser, si) => {
      ser.points.forEach((p, pi) => {
        const d = (px(p) - mx) ** 2 + (py(p) - my) ** 2
        if (d < bestDist) {
          bestDist = d
          best = { s: si, p: pi }
        }
      })
    })
    setActive(best)
    setFromKeyboard(false)
  }

  return (
    <Frame
      label={label}
      hint={t('charts.keyboardHint')}
      width={width}
      yTicks={ticks}
      yDecimals={decimals}
      yScale={y}
      unitLabel={format.unitLabel}
      xLabels={xLabels}
      tip={tip}
      live={live}
      onKeyDown={onKeyDown}
      onPointer={onPointer}
      onLeave={() => { if (!fromKeyboard) setActive(null) }}
    >
      {point && <line x1={px(point)} x2={px(point)} y1={M.top} y2={HEIGHT - M.bottom} className="stroke-zinc-600" strokeDasharray="2 3" />}
      {series.map((ser) => {
        const c = color(ser.colorIndex)
        const first = ser.points[0]
        const last = ser.points[ser.points.length - 1]
        return (
          <g key={ser.key} data-series={ser.label}>
            {showTrend && first && last && trend(ser.points) && (
              <line x1={px(first)} y1={y(0)} x2={px(last)} y2={py(last)} className={c.stroke} strokeWidth={1.5} strokeDasharray="5 4" opacity={0.7} />
            )}
            <polyline points={ser.points.map((p) => `${px(p)},${py(p)}`).join(' ')} fill="none" className={c.stroke} strokeWidth={2} strokeLinejoin="round" />
            {ser.points.map((p) => <circle key={`${p.date}-${p.value}`} cx={px(p)} cy={py(p)} r={3} className={c.fill} />)}
          </g>
        )
      })}
      {point && s && <circle cx={px(point)} cy={py(point)} r={5.5} className={`${color(s.colorIndex).fill} stroke-zinc-50`} strokeWidth={2} />}
    </Frame>
  )
}

function nearestIndex(points: SeriesPoint[], day: number): number {
  let best = 0
  points.forEach((p, i) => {
    const b = points[best]
    if (b && Math.abs(p.dayNumber - day) < Math.abs(b.dayNumber - day)) best = i
  })
  return best
}

function PeriodPlot({ label, width, series, span, granularity, format }: Omit<Props, 'view' | 'showTrend'> & { width: number }) {
  const { t, i18n } = useTranslation('reports')
  const fmt = useFormat()
  const dateLabel = useDateLabel()
  const [active, setActive] = useState<number | null>(null)
  const [fromKeyboard, setFromKeyboard] = useState(false)

  const list = useMemo(() => buckets(span.from, span.to, granularity), [span.from, span.to, granularity])
  const values = useMemo(() => series.map((s) => bucketValues(s.points, list)), [series, list])
  const plotW = width - M.left - M.right
  const groupW = plotW / Math.max(1, list.length)
  const max = Math.max(0, ...values.flat().map((v) => (v === null ? 0 : format.toDisplay(v))))
  const { ticks, decimals } = niceTicks(max)
  const top = ticks[ticks.length - 1] ?? 1
  const y = (v: number) => {
    const plotH = HEIGHT - M.top - M.bottom
    return Math.min(HEIGHT - M.bottom, Math.max(M.top, HEIGHT - M.bottom - (v / top) * plotH))
  }
  const every = thin(list.length, plotW, LABEL_WIDTH[granularity])
  const xLabels = list.flatMap((b, i) => (i % every === 0 ? [{ x: M.left + (i + 0.5) * groupW, label: dateLabel(b.start, granularity), tick: false }] : []))

  const pad = groupW >= 6 ? groupW * 0.15 : 0
  const barW = (groupW - 2 * pad) / Math.max(1, series.length)

  const current = active !== null && active < list.length ? active : null
  const bucket = current === null ? undefined : list[current]
  const entries = current === null ? [] : series.flatMap((s, si) => {
    const v = values[si]?.[current]
    return v === null || v === undefined ? [] : [t('charts.seriesValue', { series: s.label, value: format.text(v) })]
  })
  const bucketText = !bucket ? '' : granularity === 'week' ? t('charts.weekOf', { date: fmt.date(bucket.start) }) : dateLabel(bucket.start, granularity)
  const tip = bucket && current !== null ? {
    x: M.left + (current + 0.5) * groupW,
    y: M.top,
    lines: [bucketText, ...(entries.length > 0 ? entries : [t('charts.noData')])],
  } : null
  const live = fromKeyboard && bucket
    ? t('charts.announceBucket', {
      bucket: bucketText,
      values: entries.length > 0 ? new Intl.ListFormat(i18n.language, { style: 'short', type: 'unit' }).format(entries) : t('charts.noData'),
    })
    : ''

  const onKeyDown = (e: KeyboardEvent<HTMLDivElement>) => {
    const last = list.length - 1
    let next: number | null
    switch (e.key) {
      case 'ArrowRight':
        next = current === null ? 0 : Math.min(last, current + 1)
        break
      case 'ArrowLeft':
        next = current === null ? last : Math.max(0, current - 1)
        break
      case 'Home':
        next = 0
        break
      case 'End':
        next = last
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

  return (
    <Frame
      label={label}
      hint={t('charts.keyboardHintPeriod')}
      width={width}
      yTicks={ticks}
      yDecimals={decimals}
      yScale={y}
      unitLabel={format.unitLabel}
      xLabels={xLabels}
      tip={tip}
      live={live}
      onKeyDown={onKeyDown}
      onPointer={(mx) => {
        setActive(Math.min(list.length - 1, Math.max(0, Math.floor((mx - M.left) / groupW))))
        setFromKeyboard(false)
      }}
      onLeave={() => { if (!fromKeyboard) setActive(null) }}
    >
      {current !== null && <rect x={M.left + current * groupW} y={M.top} width={groupW} height={HEIGHT - M.top - M.bottom} className="fill-zinc-800/60" />}
      {series.map((s, si) => (
        <g key={s.key} data-series={s.label} className={color(s.colorIndex).fill}>
          {values[si]?.map((v, i) => {
            if (v === null) return null
            const h = HEIGHT - M.bottom - y(Math.max(0, format.toDisplay(v)))
            return (
              <rect
                key={list[i]?.key ?? i}
                data-bar=""
                x={M.left + i * groupW + pad + si * barW}
                y={HEIGHT - M.bottom - h}
                width={Math.max(0.5, barW > 3 ? barW - 1 : barW)}
                height={h}
              />
            )
          })}
        </g>
      ))}
    </Frame>
  )
}
