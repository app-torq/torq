import { useId, useState } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Clock, FileText, ImagePlus, Pencil, Plus, Trash2, X } from 'lucide-react'
import { api } from '../../lib/api'
import { fieldErrors, useErrorText } from '../../lib/errors'
import { sizeLabel } from '../../lib/files'
import { useCan } from '../../lib/permissions'
import type { Repair, RepairWorkLogEntry } from '../../lib/types'
import { useFormat } from '../../lib/useFormat'
import { useSession } from '../../app/session'
import { AttachmentGallery } from '../../components/AttachmentGallery'
import { Button, IconButton } from '../../components/Button'
import { DateField } from '../../components/DateField'
import { ConfirmDialog, Dialog } from '../../components/Dialog'
import { TextAreaField, inputClass } from '../../components/Field'
import { DropZone, FileDrop } from '../../components/FileDrop'
import { FailedUploads, usePendingAttachments, type FailedUpload } from '../../components/PendingAttachments'
import { Badge, Card, ErrorBanner } from '../../components/ui'
import { invalidateRepairs } from './hooks'
import { RichText, useMarkdownHint } from '../../components/RichText'

/** Returns today's local date as YYYY-MM-DD. */
export function todayISO(): string {
  const d = new Date()
  return `${String(d.getFullYear())}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`
}

/**
 * Parses separate hours and minutes text inputs into total minutes (1–1440),
 * returning null when both are blank or a localized error key on invalid input.
 */
export function parseDurationInputs(hoursStr: string, minutesStr: string): { minutes: number | null; error?: string } {
  const hRaw = hoursStr.trim()
  const mRaw = minutesStr.trim()
  if (hRaw === '' && mRaw === '') return { minutes: null }
  if ((hRaw !== '' && !/^\d+$/.test(hRaw)) || (mRaw !== '' && !/^\d+$/.test(mRaw))) {
    return { minutes: null, error: 'repairs:workLog.timeRangeError' }
  }
  const h = hRaw === '' ? 0 : Number(hRaw)
  const m = mRaw === '' ? 0 : Number(mRaw)
  const total = h * 60 + m
  if (m >= 60 || total < 1 || total > 1440) {
    return { minutes: null, error: 'repairs:workLog.timeRangeError' }
  }
  return { minutes: total }
}

/** Chronological work log diary for a repair project (#100). */
export function WorkLogSection({ repair, canEdit }: { repair: Repair; canEdit: boolean }) {
  const { t } = useTranslation('repairs')
  const markdownHint = useMarkdownHint()
  const seesNotes = useCan('notes.view')
  const seesAttachments = useCan('attachments.view')
  const fmt = useFormat()
  const { instance } = useSession()
  const qc = useQueryClient()
  const errorText = useErrorText()

  const [editing, setEditing] = useState<RepairWorkLogEntry | null>(null)
  const [deleting, setDeleting] = useState<RepairWorkLogEntry | null>(null)
  const [addingPhotosFor, setAddingPhotosFor] = useState<number | null>(null)

  const [loggedOn, setLoggedOn] = useState(() => todayISO())
  const [hours, setHours] = useState('')
  const [minutes, setMinutes] = useState('')
  const [note, setNote] = useState('')
  const [local, setLocal] = useState<Record<string, string>>({})
  const [pickError, setPickError] = useState<string | null>(null)
  const [failedUploads, setFailedUploads] = useState<FailedUpload[]>([])
  const pending = usePendingAttachments()

  const refresh = () => {
    void invalidateRepairs(qc, repair.id)
  }

  const add = useMutation({
    mutationFn: async (body: { logged_on: string; note: string; duration_minutes: number | null }) => {
      const res = await api.post<{ entry: RepairWorkLogEntry }>(`/repairs/${repair.id}/work-log`, body)
      const failed = pending.enabled && pending.files.length > 0
        ? await pending.upload(`/repairs/${repair.id}/attachments`, { work_log_entry_id: String(res.entry.id) })
        : []
      return failed
    },
    onSuccess: async (failed) => {
      setLoggedOn(todayISO())
      setHours('')
      setMinutes('')
      setNote('')
      setLocal({})
      setPickError(null)
      pending.setFiles([])
      setFailedUploads(failed)
      await invalidateRepairs(qc, repair.id)
    },
  })

  const remove = useMutation({
    mutationFn: (id: number) => api.del(`/repair-work-log/${id}`),
    onSuccess: async () => {
      if (deleting?.id === addingPhotosFor) setAddingPhotosFor(null)
      setDeleting(null)
      await invalidateRepairs(qc, repair.id)
    },
  })

  const addFe = { ...fieldErrors(add.error), ...local }
  const addBusy = add.isPending || pending.progress !== null
  const maxBytes = instance.max_upload_mb * 1024 * 1024

  const addPendingFiles = (picked: File[]) => {
    const tooLarge = picked.filter((f) => f.size > maxBytes)
    setPickError(
      tooLarge.length > 0
        ? tooLarge.map((f) => t('common:attachments.tooLarge', { name: f.name, mb: instance.max_upload_mb })).join(' ')
        : null,
    )
    const same = (a: File, b: File) => a.name === b.name && a.size === b.size && a.lastModified === b.lastModified
    pending.setFiles((prev) => [...prev, ...picked.filter((f) => f.size <= maxBytes && !prev.some((p) => same(p, f)))])
  }

  const handleAdd = () => {
    setFailedUploads([])
    const parsed = parseDurationInputs(hours, minutes)
    if (parsed.error) {
      setLocal({ duration_minutes: parsed.error })
      return
    }
    setLocal({})
    add.mutate({ logged_on: loggedOn, note, duration_minutes: parsed.minutes })
  }

  const headerActions = (repair.work_log.length > 0 || repair.total_minutes > 0) ? (
    <div className="flex items-center gap-2">
      {repair.work_log.length > 0 && (
        <span className="text-xs text-zinc-400">{t('workLog.entryCount', { count: repair.work_log.length })}</span>
      )}
      {repair.total_minutes > 0 && (
        <Badge>
          <Clock size={12} aria-hidden />
          <span className="tabular-nums">{fmt.duration(repair.total_minutes)}</span>
        </Badge>
      )}
    </div>
  ) : undefined

  const deletingPhotos = deleting ? repair.attachments.filter((a) => a.work_log_entry_id === deleting.id) : []

  return (
    <Card title={t('sections.workLog')} actions={headerActions}>
      {repair.work_log.length === 0 ? (
        <p className="text-sm text-zinc-400">{t('workLog.empty')}</p>
      ) : (
        <ul className="space-y-4">
          {repair.work_log.map((entry) => {
            const entryPhotos = seesAttachments ? repair.attachments.filter((a) => a.work_log_entry_id === entry.id) : []
            return (
              <li key={entry.id} className="space-y-2.5 rounded-md border border-zinc-800 bg-zinc-950 p-3">
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <div className="flex flex-wrap items-center gap-2">
                    <span className="text-sm font-medium tabular-nums text-zinc-100">{fmt.date(entry.logged_on)}</span>
                    {entry.duration_minutes != null && (
                      <Badge tone="zinc">
                        <Clock size={12} aria-hidden />
                        <span className="tabular-nums">{fmt.duration(entry.duration_minutes)}</span>
                      </Badge>
                    )}
                  </div>
                  {canEdit && (
                    <div className="flex items-center gap-1">
                      {seesAttachments && (
                        <Button
                          size="sm"
                          variant="ghost"
                          aria-expanded={addingPhotosFor === entry.id}
                          onClick={() => { setAddingPhotosFor((cur) => (cur === entry.id ? null : entry.id)) }}
                        >
                          <ImagePlus size={14} />
                          {t('workLog.addPhotos')}
                        </Button>
                      )}
                      <IconButton aria-label={t('common:actions.edit')} onClick={() => { setEditing(entry) }}>
                        <Pencil size={14} />
                      </IconButton>
                      <IconButton aria-label={t('common:actions.delete')} onClick={() => { setDeleting(entry) }}>
                        <Trash2 size={14} />
                      </IconButton>
                    </div>
                  )}
                </div>
                {seesNotes ? (
                  <RichText text={entry.note} className="text-sm text-zinc-200" />
                ) : (
                  <p className="text-xs italic text-zinc-500">{t('workLog.noteHidden')}</p>
                )}
                {seesAttachments && entryPhotos.length > 0 && (
                  <AttachmentGallery items={entryPhotos} onChanged={refresh} readOnly={!canEdit} />
                )}
                {canEdit && seesAttachments && addingPhotosFor === entry.id && (
                  <FileDrop
                    path={`/repairs/${repair.id}/attachments`}
                    fields={{ work_log_entry_id: String(entry.id) }}
                    onUploaded={refresh}
                    compact
                  />
                )}
              </li>
            )
          })}
        </ul>
      )}

      {canEdit && seesNotes && (
        <form
          onSubmit={(e) => {
            e.preventDefault()
            handleAdd()
          }}
          className="mt-4 space-y-3 border-t border-zinc-800 pt-4"
          noValidate
        >
          <h3 className="text-sm font-semibold text-zinc-200">{t('workLog.addHeading')}</h3>
          {add.isError && Object.keys(fieldErrors(add.error)).length === 0 && (
            <ErrorBanner message={errorText(add.error)} />
          )}
          <FailedUploads failed={failedUploads} />
          <div className="form-grid grid grid-cols-1 gap-4 sm:grid-cols-2">
            <DateField label={t('workLog.date')} value={loggedOn} onChange={setLoggedOn} error={addFe.logged_on} />
            <DurationFields
              hours={hours}
              minutes={minutes}
              onHoursChange={setHours}
              onMinutesChange={setMinutes}
              error={addFe.duration_minutes}
            />
          </div>
          <TextAreaField
            label={t('workLog.note')}
            placeholder={t('workLog.notePlaceholder')}
            value={note}
            onChange={setNote}
            error={addFe.note}
            hint={markdownHint}
            rows={3}
          />
          {pending.enabled && (
            <div className="space-y-2">
              <span className="block text-sm font-medium text-zinc-300">
                {t('workLog.photos')}{' '}
                <span className="ml-0.5 font-normal text-zinc-400">({t('common:state.optional')})</span>
              </span>
              {pending.files.length > 0 && (
                <ul className="space-y-2" aria-label={t('common:attachments.pending')}>
                  {pending.files.map((f, i) => (
                    <li
                      key={`${f.name}-${String(f.size)}-${String(f.lastModified)}`}
                      className="flex items-center gap-3 rounded-md border border-zinc-800 bg-zinc-950 px-3 py-2 text-sm"
                    >
                      <FileText size={16} className="shrink-0 text-zinc-400" aria-hidden />
                      <span className="min-w-0 flex-1 truncate">{f.name}</span>
                      <span className="shrink-0 text-xs text-zinc-400">
                        {pending.progress?.index === i
                          ? t('common:attachments.uploading', { percent: Math.round(pending.progress.fraction * 100) })
                          : sizeLabel(f.size, fmt)}
                      </span>
                      <IconButton
                        aria-label={t('common:attachments.removePending', { name: f.name })}
                        disabled={pending.progress !== null}
                        onClick={() => { pending.setFiles((prev) => prev.filter((x) => x !== f)) }}
                      >
                        <X size={15} />
                      </IconButton>
                    </li>
                  ))}
                </ul>
              )}
              <DropZone compact onFiles={addPendingFiles} progress={pending.progress?.fraction ?? null} />
              <p className="text-xs text-zinc-400">{t('workLog.photosHint')}</p>
              {pickError && <ErrorBanner message={pickError} />}
            </div>
          )}
          <div className="flex justify-end">
            <Button type="submit" variant="primary" disabled={addBusy}>
              <Plus size={15} />
              {addBusy ? t('common:actions.saving') : t('workLog.add')}
            </Button>
          </div>
        </form>
      )}

      {editing !== null && (
        <EditWorkLogDialog
          repairId={repair.id}
          entry={editing}
          seesNotes={seesNotes}
          onClose={() => { setEditing(null) }}
        />
      )}

      <ConfirmDialog
        open={deleting !== null}
        title={t('workLog.deleteTitle')}
        body={
          deleting ? (
            deletingPhotos.length > 0 ? (
              <>
                <p>{t('workLog.deleteBody', { date: fmt.date(deleting.logged_on) })}</p>
                <p className="mt-2 text-zinc-400">{t('workLog.deleteKeepPhotos')}</p>
              </>
            ) : (
              t('workLog.deleteBody', { date: fmt.date(deleting.logged_on) })
            )
          ) : ''
        }
        confirmLabel={t('common:actions.delete')}
        danger
        busy={remove.isPending}
        error={remove.isError ? errorText(remove.error) : undefined}
        onConfirm={() => { if (deleting) remove.mutate(deleting.id) }}
        onClose={() => { setDeleting(null); remove.reset() }}
      />
    </Card>
  )
}

function DurationFields({
  hours,
  minutes,
  onHoursChange,
  onMinutesChange,
  error,
}: {
  hours: string
  minutes: string
  onHoursChange: (value: string) => void
  onMinutesChange: (value: string) => void
  error?: string | undefined
}) {
  const id = useId()
  const { t } = useTranslation(['repairs', 'errors', 'common'])
  const descId = `${id}-desc`
  const message = error ? t(error, { ns: 'errors', defaultValue: error }) : undefined

  return (
    <div className="field flex flex-col gap-1.5">
      <span className="block text-sm font-medium text-zinc-300">
        {t('workLog.timeSpent')}{' '}
        <span className="ml-0.5 font-normal text-zinc-400">({t('common:state.optional')})</span>
      </span>
      <div className="flex items-center gap-2">
        <div className="flex items-center gap-1.5">
          <input
            type="text"
            inputMode="numeric"
            aria-label={t('workLog.hours')}
            aria-invalid={!!error}
            aria-describedby={descId}
            placeholder="0"
            value={hours}
            onChange={(e) => { onHoursChange(e.target.value) }}
            className={`${inputClass} w-20 text-right tabular-nums`}
          />
          <span className="text-sm text-zinc-400" aria-hidden>{t('workLog.hoursShort')}</span>
        </div>
        <div className="flex items-center gap-1.5">
          <input
            type="text"
            inputMode="numeric"
            aria-label={t('workLog.minutes')}
            aria-invalid={!!error}
            aria-describedby={descId}
            placeholder="0"
            value={minutes}
            onChange={(e) => { onMinutesChange(e.target.value) }}
            className={`${inputClass} w-20 text-right tabular-nums`}
          />
          <span className="text-sm text-zinc-400" aria-hidden>{t('workLog.minutesShort')}</span>
        </div>
      </div>
      <p id={descId} className={`text-xs ${message ? 'text-red-400' : 'text-zinc-400'}`}>
        {message ?? t('workLog.timeHint')}
      </p>
    </div>
  )
}

function EditWorkLogDialog({
  repairId,
  entry,
  seesNotes,
  onClose,
}: {
  repairId: number
  entry: RepairWorkLogEntry
  seesNotes: boolean
  onClose: () => void
}) {
  const { t } = useTranslation('repairs')
  const markdownHint = useMarkdownHint()
  const qc = useQueryClient()
  const errorText = useErrorText()

  const [loggedOn, setLoggedOn] = useState(entry.logged_on)
  const [hours, setHours] = useState(entry.duration_minutes != null ? String(Math.floor(entry.duration_minutes / 60)) : '')
  const [minutes, setMinutes] = useState(entry.duration_minutes != null ? String(entry.duration_minutes % 60) : '')
  const [note, setNote] = useState(entry.note)
  const [local, setLocal] = useState<Record<string, string>>({})

  const save = useMutation({
    mutationFn: (body: Record<string, unknown>) => api.patch(`/repair-work-log/${entry.id}`, body),
    onSuccess: async () => {
      await invalidateRepairs(qc, repairId)
      onClose()
    },
  })

  const fe = { ...fieldErrors(save.error), ...local }

  const submit = () => {
    const parsed = parseDurationInputs(hours, minutes)
    if (parsed.error) {
      setLocal({ duration_minutes: parsed.error })
      return
    }
    setLocal({})
    save.mutate({
      logged_on: loggedOn,
      duration_minutes: parsed.minutes,
      ...(seesNotes ? { note } : {}),
    })
  }

  return (
    <Dialog
      open
      wide
      onClose={onClose}
      title={t('workLog.editTitle')}
      footer={
        <>
          <Button onClick={onClose}>{t('common:actions.cancel')}</Button>
          <Button variant="primary" onClick={submit} disabled={save.isPending}>
            {t('common:actions.save')}
          </Button>
        </>
      }
    >
      <div className="space-y-4">
        {save.isError && Object.keys(fieldErrors(save.error)).length === 0 && (
          <ErrorBanner message={errorText(save.error)} />
        )}
        <div className="form-grid grid grid-cols-1 gap-4 sm:grid-cols-2">
          <DateField label={t('workLog.date')} value={loggedOn} onChange={setLoggedOn} error={fe.logged_on} />
          <DurationFields
            hours={hours}
            minutes={minutes}
            onHoursChange={setHours}
            onMinutesChange={setMinutes}
            error={fe.duration_minutes}
          />
        </div>
        {seesNotes && (
          <TextAreaField
            label={t('workLog.note')}
            placeholder={t('workLog.notePlaceholder')}
            value={note}
            onChange={setNote}
            error={fe.note}
            hint={markdownHint}
            rows={4}
          />
        )}
      </div>
    </Dialog>
  )
}
