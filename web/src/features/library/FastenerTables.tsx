import { useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { useSession } from '../../app/session'
import { Table } from '../../components/ui'
import { formatToolSize, TOOL_SIZE_FACTOR, type UnitKey } from '../../lib/units'
import { useFormat } from '../../lib/useFormat'
import { ButtonGroup } from './ButtonGroup'
import { inchHexKeys, inchSockets, metricHexKeys, metricSockets, screwTypes, type Size } from './fasteners'

type System = 'metric' | 'inch'

/** The chosen thread system, starting with the user's, its switch and how its sizes are written. */
function useSystem() {
  const { t } = useTranslation(['references', 'common'])
  const { user } = useSession()
  const fmt = useFormat()
  const [system, setSystem] = useState<System>(user.length_unit === 'in' ? 'inch' : 'metric')

  const size = (v: Size) => {
    if (v === null) return '–'
    if (system === 'metric') return fmt.number(v, { maxDecimals: 1 })
    return formatToolSize(v * TOOL_SIZE_FACTOR.in, 'sae', { number: fmt.number, unit: (u: UnitKey) => t(`common:units.${u}`) })
  }
  const thread = (v: number | string) => (typeof v === 'string' ? v : system === 'metric' ? `M${size(v)}` : size(v))
  const options = (['metric', 'inch'] as const).map((s) => ({ value: s, label: t(`fasteners.systems.${s}`) }))
  const control = <ButtonGroup label={t('fasteners.system')} value={system} onChange={setSystem} options={options} />
  return { system, size, thread, control }
}

/** Tighter on phones, so five columns fit. */
function SizeTable({ label, head, children }: { label: string; head: string[]; children: ReactNode }) {
  return (
    <Table>
      <caption className="sr-only">{label}</caption>
      <thead className="max-sm:[&_th]:px-2!">
        <tr>{head.map((h) => <th key={h} scope="col">{h}</th>)}</tr>
      </thead>
      <tbody className="tabular-nums text-zinc-100 max-sm:[&_td]:px-2! max-sm:[&_th]:px-2!">{children}</tbody>
    </Table>
  )
}

/** Row header; the Table styles are for column heads, hence the overrides. */
function ThreadCell({ children }: { children: ReactNode }) {
  return <th scope="row" className="border-t border-zinc-800 text-zinc-100!">{children}</th>
}

/** A size that differs from the one next to it. */
function SizeCell({ differs, children }: { differs: boolean; children: ReactNode }) {
  return <td className={differs ? 'bg-amber-500/15 font-semibold text-amber-300' : ''}>{children}</td>
}

function Notes({ items }: { items: string[] }) {
  return (
    <ul className="list-disc space-y-1 pl-4 text-sm text-zinc-400">
      {items.map((text) => <li key={text}>{text}</li>)}
    </ul>
  )
}

/** Spanner and socket sizes by thread. */
export function SocketTable() {
  const { t } = useTranslation('references')
  const { system, size, thread, control } = useSystem()
  const metric = system === 'metric'

  return (
    <div className="space-y-4">
      {control}
      <p className="text-sm text-zinc-300">{t(`sockets.${system}.intro`)}</p>
      <SizeTable
        label={t('sockets.caption')}
        head={metric
          ? [t('fasteners.thread'), t('sockets.metric.iso'), t('sockets.metric.din'), t('sockets.metric.jis')]
          : [t('fasteners.thread'), t('sockets.inch.bolt'), t('sockets.inch.nut')]}
      >
        {metric
          ? metricSockets.map((r) => (
              <tr key={r.thread}>
                <ThreadCell>{thread(r.thread)}</ThreadCell>
                <td>{size(r.iso)}</td>
                <SizeCell differs={r.din !== r.iso}>{size(r.din)}</SizeCell>
                <td>{size(r.jis)}</td>
              </tr>
            ))
          : inchSockets.map((r) => (
              <tr key={r.thread}>
                <ThreadCell>{thread(r.thread)}</ThreadCell>
                <td>{size(r.bolt)}</td>
                <SizeCell differs={r.nut !== r.bolt}>{size(r.nut)}</SizeCell>
              </tr>
            ))}
      </SizeTable>
      <Notes items={[t(`sockets.${system}.highlight`), t('sockets.notes.thread'), t('sockets.notes.measure')]} />
    </div>
  )
}

/** Hex key sizes by thread and screw type. */
export function HexKeyTable() {
  const { t } = useTranslation('references')
  const { system, size, thread, control } = useSystem()

  return (
    <div className="space-y-4">
      {control}
      <p className="text-sm text-zinc-300">{t(`hexkeys.${system}.intro`)}</p>
      <SizeTable label={t('hexkeys.caption')} head={[t('fasteners.thread'), ...screwTypes.map((s) => t(`hexkeys.columns.${s}`))]}>
        {(system === 'metric' ? metricHexKeys : inchHexKeys).map((r) => (
          <tr key={r.thread}>
            <ThreadCell>{thread(r.thread)}</ThreadCell>
            {screwTypes.map((s, i) => <td key={s}>{size(r.keys[i] ?? null)}</td>)}
          </tr>
        ))}
      </SizeTable>
      <Notes items={[...screwTypes.map((s) => t(`hexkeys.types.${s}`)), t('sockets.notes.thread')]} />
    </div>
  )
}
