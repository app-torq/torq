import { useId, useState, type SubmitEvent } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { createInspectionType, updateInspectionType } from '../../lib/api'
import { fieldErrors, useErrorText } from '../../lib/errors'
import type { InspectionType, Vehicle } from '../../lib/types'
import { Button } from '../../components/Button'
import { Dialog } from '../../components/Dialog'
import { TextField } from '../../components/Field'
import { NumberField } from '../../components/NumberField'
import { ErrorBanner } from '../../components/ui'
import { invalidateInspections } from './shared'

/** Reads a whole number; null when empty, undefined when it isn't one. */
function readWhole(text: string): number | null | undefined {
  const s = text.trim()
  if (s === '') return null
  return /^\d+$/.test(s) ? Number(s) : undefined
}

/** Modal to add an inspection type or change its name, interval and lead time. */
export function TypeDialog({ vehicle, type, onClose }: { vehicle: Vehicle; type?: InspectionType; onClose: () => void }) {
  const { t } = useTranslation('inspections')
  const qc = useQueryClient()
  const errorText = useErrorText()
  const formId = useId()
  const [name, setName] = useState(type?.name ?? '')
  const [interval, setIntervalText] = useState(type ? String(type.interval_months) : '')
  const [lead, setLead] = useState(String(type?.lead_days ?? 30))
  const [local, setLocal] = useState<Record<string, string>>({})

  const save = useMutation({
    mutationFn: (body: { name: string; interval_months: number; lead_days: number }) =>
      type ? updateInspectionType(type.id, body) : createInspectionType(vehicle.id, body),
    onSuccess: async () => {
      await invalidateInspections(qc)
      onClose()
    },
  })
  const fe = { ...fieldErrors(save.error), ...local }
  const generalError = save.isError && Object.keys(fieldErrors(save.error)).length === 0 ? errorText(save.error) : undefined

  const submit = (e: SubmitEvent) => {
    e.preventDefault()
    const errs: Record<string, string> = {}
    if (name.trim() === '') errs.name = 'validation.required'
    const months = readWhole(interval)
    if (months === null) errs.interval_months = 'validation.required'
    else if (months === undefined) errs.interval_months = 'validation.number'
    else if (months < 1 || months > 120) errs.interval_months = 'validation.range'
    const days = readWhole(lead)
    if (days === undefined) errs.lead_days = 'validation.number'
    else if (days !== null && days > 365) errs.lead_days = 'validation.range'
    setLocal(errs)
    if (Object.keys(errs).length > 0 || months == null) return
    save.mutate({ name: name.trim(), interval_months: months, lead_days: days ?? 30 })
  }

  return (
    <Dialog
      open
      onClose={onClose}
      title={type ? t('types.edit') : t('types.add')}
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
        <TextField label={t('types.name')} value={name} onChange={setName} hint={t('types.nameHint')} maxLength={60} error={fe.name} autoFocus />
        <NumberField label={t('types.interval')} decimal={false} value={interval} onChange={setIntervalText} error={fe.interval_months} hint={t('types.intervalHint')} />
        <NumberField label={t('types.leadDays')} decimal={false} value={lead} onChange={setLead} error={fe.lead_days} hint={t('types.leadDaysHint')} optional />
      </form>
    </Dialog>
  )
}
