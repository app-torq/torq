import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Download } from 'lucide-react'
import { API_BASE, api, withQuery } from '../../lib/api'
import { queryKeys } from '../../lib/queryKeys'
import { useErrorText } from '../../lib/errors'
import { sizeLabel } from '../../lib/files'
import { useCan } from '../../lib/permissions'
import { useFormat } from '../../lib/useFormat'
import type { HandoverDocument, Vehicle } from '../../lib/types'
import { Button } from '../../components/Button'
import { Dialog } from '../../components/Dialog'
import { Checkbox } from '../../components/Field'
import { ErrorBanner, Loading, Notice } from '../../components/ui'

export interface HandoverDialogProps {
  open: boolean
  onClose: () => void
  vehicle: Vehicle
}

/** The package's sections in the order the dialog lists them, with their headings. */
const SECTIONS: { key: string; label: string }[] = [
  { key: 'service_logs', label: 'vehicles:tabs.service' },
  { key: 'repairs', label: 'vehicles:tabs.repairs' },
  { key: 'inspections', label: 'vehicles:tabs.inspections' },
  { key: 'specs', label: 'vehicles:tabs.specs' },
  { key: 'accessories', label: 'vehicles:tabs.accessories' },
  { key: 'tyres', label: 'vehicles:tabs.tyres' },
  { key: 'library', label: 'common:nav.library' },
]

const docKey = (d: HandoverDocument) => `${d.kind}:${String(d.id)}`

/** The download URL of the handover package with the chosen options and documents. */
export function handoverUrl(vehicleId: number, opts: { costs: boolean; notes: boolean; photo: boolean }, docs: HandoverDocument[]): string {
  const ids = (kind: string) => docs.filter((d) => d.kind === kind).map((d) => d.id).join(',')
  return API_BASE + withQuery(`/vehicles/${String(vehicleId)}/handover`, {
    include_costs: opts.costs,
    include_notes: opts.notes,
    include_photo: opts.photo,
    attachment_ids: ids('attachment'),
    library_document_ids: ids('library'),
  })
}

/** Picks options and documents for a vehicle's handover package and downloads it (#188). */
export function HandoverDialog(props: HandoverDialogProps) {
  // Remount on open so the selection starts empty.
  return props.open ? <HandoverDialogInner {...props} /> : null
}

function HandoverDialogInner({ open, onClose, vehicle }: HandoverDialogProps) {
  const { t } = useTranslation(['vehicles', 'reports', 'common'])
  const fmt = useFormat()
  const errorText = useErrorText()
  const seesCosts = useCan('costs.view')
  const seesNotes = useCan('notes.view')
  const hasPhoto = vehicle.avatar_url !== null
  const [costs, setCosts] = useState(true)
  const [notes, setNotes] = useState(true)
  const [photo, setPhoto] = useState(true)
  const [selected, setSelected] = useState<ReadonlySet<string>>(new Set())

  const documents = useQuery({
    queryKey: queryKeys.handoverDocuments(vehicle.id),
    queryFn: () => api.get<{ documents: HandoverDocument[] }>(`/vehicles/${String(vehicle.id)}/handover/documents`).then((r) => r.documents),
  })
  const docs = documents.data ?? []
  const groups = SECTIONS.map((s) => ({ ...s, docs: docs.filter((d) => d.section === s.key) })).filter((g) => g.docs.length > 0)
  const chosen = docs.filter((d) => selected.has(docKey(d)))
  const totalBytes = chosen.reduce((sum, d) => sum + d.size_bytes, 0)

  const setMany = (list: HandoverDocument[], on: boolean) => {
    setSelected((prev) => {
      const next = new Set(prev)
      for (const d of list) {
        if (on) next.add(docKey(d))
        else next.delete(docKey(d))
      }
      return next
    })
  }

  const href = handoverUrl(vehicle.id, { costs: seesCosts && costs, notes: seesNotes && notes, photo: hasPhoto && photo }, chosen)
  const entryLine = (d: HandoverDocument) => [d.entry_date ? fmt.date(d.entry_date) : '', d.entry_title].filter(Boolean).join(' · ')

  return (
    <Dialog
      open={open}
      onClose={onClose}
      wide
      title={t('handover.title')}
      footer={
        <>
          <Button onClick={onClose}>{t('common:actions.close')}</Button>
          <a
            href={href}
            download
            aria-disabled={!documents.isSuccess}
            onClick={(e) => { if (!documents.isSuccess) e.preventDefault() }}
            className="focus-ring inline-flex h-10 items-center gap-2 rounded-md bg-sky-500 px-4 text-sm font-medium text-zinc-950 hover:bg-sky-400 aria-disabled:opacity-50"
          >
            <Download size={16} />
            {t('handover.download')}
          </a>
        </>
      }
    >
      <div className="space-y-5 text-sm">
        <p className="text-zinc-400">{t('handover.hint')}</p>
        {(seesCosts || seesNotes || hasPhoto) && (
          <fieldset className="space-y-2">
            <legend className="mb-2 text-xs uppercase tracking-wide text-zinc-400">{t('reports:history.options')}</legend>
            <div className="flex flex-wrap gap-x-5 gap-y-2">
              {seesCosts && <Checkbox label={t('reports:history.includeCosts')} checked={costs} onChange={setCosts} />}
              {seesNotes && <Checkbox label={t('reports:history.includeNotes')} checked={notes} onChange={setNotes} />}
              {hasPhoto && <Checkbox label={t('reports:history.includePhoto')} checked={photo} onChange={setPhoto} />}
            </div>
          </fieldset>
        )}
        <div>
          <div className="mb-2 flex flex-wrap items-center justify-between gap-2">
            <h3 className="text-xs uppercase tracking-wide text-zinc-400">{t('handover.documents')}</h3>
            {docs.length > 0 && (
              <div className="flex gap-2">
                <Button size="sm" onClick={() => { setMany(docs, true) }}>{t('handover.selectAll')}</Button>
                <Button size="sm" onClick={() => { setMany(docs, false) }}>{t('handover.selectNone')}</Button>
              </div>
            )}
          </div>
          {documents.isPending && <Loading />}
          {documents.isError && <ErrorBanner message={errorText(documents.error)} onRetry={() => void documents.refetch()} />}
          {documents.isSuccess && docs.length === 0 && <Notice>{t('handover.empty')}</Notice>}
          <div className="space-y-4">
            {groups.map((g) => {
              const label = t(g.label)
              const all = g.docs.every((d) => selected.has(docKey(d)))
              const some = !all && g.docs.some((d) => selected.has(docKey(d)))
              return (
                <section key={g.key} aria-label={label}>
                  <label className="mb-1 flex cursor-pointer items-center gap-2 border-b border-zinc-800 pb-1 font-medium text-zinc-200">
                    <input
                      type="checkbox"
                      className="focus-ring h-4 w-4 rounded border-zinc-600 bg-zinc-950 accent-sky-500"
                      checked={all}
                      ref={(el) => { if (el) el.indeterminate = some }}
                      onChange={(e) => { setMany(g.docs, e.target.checked) }}
                    />
                    <span role="heading" aria-level={4}>{label}</span>
                  </label>
                  <ul className="divide-y divide-zinc-800/60">
                    {g.docs.map((d) => {
                      const entry = entryLine(d)
                      return (
                        <li key={docKey(d)}>
                          <label className="flex cursor-pointer items-start gap-2 py-1.5">
                            <input
                              type="checkbox"
                              className="focus-ring mt-0.5 h-4 w-4 shrink-0 rounded border-zinc-600 bg-zinc-950 accent-sky-500"
                              checked={selected.has(docKey(d))}
                              onChange={(e) => { setMany([d], e.target.checked) }}
                              aria-label={d.file_name}
                            />
                            <span className="min-w-0 flex-1">
                              <span className="block truncate text-zinc-100">{d.file_name}</span>
                              {entry && <span className="block truncate text-xs text-zinc-400">{entry}</span>}
                            </span>
                            <span className="shrink-0 text-xs tabular-nums text-zinc-400">{sizeLabel(d.size_bytes, fmt)}</span>
                          </label>
                        </li>
                      )
                    })}
                  </ul>
                </section>
              )
            })}
          </div>
          {docs.length > 0 && (
            <p className="mt-3 text-zinc-300" aria-live="polite">
              {chosen.length === 0 ? t('handover.selectionNone') : t('handover.selection', { count: chosen.length, size: sizeLabel(totalBytes, fmt) })}
            </p>
          )}
        </div>
      </div>
    </Dialog>
  )
}
