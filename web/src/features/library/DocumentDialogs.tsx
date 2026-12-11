import { useState, type SubmitEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useSession } from '../../app/session'
import { Button } from '../../components/Button'
import { Dialog } from '../../components/Dialog'
import { Field, SelectField, TextAreaField, TextField, inputBaseClass } from '../../components/Field'
import { ApiError, api } from '../../lib/api'
import { useErrorText } from '../../lib/errors'
import { canOn, useCan } from '../../lib/permissions'
import { queryKeys } from '../../lib/queryKeys'
import { vehicleName, type LibraryDocument } from '../../lib/types'
import { useVehicles } from '../vehicles/hooks'

/** Select value for a general document (all vehicles). */
const GENERAL = ''

/**
 * Where the user may put a document: active vehicles with library.write, and
 * "All vehicles" with library.manage. keep stays listed (the document's
 * current place, e.g. an archived vehicle).
 */
export function useLibraryTargets(keep?: number | null) {
  const { t } = useTranslation('library')
  const vehicles = useVehicles('all')
  const manage = useCan('library.manage')
  const options: { value: string; label: string }[] = []
  if (manage || keep === null) options.push({ value: GENERAL, label: t('allVehicles') })
  for (const v of vehicles.data?.items ?? []) {
    if ((!v.archived && canOn(v, 'library.write')) || v.id === keep) options.push({ value: String(v.id), label: vehicleName(v) })
  }
  return { options, loading: vehicles.isPending }
}

function titleFromFileName(name: string): string {
  return name.replace(/\.pdf$/i, '')
}

interface UploadDialogProps {
  open: boolean
  onClose: () => void
  /** Preselected target: a vehicle ID as a string, or '' for all vehicles. */
  initialTarget?: string
}

/** Uploads one PDF to the library. */
export function UploadDialog(props: UploadDialogProps) {
  // Remount on open so a new upload starts empty.
  return <UploadDialogInner key={props.open ? 'open' : 'closed'} {...props} />
}

function UploadDialogInner({ open, onClose, initialTarget }: UploadDialogProps) {
  const { t } = useTranslation(['library', 'common'])
  const errorText = useErrorText()
  const { instance } = useSession()
  const qc = useQueryClient()
  const targets = useLibraryTargets()
  const [file, setFile] = useState<File | null>(null)
  const [title, setTitle] = useState('')
  const [note, setNote] = useState('')
  const [target, setTarget] = useState<string | null>(null)
  const [progress, setProgress] = useState<number | null>(null)
  const [error, setError] = useState<unknown>(null)
  const [noFile, setNoFile] = useState(false)

  const maxMb = instance.library_max_upload_mb
  const fallbackTarget = targets.options.some((o) => o.value === initialTarget) ? initialTarget : targets.options[0]?.value
  const chosen = target ?? fallbackTarget ?? GENERAL

  const upload = useMutation({
    mutationFn: (f: File) =>
      api.upload<{ document: LibraryDocument }>('POST', '/library/documents', f, { title: title.trim(), note, vehicle_id: chosen }, (p) => { setProgress(p) }),
    onSuccess: async () => {
      await qc.invalidateQueries({ queryKey: queryKeys.library })
      onClose()
    },
    onError: (err) => {
      setProgress(null)
      setError(err)
    },
  })

  const pick = (f: File | null) => {
    setError(null)
    setNoFile(false)
    setFile(f)
    if (f && !title.trim()) setTitle(titleFromFileName(f.name))
    if (f && f.size > maxMb * 1024 * 1024) setError(new ApiError(413, { code: 'library.too_large', params: { max_mb: maxMb } }))
  }

  const submit = (e: SubmitEvent) => {
    e.preventDefault()
    if (!file) {
      setNoFile(true)
      return
    }
    if (file.size > maxMb * 1024 * 1024) return
    setError(null)
    setProgress(0)
    upload.mutate(file)
  }

  const fieldError = error instanceof ApiError && error.code === 'validation.failed' ? error.fields : {}
  const hasFieldError = Object.keys(fieldError).length > 0
  const message = noFile ? t('upload.noFile') : error && !hasFieldError ? errorText(error) : null

  return (
    <Dialog
      open={open}
      onClose={onClose}
      title={t('upload.title')}
      footer={
        <>
          <Button onClick={onClose}>{t('common:actions.cancel')}</Button>
          <Button variant="primary" type="submit" form="library-upload" disabled={upload.isPending}>
            {t('upload.submit')}
          </Button>
        </>
      }
    >
      <form id="library-upload" className="space-y-4" onSubmit={submit} noValidate>
        <Field label={t('form.file')} hint={t('form.maxSize', { max_mb: maxMb })}>
          {(a) => (
            <input
              {...a}
              type="file"
              accept="application/pdf,.pdf"
              className={`${inputBaseClass} file:mr-3 file:rounded file:border-0 file:bg-zinc-800 file:px-2 file:py-1 file:text-zinc-100`}
              onChange={(e) => { pick(e.target.files?.[0] ?? null) }}
            />
          )}
        </Field>
        <TextField label={t('form.title')} value={title} onChange={setTitle} maxLength={200} error={fieldError.title} />
        <SelectField label={t('form.vehicle')} value={chosen} onChange={setTarget} options={targets.options} error={fieldError.vehicle_id} />
        <TextAreaField label={t('form.note')} value={note} onChange={setNote} optional rows={3} maxLength={2000} error={fieldError.note} />
        {progress !== null && <progress className="h-2 w-full accent-sky-500" value={progress} max={1} aria-label={t('form.progress')} />}
        {message && <p role="alert" className="text-sm text-red-400">{message}</p>}
      </form>
    </Dialog>
  )
}

interface EditDialogProps {
  doc: LibraryDocument | null
  onClose: () => void
}

/** Changes a document's title, note and vehicle. */
export function EditDocumentDialog({ doc, onClose }: EditDialogProps) {
  return <EditDocumentDialogInner key={doc?.id ?? 'closed'} doc={doc} onClose={onClose} />
}

function EditDocumentDialogInner({ doc, onClose }: EditDialogProps) {
  const { t } = useTranslation(['library', 'common'])
  const errorText = useErrorText()
  const qc = useQueryClient()
  const targets = useLibraryTargets(doc?.vehicle_id ?? null)
  const [title, setTitle] = useState(doc?.title ?? '')
  const [note, setNote] = useState(doc?.note ?? '')
  const [target, setTarget] = useState(doc?.vehicle_id == null ? GENERAL : String(doc.vehicle_id))

  const save = useMutation({
    mutationFn: (id: number) =>
      api.patch<{ document: LibraryDocument }>(`/library/documents/${String(id)}`, {
        title: title.trim(),
        note,
        vehicle_id: target === GENERAL ? null : Number(target),
      }),
    onSuccess: async () => {
      await qc.invalidateQueries({ queryKey: queryKeys.library })
      onClose()
    },
  })

  const fieldError = save.error instanceof ApiError && save.error.code === 'validation.failed' ? save.error.fields : {}

  return (
    <Dialog
      open={doc !== null}
      onClose={onClose}
      title={t('edit.title')}
      footer={
        <>
          <Button onClick={onClose}>{t('common:actions.cancel')}</Button>
          <Button variant="primary" type="submit" form="library-edit" disabled={save.isPending}>
            {t('edit.submit')}
          </Button>
        </>
      }
    >
      <form
        id="library-edit"
        className="space-y-4"
        noValidate
        onSubmit={(e) => {
          e.preventDefault()
          if (doc) save.mutate(doc.id)
        }}
      >
        <TextField label={t('form.title')} value={title} onChange={setTitle} maxLength={200} error={fieldError.title} />
        <SelectField label={t('form.vehicle')} value={target} onChange={setTarget} options={targets.options} error={fieldError.vehicle_id} />
        <TextAreaField label={t('form.note')} value={note} onChange={setNote} optional rows={3} maxLength={2000} error={fieldError.note} />
        {save.isError && !Object.keys(fieldError).length && <p role="alert" className="text-sm text-red-400">{errorText(save.error)}</p>}
      </form>
    </Dialog>
  )
}
