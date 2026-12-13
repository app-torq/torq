// Fuel economy per fill-up as a plain SVG line, drawn like the Reports charts
// (features/reports/ReadingChart.tsx): no chart library (Constitution VI).
// Values arrive already converted to the user's economy unit.

import { useId, useLayoutEffect, useRef, useState, type KeyboardEvent, type PointerEvent, type RefObject } from 'react'
import { useTranslation } from 'react-i18next'
import { useFormat } from '../../lib/useFormat'
import { dayNumber } from '../reports/readingSeries'

export interface EconomyPoint {
  /** fill_date, YYYY-MM-DD. */
  date: string
  /** Economy in the display unit. */
  value: number
  /** The value with its unit, e.g. "7.0 L/100 km". */
  text: string
}

interface Props {
  /** Oldest first. */
  points: EconomyPoint[]
  /** Unit label for the y axis. */
  unitLabel: string
}

const HEIGHT = 220
const DEFAULT_WIDTH = 640
const M = { top: 20, right: 16, bottom: 28, left: 48 }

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

/** A line of economy figures over time with a tooltip and keyboard stepping. */
export function EconomyChart({ points, unitLabel }: Props) {
  const { t } = useTranslation('fuel')
  const fmt = useFormat()
  const ref = useRef<HTMLDivElement>(null)
  const width = useWidth(ref)
  const hintId = useId()
  const [active, setActive] = useState<number | null>(null)
  const [fromKeyboard, setFromKeyboard] = useState(false)

  const days = points.map((p) => dayNumber(p.date))
  const d0 = Math.min(...days)
  const d1 = Math.max(...days)
  const plotW = width - M.left - M.right
  const plotH = HEIGHT - M.top - M.bottom
  const x = (day: number) => (d1 === d0 ? M.left + plotW / 2 : M.left + ((day - d0) / (d1 - d0)) * plotW)
  const values = points.map((p) => p.value)
  const { ticks, decimals } = niceTicks(Math.min(...values), Math.max(...values))
  const lo = ticks[0] ?? 0
  const hi = ticks[ticks.length - 1] ?? 1
  const y = (v: number) => HEIGHT - M.bottom - ((v - lo) / (hi - lo || 1)) * plotH
  const px = (i: number) => x(days[i] ?? d0)
  const py = (i: number) => y(points[i]?.value ?? lo)

  const current = active !== null && points[active] ? active : null
  const point = current === null ? undefined : points[current]
  const xLabels = points.length > 0
    ? [{ x: x(d0), date: points[0]?.date ?? '', anchor: 'start' as const }, { x: x(d1), date: points[points.length - 1]?.date ?? '', anchor: 'end' as const }]
    : []

  const onKeyDown = (e: KeyboardEvent<HTMLDivElement>) => {
    const last = points.length - 1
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
  const onPointer = (e: PointerEvent<HTMLDivElement>) => {
    const mx = e.clientX - e.currentTarget.getBoundingClientRect().left
    let best = 0
    points.forEach((_, i) => { if (Math.abs(px(i) - mx) < Math.abs(px(best) - mx)) best = i })
    setActive(best)
    setFromKeyboard(false)
  }

  return (
    <div ref={ref} className="relative">
      <div
        role="group"
        aria-label={t('chart.label')}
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
          {current !== null && <line x1={px(current)} x2={px(current)} y1={M.top} y2={HEIGHT - M.bottom} className="stroke-zinc-600" strokeDasharray="2 3" />}
          <polyline points={points.map((_, i) => `${px(i)},${py(i)}`).join(' ')} fill="none" className="stroke-sky-400" strokeWidth={2} strokeLinejoin="round" />
          {points.map((p, i) => <circle key={`${p.date}-${String(i)}`} cx={px(i)} cy={py(i)} r={3} className="fill-sky-400" />)}
          {current !== null && <circle cx={px(current)} cy={py(current)} r={5.5} className="fill-sky-400 stroke-zinc-50" strokeWidth={2} />}
        </svg>
      </div>
      {point && current !== null && (
        <div
          className="pointer-events-none absolute z-10 max-w-64 rounded-md border border-zinc-700 bg-zinc-950/95 px-2 py-1 text-xs text-zinc-200 shadow-lg"
          style={{
            left: px(current),
            top: py(current),
            transform: `translate(${px(current) > width / 2 ? 'calc(-100% - 10px)' : '10px'}, ${py(current) > HEIGHT / 2 ? 'calc(-100% - 10px)' : '10px'})`,
          }}
        >
          <div className="font-medium text-zinc-100">{fmt.date(point.date)}</div>
          <div className="tabular-nums">{point.text}</div>
        </div>
      )}
      <p id={hintId} className="sr-only">{t('chart.keyboardHint')}</p>
      <p aria-live="polite" className="sr-only">{fromKeyboard && point ? t('chart.announce', { date: fmt.date(point.date), value: point.text }) : ''}</p>
    </div>
  )
}
