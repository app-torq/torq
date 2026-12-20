import { useId, useRef, useState, type DragEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { Upload } from 'lucide-react'

export const MAX_IMPORT_BYTES = 10 * 1024 * 1024

export async function readFileText(file: File): Promise<string> {
  if (typeof file.text === 'function') {
    return file.text()
  }
  return new Promise((resolve, reject) => {
    const reader = new FileReader()
    reader.onload = () => {
      resolve(typeof reader.result === 'string' ? reader.result : '')
    }
    reader.onerror = () => {
      reject(reader.error ?? new Error('read failed'))
    }
    reader.readAsText(file)
  })
}

interface ImportFilePickerProps {
  accept: string
  fileName: string | null
  disabled?: boolean
  /** Extra line under the size limit, e.g. which files the flow accepts. */
  hint?: string
  onFile: (file: File) => void
}

export function ImportFilePicker({ accept, fileName, disabled = false, hint, onFile }: ImportFilePickerProps) {
  const { t } = useTranslation('importer')
  const inputId = useId()
  const inputRef = useRef<HTMLInputElement>(null)
  const [over, setOver] = useState(false)

  const handleFiles = (files: FileList | null) => {
    const file = files?.[0]
    if (file) onFile(file)
  }

  const onDrop = (e: DragEvent) => {
    e.preventDefault()
    setOver(false)
    if (disabled) return
    handleFiles(e.dataTransfer.files)
  }

  return (
    <div className="space-y-1.5">
      <label htmlFor={inputId} className="block text-sm font-medium text-zinc-300">
        {t('upload.label')}
      </label>
      <div
        onDragOver={(e) => {
          e.preventDefault()
          if (!disabled) setOver(true)
        }}
        onDragLeave={() => { setOver(false) }}
        onDrop={onDrop}
        className={`flex flex-col items-center justify-center gap-1.5 rounded-lg border border-dashed px-4 py-6 text-center text-sm transition-colors ${
          over
            ? 'border-sky-400 bg-sky-500/10 text-sky-200'
            : 'border-zinc-700 bg-zinc-950/60 text-zinc-400 hover:border-zinc-600'
        }`}
      >
        <Upload size={20} className="text-zinc-400" aria-hidden />
        <p className="text-zinc-300">{t('upload.dropHint')}</p>
        <div className="flex flex-wrap items-center justify-center gap-2">
          <button
            type="button"
            disabled={disabled}
            onClick={() => inputRef.current?.click()}
            className="focus-ring inline-flex h-8 items-center rounded-md border border-zinc-700 bg-zinc-900 px-3 text-xs font-medium text-zinc-100 hover:bg-zinc-800 disabled:cursor-not-allowed disabled:opacity-50"
          >
            {t('upload.choose')}
          </button>
          <span className="text-xs text-zinc-400">{t('upload.maxSize')}</span>
        </div>
        {hint && <p className="text-xs text-zinc-400">{hint}</p>}
        {fileName && (
          <p className="mt-1 text-xs font-medium text-sky-300">{t('upload.selected', { name: fileName })}</p>
        )}
        <input
          id={inputId}
          ref={inputRef}
          type="file"
          accept={accept}
          disabled={disabled}
          className="sr-only"
          onChange={(e) => {
            handleFiles(e.target.files)
            e.target.value = ''
          }}
        />
      </div>
    </div>
  )
}
