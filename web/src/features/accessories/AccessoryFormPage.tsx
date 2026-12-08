import { useState, type SubmitEvent } from 'react'
import { useNavigate, useParams } from 'react-router'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { api } from '../../lib/api'
import { queryKeys } from '../../lib/queryKeys'
import { distanceField, hoursToInput, parseHours, parseMoneyToCents, readDistance, toInputValue } from '../../lib/format'
import { fieldErrors, useErrorText } from '../../lib/errors'
import { useCan } from '../../lib/permissions'
import type { Accessory, Vehicle } from '../../lib/types'
import { useSession } from '../../app/session'
import { Button } from '../../components/Button'
import { TextAreaField, TextField } from '../../components/Field'
import { DateField } from '../../components/DateField'
import { NumberField } from '../../components/NumberField'
import { Card, ErrorBanner, Loading, PageHeader } from '../../components/ui'
import { PendingAttachments, usePendingAttachments } from '../../components/PendingAttachments'
import { useVehicleContext } from '../vehicles/VehicleDetailLayout'
import { useMarkdownHint } from '../../components/RichText'

export function AccessoryFormPage() {
  const { accessoryId } = useParams()
  const vehicle = useVehicleContext()
  const errorText = useErrorText()
  const accessory = useQuery({
    queryKey: queryKeys.accessory(Number(accessoryId)),
    queryFn: () => api.get<{ accessory: Accessory }>(`/accessories/${accessoryId ?? ''}`).then((r) => r.accessory),
    enabled: accessoryId !== undefined,
  })
  if (accessoryId === undefined) return <AccessoryForm vehicle={vehicle} />
  if (accessory.isPending) return <Loading />
  if (accessory.isError) return <ErrorBanner message={errorText(accessory.error)} />
  return <AccessoryForm vehicle={vehicle} accessory={accessory.data} />
}

/** Body of POST/PUT; exported for tests. */
export type AccessoryBody = Record<string, unknown>

export function AccessoryForm({ vehicle, accessory }: { vehicle: Vehicle; accessory?: Accessory }) {
  const { t } = useTranslation('accessories')
  const markdownHint = useMarkdownHint()
  const { user } = useSession()
  const nf = user.number_format
  const seesCosts = useCan('costs.view')
  const seesNotes = useCan('notes.view')
  const navigate = useNavigate()
  const qc = useQueryClient()
  const errorText = useErrorText()
  const unit = vehicle.odometer_unit
  const meter = vehicle.hour_meters[0]
  const money = (c: number | null | undefined) => (c === null || c === undefined ? '' : toInputValue(c / 100, nf, 2))

  const [name, setName] = useState(accessory?.name ?? '')
  const [manufacturer, setManufacturer] = useState(accessory?.manufacturer ?? '')
  const [model, setModel] = useState(accessory?.model ?? '')
  const [partNumber, setPartNumber] = useState(accessory?.part_number ?? '')
  const [supplier, setSupplier] = useState(accessory?.supplier ?? '')
  const [purchasedOn, setPurchasedOn] = useState(accessory?.purchased_on ?? '')
  const [installedOn, setInstalledOn] = useState(accessory?.installed_on ?? new Date().toISOString().slice(0, 10))
  const [removedOn, setRemovedOn] = useState(accessory?.removed_on ?? '')
  const [warrantyUntil, setWarrantyUntil] = useState(accessory?.warranty_until ?? '')
  const [initialOdometer] = useState(() => distanceField(accessory?.installed_odometer_km, unit, nf))
  const [odometer, setOdometer] = useState(initialOdometer.text)
  const [hours, setHours] = useState(() => hoursToInput(accessory?.installed_hours?.hours, nf))
  const [initialRemovedOdometer] = useState(() => distanceField(accessory?.removed_odometer_km, unit, nf))
  const [removedOdometer, setRemovedOdometer] = useState(initialRemovedOdometer.text)
  const [removedHours, setRemovedHours] = useState(() => hoursToInput(accessory?.removed_hours?.hours, nf))
  const [refund, setRefund] = useState(money(accessory?.refund_cents))
  const [partCost, setPartCost] = useState(money(accessory?.part_cost_cents))
  const [installationCost, setInstallationCost] = useState(money(accessory?.installation_cost_cents))
  const [notes, setNotes] = useState(accessory?.notes ?? '')
  const [local, setLocal] = useState<Record<string, string>>({})
  // A new accessory takes files right away; they are uploaded once it is saved.
  const pending = usePendingAttachments()
  const takesFiles = accessory === undefined && pending.enabled

  const save = useMutation({
    mutationFn: async (body: AccessoryBody) => {
      const res = accessory
        ? await api.put<{ accessory: Accessory }>(`/accessories/${accessory.id}`, body)
        : await api.post<{ accessory: Accessory }>(`/vehicles/${vehicle.id}/accessories`, body)
      const failedUploads = takesFiles ? await pending.upload(`/accessories/${res.accessory.id}/attachments`) : []
      return { ...res, failedUploads }
    },
    onSuccess: async (res) => {
      qc.setQueryData(queryKeys.accessory(res.accessory.id), res.accessory)
      // Uploaded files aren't in the saved record yet; its page fetches it again.
      if (takesFiles && pending.files.length > 0) await qc.invalidateQueries({ queryKey: queryKeys.accessory(res.accessory.id) })
      await Promise.all([
        qc.invalidateQueries({ queryKey: queryKeys.accessories(vehicle.id) }),
        qc.invalidateQueries({ queryKey: ['accessories', 'all'] }),
      ])
      void navigate(`/vehicles/${vehicle.id}/accessories/${res.accessory.id}`, { replace: accessory !== undefined, state: { failedUploads: res.failedUploads } })
    },
  })
  const fe = { ...fieldErrors(save.error), ...local }

  const submit = (e: SubmitEvent) => {
    e.preventDefault()
    const errs: Record<string, string> = {}
    const cents = (raw: string, field: string) => {
      if (raw.trim() === '') return null
      const c = parseMoneyToCents(raw, nf)
      if (c === null) errs[field] = 'validation.number'
      return c
    }
    let km: number | null = null
    if (vehicle.has_odometer && odometer.trim() !== '') {
      km = readDistance(odometer, initialOdometer, unit, nf)
      if (km === null) errs.installed_odometer_km = 'validation.number'
    }
    const h = meter ? parseHours(hours, nf) : null
    if (h === undefined) errs.installed_hours = 'validation.number'
    // What happened at removal only counts with a removal date (#79).
    const removed = removedOn !== ''
    let removedKm: number | null = null
    if (removed && vehicle.has_odometer && removedOdometer.trim() !== '') {
      removedKm = readDistance(removedOdometer, initialRemovedOdometer, unit, nf)
      if (removedKm === null) errs.removed_odometer_km = 'validation.number'
    }
    const rh = removed && meter ? parseHours(removedHours, nf) : null
    if (rh === undefined) errs.removed_hours = 'validation.number'
    const body: AccessoryBody = {
      name, manufacturer, model, part_number: partNumber, supplier,
      purchased_on: purchasedOn || null, installed_on: installedOn, removed_on: removedOn || null, warranty_until: warrantyUntil || null,
      installed_odometer_km: km,
      installed_hours: meter && h != null ? { hour_meter_id: meter.id, hours: h } : null,
      part_cost_cents: cents(partCost, 'part_cost_cents'),
      installation_cost_cents: cents(installationCost, 'installation_cost_cents'),
      notes,
      removed_odometer_km: removedKm,
      removed_hours: meter && rh != null ? { hour_meter_id: meter.id, hours: rh } : null,
      // Without costs.view the field is left out, so the stored amount stays.
      ...(seesCosts ? { refund_cents: removed ? cents(refund, 'refund_cents') : null } : {}),
    }
    setLocal(errs)
    if (Object.keys(errs).length > 0) return
    save.mutate(body)
  }
  const generalError = save.isError && Object.keys(fieldErrors(save.error)).length === 0 ? errorText(save.error) : undefined

  return (
    <div className="max-w-3xl">
      <PageHeader title={accessory ? t('edit') : t('add')} />
      <form onSubmit={submit} className="space-y-6" noValidate>
        {generalError && <ErrorBanner message={generalError} />}
        <Card>
          <div className="form-grid grid grid-cols-1 gap-4 sm:grid-cols-2">
            <TextField label={t('fields.name')} value={name} onChange={setName} maxLength={120} hint={t('fields.nameHint')} error={fe.name} className="sm:col-span-2" />
            <TextField label={t('fields.manufacturer')} value={manufacturer} onChange={setManufacturer} maxLength={120} error={fe.manufacturer} optional />
            <TextField label={t('fields.model')} value={model} onChange={setModel} maxLength={120} error={fe.model} optional />
            <TextField label={t('fields.partNumber')} value={partNumber} onChange={setPartNumber} maxLength={64} error={fe.part_number} optional />
            <TextField label={t('fields.supplier')} value={supplier} onChange={setSupplier} maxLength={120} error={fe.supplier} optional />
          </div>
        </Card>
        <Card>
          <div className="form-grid grid grid-cols-1 gap-4 sm:grid-cols-2">
            <DateField label={t('fields.purchasedOn')} value={purchasedOn} onChange={setPurchasedOn} error={fe.purchased_on} optional />
            <DateField label={t('fields.installedOn')} value={installedOn} onChange={setInstalledOn} error={fe.installed_on} />
            {vehicle.has_odometer && <NumberField label={t('fields.odometer')} unit={t(`common:units.${unit}`)} decimal={false} value={odometer} onChange={setOdometer} error={fe.installed_odometer_km} optional />}
            {meter && <NumberField label={t('fields.hours', { name: meter.name })} unit={t('common:units.h')} value={hours} onChange={setHours} error={fe.installed_hours} optional />}
            <DateField label={t('fields.warrantyUntil')} value={warrantyUntil} onChange={setWarrantyUntil} error={fe.warranty_until} optional />
          </div>
        </Card>
        <Card title={t('removal.title')}>
          <div className="form-grid grid grid-cols-1 gap-4 sm:grid-cols-2">
            <DateField label={t('fields.removedOn')} value={removedOn} onChange={setRemovedOn} hint={t('fields.removedHint')} error={fe.removed_on} optional />
            {removedOn !== '' && <>
              {vehicle.has_odometer && <NumberField label={t('fields.removedOdometer')} unit={t(`common:units.${unit}`)} decimal={false} value={removedOdometer} onChange={setRemovedOdometer} error={fe.removed_odometer_km} optional />}
              {meter && <NumberField label={t('fields.removedHours', { name: meter.name })} unit={t('common:units.h')} value={removedHours} onChange={setRemovedHours} error={fe.removed_hours} optional />}
              {seesCosts && <NumberField label={t('fields.refund')} value={refund} onChange={setRefund} hint={t('fields.refundHint')} error={fe.refund_cents} optional />}
            </>}
          </div>
        </Card>
        {(seesCosts || seesNotes) && (
          <Card>
            <div className="form-grid grid grid-cols-1 gap-4 sm:grid-cols-2">
              {seesCosts && <>
                <NumberField label={t('fields.partCost')} value={partCost} onChange={setPartCost} error={fe.part_cost_cents} optional />
                <NumberField label={t('fields.installationCost')} value={installationCost} onChange={setInstallationCost} error={fe.installation_cost_cents} optional />
              </>}
              {seesNotes && <TextAreaField label={t('fields.notes')} value={notes} onChange={setNotes} error={fe.notes} hint={markdownHint} className="sm:col-span-2" optional />}
            </div>
          </Card>
        )}
        {takesFiles && <PendingAttachments pending={pending} title={t('attachments')} hint={t('attachmentsHint')} />}
        <div className="flex gap-2">
          <Button type="submit" variant="primary" disabled={save.isPending}>
            {save.isPending ? t('common:actions.saving') : t('common:actions.save')}
          </Button>
          <Button onClick={() => void navigate(-1)}>{t('common:actions.cancel')}</Button>
        </div>
      </form>
    </div>
  )
}
