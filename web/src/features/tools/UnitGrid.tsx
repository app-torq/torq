import { Link } from 'react-router'
import { useTranslation } from 'react-i18next'
import { Plus } from 'lucide-react'
import type { ToolCompartment, ToolUnit } from '../../lib/types'
import type { Cell } from './StorageDialogs'
import { toolPaths } from './parts'

export interface UnitGridProps {
  unit: Pick<ToolUnit, 'name' | 'columns' | 'rows'>
  compartments: ToolCompartment[]
  /** Called with an empty cell to add a compartment there; empty cells are plain placeholders without it. */
  onAddAt?: ((cell: Cell) => void) | undefined
}

/** The cells no compartment covers, row by row. */
export function emptyCells(columns: number, rows: number, compartments: readonly ToolCompartment[]): Cell[] {
  const taken = new Set<string>()
  for (const c of compartments) {
    for (let r = c.row; r < c.row + c.row_span; r++) {
      for (let col = c.col; col < c.col + c.col_span; col++) taken.add(`${String(col)}:${String(r)}`)
    }
  }
  const out: Cell[] = []
  for (let row = 0; row < rows; row++) {
    for (let col = 0; col < columns; col++) if (!taken.has(`${String(col)}:${String(row)}`)) out.push({ col, row })
  }
  return out
}

/**
 * A unit laid out like the real one: each compartment covers its cells of
 * the unit's grid, empty cells show dashed. The grid scales to the width of
 * the screen, so it stays readable on a phone.
 */
export function UnitGrid({ unit, compartments, onAddAt }: UnitGridProps) {
  const { t } = useTranslation('tools')
  return (
    <div
      role="group"
      aria-label={unit.name}
      className="grid gap-1.5"
      style={{
        gridTemplateColumns: `repeat(${String(unit.columns)}, minmax(0, 1fr))`,
        gridTemplateRows: `repeat(${String(unit.rows)}, minmax(3rem, auto))`,
      }}
    >
      {compartments.map((c) => (
        <Link
          key={c.id}
          to={toolPaths.compartment(c.id)}
          className="focus-ring flex min-w-0 flex-col justify-center rounded-md border border-zinc-700 bg-zinc-800 px-2 py-1.5 text-center hover:border-sky-500/60 hover:bg-zinc-700/60"
          style={{
            gridColumn: `${String(c.col + 1)} / span ${String(c.col_span)}`,
            gridRow: `${String(c.row + 1)} / span ${String(c.row_span)}`,
          }}
        >
          <span className="text-sm font-medium text-zinc-100 [overflow-wrap:anywhere]">{c.name}</span>
          <span className="text-xs text-zinc-400">{t('toolCount', { count: c.tool_count })}</span>
        </Link>
      ))}
      {emptyCells(unit.columns, unit.rows, compartments).map((cell) => {
        const style = { gridColumn: `${String(cell.col + 1)} / span 1`, gridRow: `${String(cell.row + 1)} / span 1` }
        const key = `${String(cell.col)}:${String(cell.row)}`
        return onAddAt ? (
          <button
            key={key}
            type="button"
            style={style}
            aria-label={t('actions.addCompartmentAt', { col: cell.col + 1, row: cell.row + 1 })}
            onClick={() => { onAddAt(cell) }}
            className="focus-ring group flex min-h-12 items-center justify-center rounded-md border border-dashed border-zinc-700 text-zinc-600 hover:border-sky-500/60 hover:text-sky-300"
          >
            <Plus size={16} aria-hidden className="opacity-60 group-hover:opacity-100" />
          </button>
        ) : (
          <div key={key} style={style} aria-hidden className="min-h-12 rounded-md border border-dashed border-zinc-800" />
        )
      })}
    </div>
  )
}
