import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Card } from '../../components/ui'
import { ButtonGroup } from './ButtonGroup'
import { crosses, drives, isFront, isLeft, patternFor, patterns, positions, treads, type Drive, type Move, type Position, type Tread } from './rotation'

/** Which tyre goes where, by driven axle and tread. */
export function TyreRotation() {
  const { t } = useTranslation('references')
  const [drive, setDrive] = useState<Drive>('fwd')
  const [tread, setTread] = useState<Tread>('nonDirectional')
  const pattern = patternFor(drive, tread)
  const moves = patterns[pattern]
  const notes = [
    ...(tread === 'directional' ? ['directional'] : drive === 'awd' ? ['xPattern'] : []),
    'manual',
    'staggered',
  ]

  return (
    <Card>
      <div className="space-y-4">
        <div className="flex flex-col items-start gap-2">
          <ButtonGroup label={t('rotation.drive')} value={drive} onChange={setDrive} options={drives.map((d) => ({ value: d, label: t(`rotation.drives.${d}`) }))} />
          <ButtonGroup label={t('rotation.tread')} value={tread} onChange={setTread} options={treads.map((d) => ({ value: d, label: t(`rotation.treads.${d}`) }))} />
        </div>
        <h2 className="text-lg font-semibold text-zinc-100">{t(`rotation.patterns.${pattern}`)}</h2>
        <div className="grid grid-cols-1 items-center gap-4 sm:grid-cols-2">
          <RotationDiagram moves={moves} />
          <ul className="space-y-1 text-sm text-zinc-100">
            {moves.map((m) => (
              <li key={m.from}>{t('rotation.move', { from: t(`rotation.positions.${m.from}`), to: t(`rotation.positions.${m.to}`) })}</li>
            ))}
          </ul>
        </div>
        <ul className="list-disc space-y-1 border-t border-zinc-800 pl-4 pt-4 text-sm text-zinc-400">
          {notes.map((n) => <li key={n}>{t(`rotation.notes.${n}`)}</li>)}
        </ul>
      </div>
    </Card>
  )
}

const TYRE = { width: 34, height: 60 }
/** Between a tyre and an arrow's ends. */
const GAP = 6
const HEAD = 12

const tyreX = (p: Position) => (isLeft(p) ? 50 : 190)
const tyreY = (p: Position) => (isFront(p) ? 72 : 248)

/**
 * An arrow's end points between the axles. Every tyre has one arrow leaving
 * and one arriving: the one across the car uses the tyre's inner lane, the
 * straight one the outer lane. Without crossing arrows, the moves to the
 * front take the inner lane.
 */
function arrow(move: Move, moves: readonly Move[]) {
  const toFront = isFront(move.to)
  const inner = crosses(move) || (toFront && !moves.some(crosses))
  const point = (p: Position) => ({
    x: tyreX(p) + (isLeft(p) === inner ? 9 : -9),
    y: tyreY(p) + (isFront(p) ? 1 : -1) * (TYRE.height / 2 + GAP),
  })
  const from = point(move.from)
  const to = point(move.to)
  return { from, to, angle: Math.atan2(to.y - from.y, to.x - from.x) }
}

/** The car from above with an arrow per move; the list next to it says the same in words. */
function RotationDiagram({ moves }: { moves: readonly Move[] }) {
  const { t } = useTranslation('references')
  return (
    <svg viewBox="0 0 240 300" aria-hidden="true" className="mx-auto w-full max-w-60 select-none">
      <text x="120" y="18" textAnchor="middle" className="fill-zinc-400 text-[13px]">{t('rotation.front')}</text>
      <path d="M72 62 Q72 30 120 30 Q168 30 168 62 V262 Q168 290 120 290 Q72 290 72 262 Z" className="fill-zinc-950 stroke-zinc-700" strokeWidth="2" />
      {positions.map((p) => (
        <g key={p}>
          <rect x={tyreX(p) - TYRE.width / 2} y={tyreY(p) - TYRE.height / 2} width={TYRE.width} height={TYRE.height} rx="7" className="fill-zinc-800 stroke-zinc-500" strokeWidth="2" />
          <text x={tyreX(p)} y={tyreY(p)} textAnchor="middle" dominantBaseline="central" className="fill-zinc-100 text-[13px] font-semibold">{t(`rotation.short.${p}`)}</text>
        </g>
      ))}
      {moves.map((m) => {
        const { from, to, angle } = arrow(m, moves)
        // The line ends inside the head, so its square end doesn't blunt the tip.
        const end = { x: to.x - Math.cos(angle) * (HEAD - 2), y: to.y - Math.sin(angle) * (HEAD - 2) }
        return (
          <g key={m.from} className={isFront(m.to) ? 'fill-sky-400 stroke-sky-400' : 'fill-amber-400 stroke-amber-400'}>
            <line x1={from.x} y1={from.y} x2={end.x} y2={end.y} strokeWidth="3" />
            <path d={`M0 0 L${String(-HEAD)} -6 L${String(-HEAD)} 6 Z`} stroke="none" transform={`translate(${String(to.x)} ${String(to.y)}) rotate(${String((angle * 180) / Math.PI)})`} />
          </g>
        )
      })}
    </svg>
  )
}
