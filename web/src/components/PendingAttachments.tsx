import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { FileText, X } from 'lucide-react'
import { api } from '../lib/api'
import { useErrorText } from '../lib/errors'
import { sizeLabel } from '../lib/files'
import { useCan } from '../lib/permissions'
import { useFormat } from '../lib/useFormat'
import { useSession } from '../app/session'
import { IconButton } from './Button'
import { DropZone } from './FileDrop'
import { Card, ErrorBanner, Notice } from './ui'

/** A file that could not be uploaded after its record was saved, with the reason. */
export interface FailedUpload {
  name: string
  error: string
}

interface Progress {
  index: number
  fraction: number
}

/**
 * Files chosen in a form before its record exists (#90). They are uploaded
 * after the record is saved, so a failed upload never loses the record.
 */
export function usePendingAttachments() {
  const { instance } = useSession()
  const errorText = useErrorText()
  // Uploads are off in the demo; the record's page says so when tried there.
  const enabled = useCan('attachments.view') && !instance.demo_mode
  const [files, setFiles] = useState<File[]>([])
  const [progress, setProgress] = useState<Progress | null>(null)

  /** Uploads the queued files one by one and returns the ones that failed. */
  const upload = async (path: string, fields: Record<string, string> = {}): Promise<FailedUpload[]> => {
    const failed: FailedUpload[] = []
    for (const [index, file] of files.entries()) {
      setProgress({ index, fraction: 0 })
      try {
        await api.upload('POST', path, file, fields, (fraction) => { setProgress({ index, fraction }) })
      } catch (err) {
        failed.push({ name: file.name, error: errorText(err) })
      }
    }
    setProgress(null)
    return failed
  }

  return { enabled, files, setFiles, progress, upload }
}

type Pending = ReturnType<typeof usePendingAttachments>

/** The attachments card of a form for a new record; title and hint match the record's page. */
export function PendingAttachments({ pending, title, hint }: { pending: Pending; title?: string; hint?: string }) {
  const { t } = useTranslation()
  const { instance } = useSession()
  const fmt = useFormat()
  const [error, setError] = useState<string | null>(null)
  const { files, setFiles, progress } = pending
  const maxBytes = instance.max_upload_mb * 1024 * 1024

  const add = (picked: File[]) => {
    const tooLarge = picked.filter((f) => f.size > maxBytes)
    setError(tooLarge.length > 0 ? tooLarge.map((f) => t('attachments.tooLarge', { name: f.name, mb: instance.max_upload_mb })).join(' ') : null)
    const same = (a: File, b: File) => a.name === b.name && a.size === b.size && a.lastModified === b.lastModified
    setFiles((prev) => [...prev, ...picked.filter((f) => f.size <= maxBytes && !prev.some((p) => same(p, f)))])
  }

  return (
    <Card title={title ?? t('repairs:sections.attachments')}>
      <div className="space-y-3">
        {hint && <p className="text-sm text-zinc-400">{hint}</p>}
        {files.length > 0 && (
          <ul className="space-y-2" aria-label={t('attachments.pending')}>
            {files.map((f, i) => (
              <li key={`${f.name}-${String(f.size)}-${String(f.lastModified)}`} className="flex items-center gap-3 rounded-md border border-zinc-800 bg-zinc-950 px-3 py-2 text-sm">
                <FileText size={16} className="shrink-0 text-zinc-400" aria-hidden />
                <span className="min-w-0 flex-1 truncate">{f.name}</span>
                <span className="shrink-0 text-xs text-zinc-400">
                  {progress?.index === i ? t('attachments.uploading', { percent: Math.round(progress.fraction * 100) }) : sizeLabel(f.size, fmt)}
                </span>
                <IconButton
                  aria-label={t('attachments.removePending', { name: f.name })}
                  disabled={progress !== null}
                  onClick={() => { setFiles((prev) => prev.filter((x) => x !== f)) }}
                >
                  <X size={15} />
                </IconButton>
              </li>
            ))}
          </ul>
        )}
        <DropZone onFiles={add} progress={progress?.fraction ?? null} />
        <p className="text-xs text-zinc-400">{t('attachments.pendingHint')}</p>
        {error && <ErrorBanner message={error} />}
      </div>
    </Card>
  )
}

/** Names the files that could not be uploaded after the record was saved. */
export function FailedUploads({ failed }: { failed: FailedUpload[] }) {
  const { t } = useTranslation()
  return (
    <>
      {failed.map((f) => (
        <Notice key={f.name} tone="amber">{t('attachments.uploadFailed', { name: f.name, reason: f.error })}</Notice>
      ))}
    </>
  )
}
