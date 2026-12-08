import { useState, type SubmitEvent } from 'react'
import { useNavigate, useParams } from 'react-router'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { api } from '../../lib/api'
import { queryKeys } from '../../lib/queryKeys'
import { parseMoneyToCents, toInputValue } from '../../lib/format'
import { fieldErrors, useErrorText } from '../../lib/errors'
import { useCan } from '../../lib/permissions'
import type { TyreSeason, TyreSet, Vehicle } from '../../lib/types'
import { useSession } from '../../app/session'
import { BackLink } from '../../components/BackLink'
import { Button } from '../../components/Button'
import { DateField } from '../../components/DateField'
import { Checkbox, SelectField, TextAreaField, TextField } from '../../components/Field'
import { NumberField } from '../../components/NumberField'
import { Card, ErrorBanner, Loading, PageHeader } from '../../components/ui'
import { PendingAttachments, usePendingAttachments } from '../../components/PendingAttachments'
import { useVehicleContext } from '../vehicles/VehicleDetailLayout'
import { useMarkdownHint } from '../../components/RichText'

const SEASONS: readonly TyreSeason[] = ['summer', 'winter', 'all_season', 'other']

export function TyreSetFormPage() {
  const { setId } = useParams()
  const vehicle = useVehicleContext()
  const errorText = useErrorText()
  const tyreSet = useQuery({
    queryKey: queryKeys.tyreSet(Number(setId)),
    queryFn: () => api.get<{ tyre_set: TyreSet }>(`/tyre-sets/${setId ?? ''}`).then((r) => r.tyre_set),
    enabled: setId !== undefined,
  })
  if (setId === undefined) return <TyreSetForm vehicle={vehicle} />
  if (tyreSet.isPending) return <Loading />
  if (tyreSet.isError) return <ErrorBanner message={errorText(tyreSet.error)} />
  return <TyreSetForm vehicle={vehicle} tyreSet={tyreSet.data} />
}

export function TyreSetForm({ vehicle, tyreSet }: { vehicle: Vehicle; tyreSet?: TyreSet }) {
  const { t } = useTranslation(['tyres', 'errors', 'common'])
  const markdownHint = useMarkdownHint()
  const { user } = useSession()
  const nf = user.number_format
  const seesCosts = useCan('costs.view')
  const seesNotes = useCan('notes.view')
  const navigate = useNavigate()
  const qc = useQueryClient()
  const errorText = useErrorText()

  const money = (c: number | null | undefined) => (c === null || c === undefined ? '' : toInputValue(c / 100, nf, 2))
  const back = tyreSet ? `/vehicles/${vehicle.id}/tyres/${tyreSet.id}` : `/vehicles/${vehicle.id}/tyres`

  const [name, setName] = useState(tyreSet?.name ?? '')
  const [season, setSeason] = useState<TyreSeason>(tyreSet?.season ?? 'summer')
  const [brand, setBrand] = useState(tyreSet?.brand ?? '')
  const [model, setModel] = useState(tyreSet?.model ?? '')
  const [staggered, setStaggered] = useState(() =>
    Boolean(tyreSet?.size_rear || tyreSet?.dot_rear) || (tyreSet === undefined && vehicle.vehicle_type === 'motorcycle'),
  )
  const [sizeFront, setSizeFront] = useState(tyreSet?.size_front ?? '')
  const [sizeRear, setSizeRear] = useState(tyreSet?.size_rear ?? '')
  const [dotFront, setDotFront] = useState(tyreSet?.dot_front ?? '')
  const [dotRear, setDotRear] = useState(tyreSet?.dot_rear ?? '')
  const [wheelDetails, setWheelDetails] = useState(tyreSet?.wheel_details ?? '')
  const [storageLocation, setStorageLocation] = useState(tyreSet?.storage_location ?? '')
  const [purchaseDate, setPurchaseDate] = useState(tyreSet?.purchase_date ?? '')
  const [purchaseCost, setPurchaseCost] = useState(() => money(tyreSet?.purchase_cost_cents))
  const [wheelsCost, setWheelsCost] = useState(() => money(tyreSet?.wheels_cost_cents))
  const [retired, setRetired] = useState(tyreSet?.retired ?? false)
  const [notes, setNotes] = useState(tyreSet?.notes ?? '')
  const [local, setLocal] = useState<Record<string, string>>({})
  // A new set takes files right away; they are uploaded once it is saved.
  const pending = usePendingAttachments()
  const takesFiles = tyreSet === undefined && pending.enabled

  const save = useMutation({
    mutationFn: async (body: Record<string, unknown>) => {
      const res = tyreSet
        ? await api.put<{ tyre_set: TyreSet }>(`/tyre-sets/${tyreSet.id}`, body)
        : await api.post<{ tyre_set: TyreSet }>(`/vehicles/${vehicle.id}/tyre-sets`, body)
      const failedUploads = takesFiles ? await pending.upload(`/tyre-sets/${res.tyre_set.id}/attachments`) : []
      return { ...res, failedUploads }
    },
    onSuccess: async (res) => {
      qc.setQueryData(queryKeys.tyreSet(res.tyre_set.id), res.tyre_set)
      // Uploaded files aren't in the saved set yet; its page fetches it again.
      if (takesFiles && pending.files.length > 0) await qc.invalidateQueries({ queryKey: queryKeys.tyreSet(res.tyre_set.id) })
      await qc.invalidateQueries({ queryKey: queryKeys.tyreSets(vehicle.id) })
      void navigate(`/vehicles/${vehicle.id}/tyres/${res.tyre_set.id}`, { replace: tyreSet !== undefined, state: { failedUploads: res.failedUploads } })
    },
  })

  const fe = { ...fieldErrors(save.error), ...local }
  const generalError = save.isError && Object.keys(fieldErrors(save.error)).length === 0 ? errorText(save.error) : undefined

  const submit = (e: SubmitEvent) => {
    e.preventDefault()
    const errs: Record<string, string> = {}

    const cents = (raw: string, field: string) => {
      if (!seesCosts || raw.trim() === '') return null
      const parsed = parseMoneyToCents(raw, nf)
      if (parsed === null) errs[field] = 'validation.number'
      return parsed
    }
    const costCents = cents(purchaseCost, 'purchase_cost_cents')
    const wheelsCents = cents(wheelsCost, 'wheels_cost_cents')

    setLocal(errs)
    if (Object.keys(errs).length > 0) return

    const body: Record<string, unknown> = {
      name,
      season,
      brand,
      model,
      size_front: sizeFront,
      size_rear: staggered ? sizeRear : '',
      dot_front: dotFront,
      dot_rear: staggered ? dotRear : '',
      wheel_details: wheelDetails,
      storage_location: storageLocation,
      purchase_date: purchaseDate || null,
      retired: tyreSet?.mounted ? false : retired,
      ...(seesCosts ? { purchase_cost_cents: costCents, wheels_cost_cents: wheelsCents } : {}),
      ...(seesNotes ? { notes } : {}),
    }
    save.mutate(body)
  }

  const seasonOptions = SEASONS.map((s) => ({ value: s, label: t(`tyres:seasons.${s}`) }))
  const isMounted = Boolean(tyreSet?.mounted)

  return (
    <div className="max-w-3xl space-y-4">
      <BackLink fallback={back} />
      <PageHeader title={tyreSet ? t('tyres:edit') : t('tyres:add')} />
      <form onSubmit={submit} className="space-y-6" noValidate>
        {generalError && <ErrorBanner message={generalError} />}

        <Card>
          <div className="form-grid grid grid-cols-1 gap-4 sm:grid-cols-2">
            <TextField
              label={t('tyres:fields.name')}
              value={name}
              onChange={setName}
              maxLength={120}
              placeholder={t('tyres:fields.namePlaceholder')}
              error={fe.name}
            />
            <SelectField
              label={t('tyres:fields.season')}
              value={season}
              onChange={(v) => { setSeason(v as TyreSeason) }}
              options={seasonOptions}
              error={fe.season}
            />
            <TextField
              label={t('tyres:fields.brand')}
              value={brand}
              onChange={setBrand}
              maxLength={120}
              error={fe.brand}
              optional
            />
            <TextField
              label={t('tyres:fields.model')}
              value={model}
              onChange={setModel}
              maxLength={120}
              error={fe.model}
              optional
            />
          </div>
        </Card>

        <Card>
          <div className="space-y-4">
            <Checkbox
              label={t('tyres:fields.staggered')}
              checked={staggered}
              onChange={setStaggered}
            />
            <div className="form-grid grid grid-cols-1 gap-4 sm:grid-cols-2">
              {staggered ? (
                <>
                  <TextField
                    label={t('tyres:fields.sizeFront')}
                    value={sizeFront}
                    onChange={setSizeFront}
                    maxLength={64}
                    placeholder={t('tyres:fields.sizePlaceholder')}
                    error={fe.size_front}
                    optional
                  />
                  <TextField
                    label={t('tyres:fields.sizeRear')}
                    value={sizeRear}
                    onChange={setSizeRear}
                    maxLength={64}
                    placeholder={t('tyres:fields.sizePlaceholder')}
                    error={fe.size_rear}
                    optional
                  />
                  <TextField
                    label={t('tyres:fields.dotFront')}
                    value={dotFront}
                    onChange={setDotFront}
                    maxLength={4}
                    inputMode="numeric"
                    hint={t('tyres:fields.dotHint')}
                    error={fe.dot_front}
                    optional
                  />
                  <TextField
                    label={t('tyres:fields.dotRear')}
                    value={dotRear}
                    onChange={setDotRear}
                    maxLength={4}
                    inputMode="numeric"
                    error={fe.dot_rear}
                    optional
                  />
                </>
              ) : (
                <>
                  <TextField
                    label={t('tyres:fields.size')}
                    value={sizeFront}
                    onChange={setSizeFront}
                    maxLength={64}
                    placeholder={t('tyres:fields.sizePlaceholder')}
                    error={fe.size_front}
                    optional
                  />
                  <TextField
                    label={t('tyres:fields.dot')}
                    value={dotFront}
                    onChange={setDotFront}
                    maxLength={4}
                    inputMode="numeric"
                    hint={t('tyres:fields.dotHint')}
                    error={fe.dot_front}
                    optional
                  />
                </>
              )}
              <TextField
                label={t('tyres:fields.wheelDetails')}
                value={wheelDetails}
                onChange={setWheelDetails}
                maxLength={120}
                placeholder={t('tyres:fields.wheelDetailsPlaceholder')}
                error={fe.wheel_details}
                optional
              />
              <TextField
                label={t('tyres:fields.storageLocation')}
                value={storageLocation}
                onChange={setStorageLocation}
                maxLength={120}
                placeholder={t('tyres:fields.storageLocationPlaceholder')}
                error={fe.storage_location}
                optional
              />
            </div>
          </div>
        </Card>

        <Card>
          <div className="form-grid grid grid-cols-1 gap-4 sm:grid-cols-2">
            <DateField
              label={t('tyres:fields.purchaseDate')}
              value={purchaseDate}
              onChange={setPurchaseDate}
              error={fe.purchase_date}
              optional
            />
            {seesCosts && <>
              <NumberField
                label={t('tyres:fields.tyresCost')}
                value={purchaseCost}
                onChange={setPurchaseCost}
                error={fe.purchase_cost_cents}
                optional
              />
              <NumberField
                label={t('tyres:fields.wheelsCost')}
                value={wheelsCost}
                onChange={setWheelsCost}
                error={fe.wheels_cost_cents}
                optional
              />
              <p className="text-xs text-zinc-400 sm:col-span-2">{t('tyres:costsHint')}</p>
            </>}
            <div className="sm:col-span-2 space-y-1">
              <Checkbox
                label={t('tyres:fields.retired')}
                checked={retired}
                disabled={isMounted}
                onChange={setRetired}
              />
              <p className={`text-xs ${fe.retired ? 'text-red-400' : 'text-zinc-400'}`}>
                {fe.retired
                  ? t(fe.retired, { ns: 'errors', defaultValue: fe.retired })
                  : isMounted
                    ? t('errors:tyres.cannot_retire_mounted')
                    : t('tyres:fields.retiredHint')}
              </p>
            </div>
            {seesNotes && (
              <TextAreaField
                label={t('tyres:fields.notes')}
                value={notes}
                onChange={setNotes}
                error={fe.notes}
                hint={markdownHint}
                className="sm:col-span-2"
                optional
              />
            )}
          </div>
        </Card>

        {takesFiles && <PendingAttachments pending={pending} title={t('tyres:attachments')} hint={t('tyres:attachmentsHint')} />}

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
