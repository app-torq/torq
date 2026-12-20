import { useId, useState, type SubmitEvent } from 'react'
import { Link } from 'react-router'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { ExternalLink, Move, Trash2, Wrench } from 'lucide-react'
import { createDamageMark, damageMarkPhotosPath, deleteDamageMark, listConditionFindings, updateDamageMark } from '../../lib/api'
import { queryKeys } from '../../lib/queryKeys'
import { fieldErrors, useErrorText } from '../../lib/errors'
import { useFormat } from '../../lib/useFormat'
import { canOn, useCan } from '../../lib/permissions'
import type { ConditionAreaCode, ConditionFindingRef, DamageMark, DamageMarkInput, DamageMarkKind, DamageMarkView, Vehicle } from '../../lib/types'
import { Button } from '../../components/Button'
import { ConfirmDialog, Dialog } from '../../components/Dialog'
import { Checkbox, Field, SelectField, TextAreaField } from '../../components/Field'
import { AttachmentGallery } from '../../components/AttachmentGallery'
import { FileDrop } from '../../components/FileDrop'
import { Badge, ErrorBanner } from '../../components/ui'
import { MarkSymbol, kindTone, markKinds } from './markSymbols'
import { invalidateDamageMap } from './shared'

/** Longest note the server accepts. */
export const MAX_NOTE = 2000

/** A new mark's position and, when placed from a finding, that finding and its text as the note. */
export interface MarkDraft {
  view: DamageMarkView
  x: number
  y: number
  findingId: number | null
  note: string
}

/** The kind a finding of an area most likely is, to preselect it. */
const kindOfArea: Partial<Record<ConditionAreaCode, DamageMarkKind>> = { body_paint: 'damage', underbody_rust: 'rust', leaks: 'leak' }

interface Props {
  vehicle: Vehicle
  /** The mark to show and edit; without it, draft is a new mark. */
  mark?: DamageMark | undefined
  draft?: MarkDraft | undefined
  onClose: () => void
  /** A new mark was saved; the map keeps it open for photos. */
  onCreated?: (mark: DamageMark) => void
  /** The user wants to place the mark elsewhere on its view. */
  onMove?: (mark: DamageMark) => void
}

/** One-line label of a finding in the picker: report date, report, area and text. */
export function useFindingLabel(): (f: ConditionFindingRef) => string {
  const { t } = useTranslation('condition')
  const fmt = useFormat()
  return (f) => {
    const description = f.description.length > 80 ? `${f.description.slice(0, 79)}…` : f.description
    return t('damageMap.findingOption', {
      date: fmt.date(f.report_date),
      report: f.report_title || t('damageMap.reportFallback'),
      area: t(`areas.${f.area}`),
      description,
    })
  }
}

/** Create or edit a damage mark (#187): kind, note, fixed, linked finding, photos; move and delete. */
export function DamageMarkDialog({ vehicle, mark, draft, onClose, onCreated, onMove }: Props) {
  const { t } = useTranslation('condition')
  const qc = useQueryClient()
  const fmt = useFormat()
  const errorText = useErrorText()
  const formId = useId()
  const seesAttachments = useCan('attachments.view')
  const canWrite = canOn(vehicle, 'condition_reports.write')
  const canDelete = canOn(vehicle, 'condition_reports.delete')
  const findingLabel = useFindingLabel()

  const findings = useQuery({
    queryKey: queryKeys.conditionFindings(vehicle.id),
    queryFn: () => listConditionFindings(vehicle.id),
    enabled: canWrite,
  })
  const initialFinding = mark ? mark.finding_id : (draft?.findingId ?? null)
  const draftFinding = draft?.findingId != null ? findings.data?.find((f) => f.id === draft.findingId) : undefined

  const [kind, setKind] = useState<DamageMarkKind | null>(mark?.kind ?? null)
  const [note, setNote] = useState(mark?.note ?? draft?.note ?? '')
  const [fixed, setFixed] = useState(mark?.fixed ?? false)
  const [findingId, setFindingId] = useState(initialFinding === null ? '' : String(initialFinding))
  const [kindMissing, setKindMissing] = useState(false)
  const [deleting, setDeleting] = useState(false)
  // Until the user picks, a new mark from a finding takes the kind its area suggests.
  const effectiveKind = kind ?? (draftFinding ? (kindOfArea[draftFinding.area] ?? null) : null)

  const options: ConditionFindingRef[] = findings.data ?? []
  const pickerOptions = mark?.finding && !options.some((f) => f.id === mark.finding?.id) ? [mark.finding, ...options] : options
  const linked = findingId === '' ? null : (pickerOptions.find((f) => String(f.id) === findingId) ?? null)
  const shownFinding = canWrite ? linked : (mark?.finding ?? null)

  const refresh = () => invalidateDamageMap(qc, vehicle.id)

  const save = useMutation({
    mutationFn: (k: DamageMarkKind) => {
      const body: DamageMarkInput = {
        view: mark?.view ?? draft?.view ?? 'top',
        x: mark?.x ?? draft?.x ?? 0.5,
        y: mark?.y ?? draft?.y ?? 0.5,
        kind: k,
        note: note.trim(),
        fixed,
        finding_id: findingId === '' ? null : Number(findingId),
      }
      return mark ? updateDamageMark(mark.id, body) : createDamageMark(vehicle.id, body)
    },
    onSuccess: async (saved) => {
      if (mark) {
        await refresh()
        onClose()
        return
      }
      // Into the cache right away, so the map can keep the new mark open for photos.
      qc.setQueryData<DamageMark[]>(queryKeys.damageMarks(vehicle.id), (old) => [saved, ...(old ?? [])])
      void refresh()
      onCreated?.(saved)
    },
  })
  const remove = useMutation({
    mutationFn: (id: number) => deleteDamageMark(id),
    onSuccess: async () => {
      setDeleting(false)
      await refresh()
      onClose()
    },
  })

  const fe = fieldErrors(save.error)
  const shownFields = ['kind', 'note', 'fixed', 'finding_id']
  const generalError = save.isError && !shownFields.some((f) => f in fe) ? errorText(save.error) : undefined

  const submit = (e: SubmitEvent) => {
    e.preventDefault()
    if (effectiveKind === null) {
      setKindMissing(true)
      return
    }
    setKindMissing(false)
    save.mutate(effectiveKind)
  }

  const kindError = kindMissing ? 'validation.required' : fe.kind
  const title = mark ? `${t('damageMap.edit')} · ${t(`damageMap.views.${mark.view}`)}` : `${t('damageMap.add')} · ${t(`damageMap.views.${draft?.view ?? 'top'}`)}`

  const footer = (
    <>
      {mark && canDelete && (
        <Button variant="danger" onClick={() => { setDeleting(true) }}>
          <Trash2 size={15} />
          {t('damageMap.delete')}
        </Button>
      )}
      {mark && canWrite && onMove && (
        <Button onClick={() => { onMove(mark) }}>
          <Move size={15} />
          {t('damageMap.move')}
        </Button>
      )}
      <Button onClick={onClose}>{canWrite ? t('common:actions.cancel') : t('common:actions.close')}</Button>
      {canWrite && (
        <Button type="submit" form={formId} variant="primary" disabled={save.isPending}>
          {save.isPending ? t('common:actions.saving') : t('common:actions.save')}
        </Button>
      )}
    </>
  )

  return (
    <>
      <Dialog open onClose={onClose} title={title} footer={footer} wide>
        <div className="space-y-4">
          {mark && <p className="text-xs text-zinc-400">{t('damageMap.added', { date: fmt.dateTime(mark.created_at) })}</p>}
          {canWrite ? (
            <form id={formId} onSubmit={submit} className="space-y-4" noValidate>
              {generalError && <ErrorBanner message={generalError} />}
              <Field label={t('damageMap.kind')} error={kindError}>
                {(a) => (
                  <div
                    role="radiogroup"
                    aria-label={t('damageMap.kind')}
                    aria-invalid={a['aria-invalid']}
                    aria-describedby={a['aria-describedby']}
                    id={a.id}
                    className="grid grid-cols-3 gap-2"
                  >
                    {markKinds.map((k) => (
                      <button
                        key={k}
                        type="button"
                        role="radio"
                        aria-checked={effectiveKind === k}
                        onClick={() => { setKind(k); setKindMissing(false) }}
                        className={`focus-ring flex min-h-11 items-center justify-center gap-2 rounded-md border px-2 py-2 text-sm ${
                          effectiveKind === k ? 'border-sky-400 bg-zinc-800 text-zinc-100' : 'border-zinc-700 text-zinc-300 hover:border-zinc-500'
                        }`}
                      >
                        <MarkSymbol kind={k} />
                        {t(`damageMap.kinds.${k}`)}
                      </button>
                    ))}
                  </div>
                )}
              </Field>
              <TextAreaField
                label={t('damageMap.note')}
                value={note}
                onChange={setNote}
                placeholder={t('damageMap.notePlaceholder')}
                maxLength={MAX_NOTE}
                error={fe.note}
                optional
                rows={3}
              />
              {mark && <Checkbox label={t('damageMap.markFixed')} checked={fixed} onChange={setFixed} />}
              <SelectField
                label={t('damageMap.finding')}
                value={findingId}
                onChange={setFindingId}
                options={[{ value: '', label: t('damageMap.noFinding') }, ...pickerOptions.map((f) => ({ value: String(f.id), label: findingLabel(f) }))]}
                error={fe.finding_id}
                optional
              />
            </form>
          ) : (
            mark && (
              <div className="space-y-2">
                <div className="flex flex-wrap items-center gap-1.5">
                  <Badge tone={kindTone[mark.kind]}>
                    <MarkSymbol kind={mark.kind} size={12} />
                    {t(`damageMap.kinds.${mark.kind}`)}
                  </Badge>
                  {mark.fixed ? <Badge tone="emerald">{t('damageMap.fixed')}</Badge> : <Badge tone="amber">{t('damageMap.open')}</Badge>}
                </div>
                {mark.note && <p className="whitespace-pre-wrap break-words text-sm text-zinc-200">{mark.note}</p>}
              </div>
            )
          )}

          {shownFinding && <LinkedFinding vehicle={vehicle} finding={shownFinding} />}

          {mark && seesAttachments && (
            <section aria-label={t('photos')} className="space-y-2">
              <h3 className="text-xs uppercase tracking-wide text-zinc-400">{t('photos')}</h3>
              <AttachmentGallery items={mark.attachments} onChanged={() => void refresh()} readOnly={!canWrite} />
              {canWrite && <FileDrop path={damageMarkPhotosPath(mark.id)} imagesOnly compact onUploaded={() => void refresh()} />}
            </section>
          )}
        </div>
      </Dialog>
      {mark && (
        <ConfirmDialog
          open={deleting}
          title={t('damageMap.deleteTitle')}
          body={t('damageMap.deleteBody')}
          confirmLabel={t('common:actions.delete')}
          danger
          busy={remove.isPending}
          error={remove.isError ? errorText(remove.error) : undefined}
          onConfirm={() => { remove.mutate(mark.id) }}
          onClose={() => { setDeleting(false); remove.reset() }}
        />
      )}
    </>
  )
}

/** The linked finding: its text, fixed state, report and repair project. */
function LinkedFinding({ vehicle, finding: f }: { vehicle: Vehicle; finding: ConditionFindingRef }) {
  const { t } = useTranslation('condition')
  const fmt = useFormat()
  return (
    <div className="space-y-1.5 rounded-md border border-zinc-800 bg-zinc-950/40 p-3 text-sm">
      <p className="text-xs text-zinc-400">{t('damageMap.findingRef', { date: fmt.date(f.report_date), area: t(`areas.${f.area}`) })}</p>
      <p className="whitespace-pre-wrap break-words text-zinc-200">{f.description}</p>
      <div className="flex flex-wrap items-center gap-x-3 gap-y-1.5">
        {f.fixed ? <Badge tone="emerald">{t('findings.fixed')}</Badge> : <Badge tone="amber">{t('findings.open')}</Badge>}
        <Link to={`/vehicles/${String(vehicle.id)}/condition/${String(f.report_id)}`} className="inline-flex items-center gap-1 text-xs text-sky-300 hover:underline">
          <ExternalLink size={12} aria-hidden />
          {t('damageMap.openReport')}
        </Link>
        {f.repair_log_id !== null && (
          <Link to={`/repairs/${String(f.repair_log_id)}`} className="inline-flex items-center gap-1 text-xs text-sky-300 hover:underline">
            <Wrench size={12} aria-hidden />
            {t('damageMap.openRepair')}
          </Link>
        )}
      </div>
    </div>
  )
}
