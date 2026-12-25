import { Fragment, useState, type ReactNode } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { ExternalLink, MessageSquareText, Pencil, Trash2 } from 'lucide-react'
import { api, isApiError } from '../../lib/api'
import { fieldErrors, useErrorText } from '../../lib/errors'
import { useCan } from '../../lib/permissions'
import { useFormat } from '../../lib/useFormat'
import type { ReadingSource } from '../../lib/types'
import { IconButton, Button } from '../../components/Button'
import { ConfirmDialog, Dialog } from '../../components/Dialog'
import { TextField } from '../../components/Field'
import { DateField } from '../../components/DateField'
import { NumberField } from '../../components/NumberField'
import { Badge, ErrorBanner, Table } from '../../components/ui'
import { invalidateOdometerDependents } from './hooks'

/** One row of an odometer or hour meter history; value is km or hours. */
export interface HistoryRow {
  id: number
  reading_date: string
  value: number
  /** The value of the reading before, for the distance since then. */
  previous_value?: number | undefined
  source: ReadingSource
  service_log_id?: number
  repair_log_id?: number
  fuel_fill_up_id?: number
  condition_report_id?: number
  inspection_id?: number
  original_value?: number | undefined
  note?: string
  original_reading_date?: string
  corrected_at?: string
  deleted_at?: string
}

/** How a history reads, edits and sends its values. */
export interface ReadingKind {
  /** API path of the reading list, e.g. /vehicles/1/odometer-readings. */
  path: string
  /** Request field for the value and error code prefix. */
  field: 'odometer_km' | 'hours'
  codePrefix: 'odometer' | 'hour_meter'
  unitLabel: string
  decimal: boolean
  format: (value: number) => string
  /** Formatted difference to the reading before; null without one or when the value went down. */
  distance: (value: number, previous: number | undefined) => string | null
  toInput: (value: number) => string
  /** The value for the typed text: unchanged text keeps the stored value; null when it doesn't parse. */
  parse: (text: string, initial: number) => number | null
  current: number
}

/** The reading a corrected value would fall below, from the error params. */
type Previous = { value: number; date: string }

type Pending = { kind: 'decrease' | 'jump'; previous?: Previous; send: () => void }

/**
 * A reading's note, e.g. why it is lower than the one before (#80). With
 * inQuickUpdate it is part of the quick update form, so Enter submits (#262).
 */
export function ReadingNoteField({ value, onChange, error, inQuickUpdate = false }: { value: string; onChange: (v: string) => void; error?: string | undefined; inQuickUpdate?: boolean }) {
  const { t } = useTranslation('vehicles')
  return (
    <TextField
      label={t('readings.note')}
      value={value}
      onChange={onChange}
      placeholder={inQuickUpdate ? t('readings.notePlaceholderUpdate') : t('readings.notePlaceholder')}
      className={inQuickUpdate ? 'basis-full' : ''}
      maxLength={200}
      error={error}
      optional
      // In a dialog, Enter would submit the quick update form behind it.
      onKeyDown={(e) => { if (e.key === 'Enter' && !inQuickUpdate) e.preventDefault() }}
    />
  )
}

/** Below the latest readings on an overview card: opens the page with all of them (#262). */
export function AllReadingsLink({ to, total }: { to: string; total: number }) {
  const { t } = useTranslation('vehicles')
  const fmt = useFormat()
  if (total === 0) return null
  return (
    <p className="mt-2 text-sm">
      <Link to={to} className="focus-ring rounded text-sky-300 hover:underline">{t('readings.showAll', { total: fmt.number(total) })}</Link>
    </p>
  )
}

/**
 * A reading history with corrections (#80): readings of the initial value, a
 * manual update or a completed reminder can be corrected or deleted; readings
 * of a service entry or project link to that record. It scrolls in a box unless
 * full. In a narrow container each reading takes two lines.
 */
export function ReadingHistory({ rows, kind, editable, full = false }: { rows: HistoryRow[]; kind: ReadingKind; editable: boolean; full?: boolean }) {
  const { t } = useTranslation('vehicles')
  const fmt = useFormat()
  const [editing, setEditing] = useState<HistoryRow | null>(null)
  const [deleting, setDeleting] = useState<HistoryRow | null>(null)
  const [open, setOpen] = useState<ReadonlySet<number>>(new Set())
  const toggle = (id: number) => {
    setOpen((cur) => {
      const next = new Set(cur)
      if (next.has(id)) next.delete(id)
      else next.add(id)
      return next
    })
  }
  // Fill-up readings open the vehicle's fuel tab: /vehicles/1/odometer-readings -> /vehicles/1/fuel;
  // condition report and inspection readings open those pages under the vehicle.
  const vehiclePath = kind.path.replace(/\/[^/]+$/, '')
  const fuelTab = `${vehiclePath}/fuel`
  const recordLink = (r: HistoryRow): { to: string; title: string } | null => {
    if (r.service_log_id) return { to: `/service/${String(r.service_log_id)}`, title: t('readings.openService') }
    if (r.repair_log_id) return { to: `/repairs/${String(r.repair_log_id)}`, title: t('readings.openRepair') }
    if (r.fuel_fill_up_id) return { to: fuelTab, title: t('readings.openFillUp') }
    if (r.condition_report_id) return { to: `${vehiclePath}/condition/${String(r.condition_report_id)}`, title: t('readings.openConditionReport') }
    if (r.inspection_id) return { to: `${vehiclePath}/inspections`, title: t('readings.openInspection') }
    return null
  }
  return (
    <>
      <div className={`@container ${full ? '' : 'max-h-72 overflow-y-auto'}`}>
        <div className="[&_table]:min-w-0 @max-lg:[&_table]:block">
        <Table>
          <tbody className="@max-lg:block">
            {rows.map((r) => {
              const deleted = r.deleted_at !== undefined
              const link = recordLink(r)
              const linkTo = link?.to ?? null
              const linkTitle = link?.title ?? ''
              const corrected = r.corrected_at !== undefined
              const expanded = corrected && open.has(r.id)
              const note = r.note ?? ''
              const distance = deleted ? null : kind.distance(r.value, r.previous_value)
              const distanceTitle = distance === null ? undefined : t('readings.distanceTitle', { distance })
              return (
                <Fragment key={r.id}>
                <tr className="@max-lg:grid @max-lg:grid-cols-[minmax(0,1fr)_minmax(0,1fr)_5.25rem]">
                  <td className={`whitespace-nowrap tabular-nums @max-lg:px-2! @max-lg:pb-0! ${deleted ? 'text-zinc-500 line-through' : 'text-zinc-400'}`}>{fmt.date(r.reading_date)}</td>
                  <td className={`whitespace-nowrap tabular-nums @max-lg:px-2! @max-lg:pb-0! ${deleted ? 'text-zinc-500 line-through' : 'text-zinc-100'}`}>{kind.format(r.value)}</td>
                  <td className="whitespace-nowrap tabular-nums text-zinc-400 @max-lg:col-start-2 @max-lg:row-start-2 @max-lg:border-t-0! @max-lg:px-2! @max-lg:pt-0!" title={distanceTitle} aria-label={distanceTitle}>
                    {distance !== null && t('readings.distance', { distance })}
                  </td>
                  <td className="text-zinc-400 @max-lg:col-start-1 @max-lg:row-start-2 @max-lg:border-t-0! @max-lg:px-2! @max-lg:pt-0!">
                    <span className="flex flex-wrap items-center gap-1.5">
                      {t(`odometer.sources.${r.source}`)}
                      {deleted && <Badge tone="red">{t('readings.deleted')}</Badge>}
                      {corrected && (
                        // Compact; the original value opens below the row.
                        <button type="button" className="focus-ring rounded" aria-expanded={expanded} title={t('readings.showCorrection')} onClick={() => { toggle(r.id) }}>
                          <Badge tone="amber">{t('readings.corrected')}</Badge>
                        </button>
                      )}
                      {note !== '' && <MessageSquareText size={13} className="text-zinc-500" aria-hidden />}
                    </span>
                  </td>
                  <td className="w-0 whitespace-nowrap text-right @max-lg:col-start-3 @max-lg:row-span-2 @max-lg:row-start-1 @max-lg:w-auto @max-lg:px-2!">
                    {!deleted && linkTo && (
                      <Link
                        to={linkTo}
                        className="inline-flex items-center gap-1 text-xs text-sky-400 hover:underline"
                        title={linkTitle}
                      >
                        <ExternalLink size={13} />
                        <span className="sr-only">{linkTitle}</span>
                      </Link>
                    )}
                    {!deleted && !linkTo && editable && (
                      <span className="inline-flex gap-0.5">
                        <IconButton aria-label={t('readings.edit')} title={t('readings.edit')} onClick={() => { setEditing(r) }}>
                          <Pencil size={14} />
                        </IconButton>
                        <IconButton aria-label={t('readings.delete')} title={t('readings.delete')} onClick={() => { setDeleting(r) }}>
                          <Trash2 size={14} />
                        </IconButton>
                      </span>
                    )}
                  </td>
                </tr>
                {(expanded || note !== '') && (
                  <tr className="@max-lg:block">
                    <td colSpan={5} className="border-t-0! pt-0! text-xs text-zinc-400 @max-lg:block @max-lg:px-2!">
                      {/* No intrinsic width, so a long note wraps instead of widening the table. */}
                      <div className="space-y-0.5 [contain:inline-size]">
                        {expanded && (
                          <p>
                            {t('readings.correctedDetail', {
                              value: r.original_value !== undefined ? kind.format(r.original_value) : kind.format(r.value),
                              date: fmt.date(r.original_reading_date ?? r.reading_date),
                              at: r.corrected_at ? fmt.dateTime(r.corrected_at) : '',
                            })}
                          </p>
                        )}
                        {note !== '' && <p className="break-words text-zinc-300"><span className="sr-only">{t('readings.note')}: </span>{note}</p>}
                      </div>
                    </td>
                  </tr>
                )}
                </Fragment>
              )
            })}
          </tbody>
        </Table>
        </div>
      </div>
      {editing && <EditReadingDialog row={editing} kind={kind} onClose={() => { setEditing(null) }} />}
      {deleting && <DeleteReadingDialog row={deleting} kind={kind} onClose={() => { setDeleting(null) }} />}
    </>
  )
}

/** Confirmation for a change that lowers or jumps the current value. */
function useConfirmations(kind: ReadingKind) {
  const [pending, setPending] = useState<Pending | null>(null)
  const ask = (err: unknown, retry: (confirm: { decrease: boolean; jump: boolean }) => void, sent: { decrease: boolean; jump: boolean }) => {
    if (isApiError(err, `${kind.codePrefix}.decrease_requires_confirmation`)) {
      // Below the reading before: the server names it (previous_km / previous_hours).
      const value = err.params[kind.field === 'odometer_km' ? 'previous_km' : 'previous_hours']
      const date = err.params.previous_date
      const previous = typeof value === 'number' && typeof date === 'string' ? { value, date } : undefined
      setPending({ kind: 'decrease', ...(previous ? { previous } : {}), send: () => { retry({ ...sent, decrease: true }) } })
      return true
    }
    if (isApiError(err, `${kind.codePrefix}.large_jump_requires_confirmation`)) {
      setPending({ kind: 'jump', send: () => { retry({ ...sent, jump: true }) } })
      return true
    }
    return false
  }
  return { pending, setPending, ask }
}

function ConfirmChange({ pending, kind, busy, value, note, onClose }: {
  pending: Pending | null
  kind: ReadingKind
  busy: boolean
  /** The corrected value, for the warning about the reading before. */
  value?: number | undefined
  /** A note field, offered when the value goes down. */
  note?: ReactNode
  onClose: () => void
}) {
  const { t } = useTranslation('vehicles')
  const fmt = useFormat()
  const current = kind.format(kind.current)
  const previous = pending?.previous
  const decreaseBody = (
    <div className="space-y-4">
      {previous && value !== undefined ? (
        <p className="rounded-md border border-amber-500/40 bg-amber-500/10 px-3 py-2 text-amber-200">
          {t('readings.belowPrevious', { value: kind.format(value), previous: kind.format(previous.value), date: fmt.date(previous.date) })}
        </p>
      ) : (
        <p>{t('readings.decreaseBody', { current })}</p>
      )}
      {note}
    </div>
  )
  return (
    <ConfirmDialog
      open={pending !== null}
      title={pending?.kind === 'jump' ? t('odometer.jumpTitle') : previous && value !== undefined ? t('readings.belowPreviousTitle') : t('readings.decreaseTitle')}
      body={pending?.kind === 'jump' ? t('readings.jumpBody', { current }) : decreaseBody}
      confirmLabel={t('common:actions.confirm')}
      danger={pending?.kind === 'decrease'}
      busy={busy}
      onConfirm={() => { pending?.send() }}
      onClose={onClose}
    />
  )
}

function EditReadingDialog({ row, kind, onClose }: { row: HistoryRow; kind: ReadingKind; onClose: () => void }) {
  const { t } = useTranslation('vehicles')
  const qc = useQueryClient()
  const errorText = useErrorText()
  const [text, setText] = useState(() => kind.toInput(row.value))
  const [date, setDate] = useState(row.reading_date)
  const seesNotes = useCan('notes.view')
  const [note, setNote] = useState(row.note ?? '')
  const [local, setLocal] = useState<string | undefined>()
  const { pending, setPending, ask } = useConfirmations(kind)
  const save = useMutation({
    mutationFn: (p: { value: number; decrease: boolean; jump: boolean }) =>
      api.patch(`${kind.path}/${row.id}`, {
        [kind.field]: p.value,
        reading_date: date,
        ...(seesNotes ? { note } : {}),
        confirm_decrease: p.decrease,
        confirm_large_jump: p.jump,
      }),
    onSuccess: async () => {
      setPending(null)
      await invalidateOdometerDependents(qc)
      onClose()
    },
    onError: (err, vars) => {
      ask(err, (c) => { save.mutate({ value: vars.value, ...c }) }, { decrease: vars.decrease, jump: vars.jump })
    },
  })
  const submit = () => {
    const value = kind.parse(text, row.value)
    if (value === null) {
      setLocal('validation.number')
      return
    }
    setLocal(undefined)
    save.mutate({ value, decrease: false, jump: false })
  }
  const asking = pending !== null
  const fe = fieldErrors(save.error)
  const generic = save.isError && !asking && Object.keys(fe).length === 0 && !isApiError(save.error, `${kind.codePrefix}.decrease_requires_confirmation`) && !isApiError(save.error, `${kind.codePrefix}.large_jump_requires_confirmation`)
  return (
    <>
      <Dialog
        open={!asking}
        onClose={onClose}
        title={t('readings.editTitle')}
        footer={
          <>
            <Button onClick={onClose}>{t('common:actions.cancel')}</Button>
            <Button variant="primary" onClick={submit} disabled={save.isPending}>{t('common:actions.save')}</Button>
          </>
        }
      >
        <div className="space-y-4">
          <p className="text-sm text-zinc-400">{t('readings.editHint')}</p>
          {generic && <ErrorBanner message={errorText(save.error)} />}
          <NumberField label={t('readings.value')} value={text} onChange={setText} unit={kind.unitLabel} decimal={kind.decimal} error={local ?? fe[kind.field]} autoFocus />
          <DateField label={t('odometer.date')} value={date} onChange={setDate} error={fe.reading_date} />
          {seesNotes && <ReadingNoteField value={note} onChange={setNote} error={fe.note} />}
        </div>
      </Dialog>
      <ConfirmChange
        pending={pending}
        kind={kind}
        busy={save.isPending}
        value={save.variables?.value}
        note={seesNotes ? <ReadingNoteField value={note} onChange={setNote} /> : undefined}
        onClose={() => { setPending(null); save.reset() }}
      />
    </>
  )
}

function DeleteReadingDialog({ row, kind, onClose }: { row: HistoryRow; kind: ReadingKind; onClose: () => void }) {
  const { t } = useTranslation('vehicles')
  const fmt = useFormat()
  const qc = useQueryClient()
  const errorText = useErrorText()
  const { pending, setPending, ask } = useConfirmations(kind)
  const remove = useMutation({
    mutationFn: (p: { decrease: boolean }) => api.del(`${kind.path}/${row.id}`, { confirm_decrease: p.decrease }),
    onSuccess: async () => {
      setPending(null)
      await invalidateOdometerDependents(qc)
      onClose()
    },
    onError: (err, vars) => {
      ask(err, (c) => { remove.mutate({ decrease: c.decrease }) }, { decrease: vars.decrease, jump: true })
    },
  })
  const asking = pending !== null
  const last = remove.error && isApiError(remove.error, `${kind.codePrefix}.last_reading`)
  const error = remove.isError && !asking && !isApiError(remove.error, `${kind.codePrefix}.decrease_requires_confirmation`)
    ? (last ? t('readings.lastReading') : errorText(remove.error))
    : undefined
  return (
    <>
      <ConfirmDialog
        open={!asking}
        title={t('readings.deleteTitle')}
        body={t('readings.deleteBody', { value: kind.format(row.value), date: fmt.date(row.reading_date) })}
        confirmLabel={t('readings.delete')}
        danger
        busy={remove.isPending}
        error={error}
        onConfirm={() => { remove.mutate({ decrease: false }) }}
        onClose={onClose}
      />
      <ConfirmChange pending={pending} kind={kind} busy={remove.isPending} onClose={() => { setPending(null); remove.reset() }} />
    </>
  )
}
