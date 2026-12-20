import { useId, useState, type SubmitEvent } from 'react'
import { Link } from 'react-router'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Check, MapPin, Pencil, RotateCcw, Trash2, Wrench } from 'lucide-react'
import {
  conditionFindingPhotosPath,
  createConditionFinding,
  createRepairFromFinding,
  deleteConditionFinding,
  updateConditionFinding,
} from '../../lib/api'
import { fieldErrors, useErrorText } from '../../lib/errors'
import { canOn, useCan } from '../../lib/permissions'
import type { AttachmentPhase, ConditionAreaCode, ConditionFinding, Vehicle } from '../../lib/types'
import { Button, IconButton } from '../../components/Button'
import { ConfirmDialog, Dialog } from '../../components/Dialog'
import { TextAreaField } from '../../components/Field'
import { AttachmentGallery } from '../../components/AttachmentGallery'
import { FileDrop } from '../../components/FileDrop'
import { Badge, ErrorBanner } from '../../components/ui'
import { invalidateRepairs, statusTone } from '../repairs/hooks'
import { invalidateCondition } from './shared'

const phases: AttachmentPhase[] = ['before', 'after']

interface FindingItemProps {
  vehicle: Vehicle
  reportId: number
  finding: ConditionFinding
  /** A damage mark linked to the finding, if any. */
  damageMarkId?: number | undefined
}

/** One finding of an area: text, state, before/after photos, its repair project and damage map marks. */
export function FindingItem({ vehicle, reportId, finding: f, damageMarkId }: FindingItemProps) {
  const { t } = useTranslation('condition')
  const qc = useQueryClient()
  const errorText = useErrorText()
  const seesAttachments = useCan('attachments.view')
  const canWrite = canOn(vehicle, 'condition_reports.write')
  const canDelete = canOn(vehicle, 'condition_reports.delete')
  const canMakeRepair = canWrite && canOn(vehicle, 'repairs.write')
  const [editing, setEditing] = useState(false)
  const [deleting, setDeleting] = useState(false)
  // Photos added while the finding is open are "before", once fixed "after", unless the user picks.
  const [phaseChoice, setPhaseChoice] = useState<AttachmentPhase | null>(null)
  const phase = phaseChoice ?? (f.fixed ? 'after' : 'before')
  const refresh = () => invalidateCondition(qc, vehicle.id, reportId)
  const damageMap = `/vehicles/${String(vehicle.id)}/condition/damage-map`

  const toggleFixed = useMutation({
    mutationFn: () => updateConditionFinding(f.id, { description: f.description, fixed: !f.fixed }),
    onSuccess: async () => { setPhaseChoice(null); await refresh() },
  })
  const makeRepair = useMutation({
    mutationFn: () => createRepairFromFinding(f.id),
    onSuccess: async () => { await Promise.all([refresh(), invalidateRepairs(qc)]) },
  })
  const remove = useMutation({
    mutationFn: () => deleteConditionFinding(f.id),
    onSuccess: async () => { setDeleting(false); await refresh() },
  })

  const actionError = toggleFixed.isError ? toggleFixed.error : makeRepair.isError ? makeRepair.error : null

  return (
    <li className="space-y-3 rounded-lg border border-zinc-800 bg-zinc-950/40 p-3">
      <div className="flex flex-wrap items-start justify-between gap-2">
        <div className="min-w-0 flex-1 space-y-1">
          <p className={`whitespace-pre-wrap break-words text-sm ${f.fixed ? 'text-zinc-400' : 'text-zinc-100'}`}>{f.description}</p>
          <div className="flex flex-wrap items-center gap-1.5">
            {f.fixed ? <Badge tone="emerald">{t('findings.fixed')}</Badge> : <Badge tone="amber">{t('findings.open')}</Badge>}
            {f.repair && (
              <Link to={`/repairs/${String(f.repair.id)}`} className="inline-flex items-center gap-1.5 text-xs text-sky-300 hover:underline">
                <Wrench size={12} aria-hidden />
                <span>{f.repair.title}</span>
                <Badge tone={statusTone[f.repair.status]}>{t(`repairs:statuses.${f.repair.status}`)}</Badge>
              </Link>
            )}
          </div>
        </div>
        <div className="flex flex-wrap items-center gap-1">
          {canWrite && (
            <Button onClick={() => { toggleFixed.mutate() }} disabled={toggleFixed.isPending}>
              {f.fixed ? <RotateCcw size={15} /> : <Check size={15} />}
              {f.fixed ? t('findings.reopen') : t('findings.markFixed')}
            </Button>
          )}
          {canWrite && (
            <IconButton aria-label={t('findings.edit')} title={t('findings.edit')} onClick={() => { setEditing(true) }}>
              <Pencil size={15} />
            </IconButton>
          )}
          {canDelete && (
            <IconButton aria-label={t('findings.delete')} title={t('findings.delete')} onClick={() => { setDeleting(true) }}>
              <Trash2 size={15} />
            </IconButton>
          )}
        </div>
      </div>

      {(damageMarkId !== undefined || canWrite) && (
        <div className="flex flex-wrap items-center gap-x-4 gap-y-1.5 text-xs">
          {damageMarkId !== undefined && (
            <Link to={`${damageMap}?mark=${String(damageMarkId)}`} className="inline-flex items-center gap-1.5 text-sky-300 hover:underline">
              <MapPin size={12} aria-hidden />
              {t('damageMap.onMap')}
            </Link>
          )}
          {canWrite && (
            <Link to={`${damageMap}?finding=${String(f.id)}`} className="inline-flex items-center gap-1.5 text-sky-300 hover:underline">
              <MapPin size={12} aria-hidden />
              {t('damageMap.markOnMap')}
            </Link>
          )}
        </div>
      )}

      {f.repair_id === null && canMakeRepair && (
        <Button onClick={() => { makeRepair.mutate() }} disabled={makeRepair.isPending}>
          <Wrench size={15} />
          {t('findings.createRepair')}
        </Button>
      )}
      {actionError && <ErrorBanner message={errorText(actionError)} />}

      {seesAttachments && (
        <div className="space-y-3">
          <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
            {phases.map((p) => (
              <section key={p} aria-label={t(`phases.${p}`)} className="space-y-2">
                <h4 className="text-xs uppercase tracking-wide text-zinc-400">{t(`phases.${p}`)}</h4>
                <AttachmentGallery items={f.attachments.filter((a) => (a.phase ?? 'before') === p)} onChanged={() => void refresh()} readOnly={!canWrite} />
              </section>
            ))}
          </div>
          {canWrite && (
            <div className="space-y-2">
              <div role="radiogroup" aria-label={t('findings.photoPhase')} className="inline-flex rounded-md border border-zinc-700 p-0.5">
                {phases.map((p) => (
                  <button
                    key={p}
                    type="button"
                    role="radio"
                    aria-checked={phase === p}
                    onClick={() => { setPhaseChoice(p) }}
                    className={`focus-ring rounded px-3 py-1.5 text-xs ${phase === p ? 'bg-zinc-700 text-zinc-100' : 'text-zinc-400 hover:text-zinc-100'}`}
                  >
                    {t(`phases.${p}`)}
                  </button>
                ))}
              </div>
              <FileDrop path={conditionFindingPhotosPath(f.id)} fields={{ phase }} imagesOnly compact onUploaded={() => void refresh()} />
            </div>
          )}
        </div>
      )}

      {editing && <FindingDialog vehicle={vehicle} reportId={reportId} finding={f} onClose={() => { setEditing(false) }} />}
      <ConfirmDialog
        open={deleting}
        title={t('findings.deleteTitle')}
        body={f.repair_id !== null ? t('findings.deleteBodyRepair') : t('findings.deleteBody')}
        confirmLabel={t('common:actions.delete')}
        danger
        busy={remove.isPending}
        error={remove.isError ? errorText(remove.error) : undefined}
        onConfirm={() => { remove.mutate() }}
        onClose={() => { setDeleting(false); remove.reset() }}
      />
    </li>
  )
}

interface FindingDialogProps {
  vehicle: Vehicle
  reportId: number
  onClose: () => void
  /** The finding to edit; with area, a new one in that area. */
  finding?: ConditionFinding
  area?: ConditionAreaCode
}

/** Modal to add a finding to an area or change its description. */
export function FindingDialog({ vehicle, reportId, finding, area, onClose }: FindingDialogProps) {
  const { t } = useTranslation('condition')
  const qc = useQueryClient()
  const errorText = useErrorText()
  const formId = useId()
  const [description, setDescription] = useState(finding?.description ?? '')
  const [local, setLocal] = useState<string | undefined>()
  const save = useMutation({
    mutationFn: () => {
      if (finding) return updateConditionFinding(finding.id, { description, fixed: finding.fixed })
      return createConditionFinding(reportId, area ?? 'body_paint', { description })
    },
    onSuccess: async () => {
      await invalidateCondition(qc, vehicle.id, reportId)
      onClose()
    },
  })
  const fe = fieldErrors(save.error)
  const generalError = save.isError && Object.keys(fe).length === 0 ? errorText(save.error) : undefined
  const submit = (e: SubmitEvent) => {
    e.preventDefault()
    if (description.trim() === '') {
      setLocal('validation.required')
      return
    }
    setLocal(undefined)
    save.mutate()
  }
  return (
    <Dialog
      open
      onClose={onClose}
      title={finding ? t('findings.edit') : t('findings.add')}
      footer={
        <>
          <Button onClick={onClose}>{t('common:actions.cancel')}</Button>
          <Button type="submit" form={formId} variant="primary" disabled={save.isPending}>
            {save.isPending ? t('common:actions.saving') : t('common:actions.save')}
          </Button>
        </>
      }
    >
      <form id={formId} onSubmit={submit} className="space-y-4" noValidate>
        {generalError && <ErrorBanner message={generalError} />}
        <TextAreaField
          label={t('findings.description')}
          value={description}
          onChange={setDescription}
          placeholder={t('findings.descriptionPlaceholder')}
          error={local ?? fe.description}
          rows={3}
          autoFocus
        />
      </form>
    </Dialog>
  )
}
