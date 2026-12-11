import { useEffect, useRef, useState } from 'react'
import { Link } from 'react-router'
import { useTranslation } from 'react-i18next'
import { useQueryClient } from '@tanstack/react-query'
import { ArrowUp, CheckCircle2, ChevronRight, CircleAlert, FileText, Folder, Loader2 } from 'lucide-react'
import { useSession } from '../../app/session'
import { Button } from '../../components/Button'
import { Dialog } from '../../components/Dialog'
import { SelectField } from '../../components/Field'
import { ErrorBanner, Loading, Notice } from '../../components/ui'
import { isApiError } from '../../lib/api'
import { useErrorText } from '../../lib/errors'
import { sizeLabel } from '../../lib/files'
import { queryKeys } from '../../lib/queryKeys'
import { useFormat } from '../../lib/useFormat'
import type { WebdavEntry } from '../../lib/types'
import { useLibraryTargets } from './DocumentDialogs'
import { importWebdavFile, useWebdavCredentials, useWebdavFiles } from './hooks'

const settingsPath = '/settings/security'
const linkClass = 'focus-ring rounded text-sky-300 underline hover:text-sky-200'

type ImportState = 'pending' | 'importing' | 'done' | 'failed'

interface ImportRow {
  entry: WebdavEntry
  state: ImportState
  error?: unknown
}

interface Props {
  open: boolean
  onClose: () => void
  /** Preselected target: a vehicle ID as a string, or '' for all vehicles. */
  initialTarget?: string
}

/** Browses the user's WebDAV account and imports the PDFs they tick (#170). */
export function WebdavImportDialog(props: Props) {
  // Remount on open so each import starts at the root with nothing selected.
  return <Inner key={props.open ? 'open' : 'closed'} {...props} />
}

function Inner({ open, onClose, initialTarget }: Props) {
  const { t } = useTranslation(['library', 'common'])
  const errorText = useErrorText()
  const { instance } = useSession()
  const qc = useQueryClient()
  const targets = useLibraryTargets()
  const label = instance.webdav?.label ?? ''
  const creds = useWebdavCredentials(open)
  const configured = creds.data?.configured ?? false
  const [path, setPath] = useState('')
  // The selection belongs to the folder on screen; moving to another folder clears it.
  const [selected, setSelected] = useState<ReadonlySet<string>>(new Set())
  const [target, setTarget] = useState<string | null>(null)
  const [rows, setRows] = useState<ImportRow[] | null>(null)
  const [running, setRunning] = useState(false)
  const listing = useWebdavFiles(path, open && configured && rows === null)

  // Closing the dialog stops files that haven't started yet.
  const closed = useRef(false)
  useEffect(() => {
    closed.current = false
    return () => { closed.current = true }
  }, [])

  const fallbackTarget = targets.options.some((o) => o.value === initialTarget) ? initialTarget : targets.options[0]?.value
  const chosen = target ?? fallbackTarget ?? ''

  const go = (next: string) => {
    setPath(next)
    setSelected(new Set())
  }
  const toggle = (p: string) => {
    setSelected((prev) => {
      const next = new Set(prev)
      if (next.has(p)) next.delete(p)
      else next.add(p)
      return next
    })
  }

  const files = (listing.data?.items ?? []).filter((e) => e.type !== 'folder')
  const folders = (listing.data?.items ?? []).filter((e) => e.type === 'folder')
  const picked = files.filter((e) => selected.has(e.path))

  const runImport = async () => {
    const vehicleId = chosen === '' ? null : Number(chosen)
    const list: ImportRow[] = picked.map((entry) => ({ entry, state: 'pending' }))
    setRows(list)
    setRunning(true)
    const update = (i: number, row: Partial<ImportRow>) => {
      setRows((prev) => prev?.map((r, j) => (j === i ? { ...r, ...row } : r)) ?? prev)
    }
    let imported = 0
    for (const [i, row] of list.entries()) {
      if (closed.current) break
      update(i, { state: 'importing' })
      try {
        await importWebdavFile(row.entry.path, vehicleId)
        imported++
        update(i, { state: 'done' })
      } catch (err) {
        // One failed file doesn't stop the others.
        update(i, { state: 'failed', error: err })
      }
    }
    setRunning(false)
    if (imported > 0) await qc.invalidateQueries({ queryKey: queryKeys.library })
  }

  const segments = path ? path.split('/') : []
  const parent = segments.slice(0, -1).join('/')
  const done = rows?.filter((r) => r.state === 'done').length ?? 0

  const settingsLink = <Link to={settingsPath} className={linkClass}>{t('webdav.openSettings')}</Link>

  let body
  if (creds.isPending) body = <Loading />
  else if (creds.isError) body = <ErrorBanner message={errorText(creds.error)} onRetry={() => void creds.refetch()} />
  else if (!configured) {
    body = <Notice>{t('webdav.notConfigured', { name: label })} {settingsLink}</Notice>
  } else if (rows) {
    body = (
      <div className="space-y-3">
        {!running && (
          <Notice tone={done === rows.length ? 'emerald' : 'amber'}>
            {t('webdav.summary', { count: rows.length, done })}
          </Notice>
        )}
        <ul className="divide-y divide-zinc-800 rounded-md border border-zinc-800" aria-label={t('webdav.results')}>
          {rows.map((r) => (
            <li key={r.entry.path} className="flex items-start gap-2 px-3 py-2 text-sm" data-testid="webdav-result">
              <ResultIcon state={r.state} />
              <div className="min-w-0">
                <div className="break-words text-zinc-100">{r.entry.name}</div>
                <div className={`text-xs ${r.state === 'failed' ? 'text-red-400' : 'text-zinc-400'}`}>
                  {r.state === 'failed' ? errorText(r.error) : t(`webdav.state.${r.state}`)}
                </div>
              </div>
            </li>
          ))}
        </ul>
      </div>
    )
  } else {
    body = (
      <div className="space-y-4">
        <nav aria-label={t('webdav.breadcrumb')} className="flex flex-wrap items-center gap-1 text-sm">
          <Crumb label={label} current={segments.length === 0} onClick={() => { go('') }} />
          {segments.map((s, i) => (
            <span key={segments.slice(0, i + 1).join('/')} className="flex items-center gap-1">
              <ChevronRight size={14} className="text-zinc-500" aria-hidden />
              <Crumb label={s} current={i === segments.length - 1} onClick={() => { go(segments.slice(0, i + 1).join('/')) }} />
            </span>
          ))}
        </nav>
        {listing.isPending && <Loading />}
        {listing.isError && (
          isApiError(listing.error, 'webdav.credentials_invalid') || isApiError(listing.error, 'webdav.not_configured') ? (
            <ErrorBanner message={<>{errorText(listing.error)} {settingsLink}</>} />
          ) : (
            <ErrorBanner message={errorText(listing.error)} onRetry={() => void listing.refetch()} />
          )
        )}
        {listing.data && (
          <ul className="max-h-80 divide-y divide-zinc-800 overflow-y-auto rounded-md border border-zinc-800">
            {path && (
              <li>
                <button type="button" className="focus-ring flex w-full items-center gap-2 px-3 py-2 text-left text-sm text-zinc-300 hover:bg-zinc-800/60" onClick={() => { go(parent) }}>
                  <ArrowUp size={16} className="shrink-0 text-zinc-500" aria-hidden />
                  {t('webdav.up')}
                </button>
              </li>
            )}
            {folders.map((f) => (
              <li key={f.path}>
                <button type="button" className="focus-ring flex w-full items-center gap-2 px-3 py-2 text-left text-sm text-zinc-100 hover:bg-zinc-800/60" onClick={() => { go(f.path) }}>
                  <Folder size={16} className="shrink-0 text-sky-400" aria-hidden />
                  <span className="break-words">{f.name}</span>
                </button>
              </li>
            ))}
            {files.map((f) => <FileRow key={f.path} entry={f} checked={selected.has(f.path)} onToggle={() => { toggle(f.path) }} />)}
            {listing.data.items.length === 0 && <li className="px-3 py-2 text-sm text-zinc-400">{t('webdav.emptyFolder')}</li>}
          </ul>
        )}
        <SelectField label={t('form.vehicle')} value={chosen} onChange={setTarget} options={targets.options} />
      </div>
    )
  }

  const browsing = configured && rows === null
  const footer = browsing ? (
    <>
      <Button onClick={onClose}>{t('common:actions.cancel')}</Button>
      <Button variant="primary" disabled={picked.length === 0 || targets.options.length === 0} onClick={() => void runImport()}>
        {t('webdav.import', { count: picked.length })}
      </Button>
    </>
  ) : (
    <Button variant={rows && !running ? 'primary' : 'secondary'} onClick={onClose}>{t('common:actions.close')}</Button>
  )

  return (
    <Dialog open={open} onClose={onClose} title={t('webdav.title', { name: label })} footer={footer} wide>
      {body}
    </Dialog>
  )
}

function Crumb({ label, current, onClick }: { label: string; current: boolean; onClick: () => void }) {
  if (current) return <span aria-current="location" className="font-medium text-zinc-100">{label}</span>
  return <button type="button" className="focus-ring rounded text-sky-300 hover:text-sky-200" onClick={onClick}>{label}</button>
}

function FileRow({ entry, checked, onToggle }: { entry: WebdavEntry; checked: boolean; onToggle: () => void }) {
  const fmt = useFormat()
  const meta = [
    entry.size_bytes !== undefined ? sizeLabel(entry.size_bytes, fmt) : null,
    entry.modified_at ? fmt.dateTime(entry.modified_at) : null,
  ].filter((s): s is string => !!s)
  return (
    <li>
      <label className="flex cursor-pointer items-start gap-2 px-3 py-2 text-sm hover:bg-zinc-800/60">
        <input type="checkbox" className="mt-0.5 accent-sky-500" checked={checked} onChange={onToggle} />
        <FileText size={16} className="mt-0.5 shrink-0 text-zinc-500" aria-hidden />
        <span className="min-w-0">
          <span className="block break-words text-zinc-100">{entry.name}</span>
          {meta.length > 0 && <span className="block text-xs text-zinc-400">{meta.join(' · ')}</span>}
        </span>
      </label>
    </li>
  )
}

function ResultIcon({ state }: { state: ImportState }) {
  if (state === 'done') return <CheckCircle2 size={16} className="mt-0.5 shrink-0 text-emerald-400" aria-hidden />
  if (state === 'failed') return <CircleAlert size={16} className="mt-0.5 shrink-0 text-red-400" aria-hidden />
  if (state === 'importing') return <Loader2 size={16} className="mt-0.5 shrink-0 animate-spin text-sky-400" aria-hidden />
  return <FileText size={16} className="mt-0.5 shrink-0 text-zinc-500" aria-hidden />
}
