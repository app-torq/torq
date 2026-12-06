import { useRef, useState, type DragEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { Upload } from 'lucide-react'
import { api } from '../lib/api'
import { useErrorText } from '../lib/errors'
import { useSession } from '../app/session'
import type { Attachment } from '../lib/types'
import { ErrorBanner } from './ui'

interface Props {
  /** API path, e.g. /repairs/3/attachments */
  path: string
  method?: 'POST' | 'PUT'
  fields?: Record<string, string>
  imagesOnly?: boolean | undefined
  /** Also accept ZIP archives (spec entries only). */
  allowZip?: boolean | undefined
  multiple?: boolean
  onUploaded: (a: Attachment | undefined) => void
  compact?: boolean | undefined
}

const ACCEPT_ALL = 'image/jpeg,image/png,image/webp,image/heic,image/heif,.heic,.heif,application/pdf'
const ACCEPT_ZIP = `${ACCEPT_ALL},.zip,application/zip,application/x-zip-compressed`
const ACCEPT_IMAGES = 'image/jpeg,image/png,image/webp,image/heic,image/heif,.heic,.heif'

/** Drag-and-drop or picker upload with size pre-check and progress (research R18). */
export function FileDrop({ path, method = 'POST', fields, imagesOnly, allowZip, multiple = true, onUploaded, compact }: Props) {
  const { t } = useTranslation()
  const { instance } = useSession()
  const errorText = useErrorText()
  const [progress, setProgress] = useState<number | null>(null)
  const [error, setError] = useState<string | null>(null)
  const maxBytes = instance.max_upload_mb * 1024 * 1024

  const send = async (files: File[]) => {
    setError(null)
    for (const file of files) {
      if (file.size > maxBytes) {
        setError(t('attachments.tooLarge', { name: file.name, mb: instance.max_upload_mb }))
        continue
      }
      try {
        setProgress(0)
        const res = await api.upload<{ attachment?: Attachment }>(method, path, file, fields ?? {}, setProgress)
        onUploaded(res.attachment)
      } catch (err) {
        setError(errorText(err))
      } finally {
        setProgress(null)
      }
    }
  }

  return (
    <div className="space-y-2">
      <DropZone
        multiple={multiple}
        imagesOnly={imagesOnly}
        allowZip={allowZip}
        compact={compact}
        progress={progress}
        onFiles={(files) => void send(files)}
      />
      {error && <ErrorBanner message={error} />}
    </div>
  )
}

interface DropZoneProps {
  onFiles: (files: File[]) => void
  multiple?: boolean
  imagesOnly?: boolean | undefined
  /** Also accept ZIP archives; imagesOnly takes precedence. */
  allowZip?: boolean | undefined
  compact?: boolean | undefined
  /** Upload progress 0–1, or null when idle. */
  progress?: number | null
}

/** The drop area and file picker of FileDrop, for callers that handle the files themselves. */
export function DropZone({ onFiles, multiple = true, imagesOnly, allowZip, compact, progress = null }: DropZoneProps) {
  const { t } = useTranslation()
  const { instance } = useSession()
  const input = useRef<HTMLInputElement>(null)
  const [over, setOver] = useState(false)

  const onDrop = (e: DragEvent) => {
    e.preventDefault()
    setOver(false)
    onFiles(Array.from(e.dataTransfer.files).slice(0, multiple ? undefined : 1))
  }

  return (
    <>
      <button
        type="button"
        onClick={() => input.current?.click()}
        onDragOver={(e) => { e.preventDefault(); setOver(true) }}
        onDragLeave={() => { setOver(false) }}
        onDrop={onDrop}
        disabled={progress !== null}
        className={`focus-ring flex w-full flex-col items-center justify-center gap-1 rounded-lg border border-dashed px-4 text-sm transition-colors ${compact ? 'py-3' : 'py-6'} ${over ? 'border-sky-400 bg-sky-500/10 text-sky-200' : 'border-zinc-700 text-zinc-400 hover:border-zinc-600 hover:text-zinc-200'}`}
      >
        <Upload size={18} />
        {progress === null ? t('attachments.drop') : t('attachments.uploading', { percent: Math.round(progress * 100) })}
        {!compact && <span className="text-xs text-zinc-400">{t(allowZip && !imagesOnly ? 'attachments.typesWithZip' : 'attachments.types', { mb: instance.max_upload_mb })}</span>}
        {progress !== null && (
          <span className="mt-1 h-1 w-40 overflow-hidden rounded bg-zinc-800">
            <span className="block h-full bg-sky-400" style={{ width: `${Math.round(progress * 100)}%` }} />
          </span>
        )}
      </button>
      <input
        ref={input}
        type="file"
        hidden
        multiple={multiple}
        accept={imagesOnly ? ACCEPT_IMAGES : allowZip ? ACCEPT_ZIP : ACCEPT_ALL}
        onChange={(e) => {
          const files = Array.from(e.target.files ?? [])
          e.target.value = ''
          onFiles(files)
        }}
      />
    </>
  )
}
