import { useState } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { ExternalLink, Pencil, Trash2 } from 'lucide-react'
import { api, isApiError } from '../../lib/api'
import { fieldErrors, useErrorText } from '../../lib/errors'
import { useFormat } from '../../lib/useFormat'
import type { ReadingSource } from '../../lib/types'
import { IconButton, Button } from '../../components/Button'
import { ConfirmDialog, Dialog } from '../../components/Dialog'
import { TextField } from '../../components/Field'
import { NumberField } from '../../components/NumberField'
import { Badge, ErrorBanner, Table } from '../../components/ui'
import { invalidateOdometerDependents } from './hooks'

/** One row of an odometer or hour meter history; value is km or hours. */
export interface HistoryRow {
  id: number
  reading_date: string
  value: number
  source: ReadingSource
  service_log_id?: number
  repair_log_id?: number
  original_value?: number | undefined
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
  toInput: (value: number) => string
  /** The value for the typed text: unchanged text keeps the stored value; null when it doesn't parse. */
  parse: (text: string, initial: number) => number | null
  current: number
}

type Pending = { kind: 'decrease' | 'jump'; send: () => void }

/**
 * A reading history with corrections (#80): readings of the initial value, a
 * manual update or a completed reminder can be corrected or deleted; readings
 * of a service entry or project link to that record.
 */
export function ReadingHistory({ rows, kind, editable }: { rows: HistoryRow[]; kind: ReadingKind; editable: boolean }) {
  const { t } = useTranslation('vehicles')
  const fmt = useFormat()
  const [editing, setEditing] = useState<HistoryRow | null>(null)
  const [deleting, setDeleting] = useState<HistoryRow | null>(null)
  return (
    <>
      <div className="max-h-72 overflow-y-auto">
        <Table>
          <tbody>
            {rows.map((r) => {
              const deleted = r.deleted_at !== undefined
              const linkTo = r.service_log_id ? `/service/${r.service_log_id}` : r.repair_log_id ? `/repairs/${r.repair_log_id}` : null
              return (
                <tr key={r.id}>
                  <td className={`tabular-nums ${deleted ? 'text-zinc-500 line-through' : 'text-zinc-400'}`}>{fmt.date(r.reading_date)}</td>
                  <td className={`tabular-nums ${deleted ? 'text-zinc-500 line-through' : 'text-zinc-100'}`}>{kind.format(r.value)}</td>
                  <td className="text-zinc-400">
                    <span className="flex flex-wrap items-center gap-1.5">
                      {t(`odometer.sources.${r.source}`)}
                      {deleted && <Badge tone="red">{t('readings.deleted')}</Badge>}
                      {r.corrected_at !== undefined && (
                        <Badge tone="amber">
                          {t('readings.corrected', {
                            value: r.original_value !== undefined ? kind.format(r.original_value) : '',
                            date: r.original_reading_date ? fmt.date(r.original_reading_date) : '',
                          })}
                        </Badge>
                      )}
                    </span>
                  </td>
                  <td className="w-0 whitespace-nowrap text-right">
                    {!deleted && linkTo && (
                      <Link
                        to={linkTo}
                        className="inline-flex items-center gap-1 text-xs text-sky-400 hover:underline"
                        title={r.service_log_id ? t('readings.openService') : t('readings.openRepair')}
                      >
                        <ExternalLink size={13} />
                        <span className="sr-only">{r.service_log_id ? t('readings.openService') : t('readings.openRepair')}</span>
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
              )
            })}
          </tbody>
        </Table>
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
      setPending({ kind: 'decrease', send: () => { retry({ ...sent, decrease: true }) } })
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

function ConfirmChange({ pending, kind, busy, onClose }: { pending: Pending | null; kind: ReadingKind; busy: boolean; onClose: () => void }) {
  const { t } = useTranslation('vehicles')
  const current = kind.format(kind.current)
  return (
    <ConfirmDialog
      open={pending !== null}
      title={pending?.kind === 'jump' ? t('odometer.jumpTitle') : t('readings.decreaseTitle')}
      body={pending?.kind === 'jump' ? t('readings.jumpBody', { current }) : t('readings.decreaseBody', { current })}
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
  const [local, setLocal] = useState<string | undefined>()
  const { pending, setPending, ask } = useConfirmations(kind)
  const save = useMutation({
    mutationFn: (p: { value: number; decrease: boolean; jump: boolean }) =>
      api.patch(`${kind.path}/${row.id}`, { [kind.field]: p.value, reading_date: date, confirm_decrease: p.decrease, confirm_large_jump: p.jump }),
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
          <TextField label={t('odometer.date')} type="date" value={date} onChange={setDate} error={fe.reading_date} />
        </div>
      </Dialog>
      <ConfirmChange pending={pending} kind={kind} busy={save.isPending} onClose={() => { setPending(null); save.reset() }} />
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
