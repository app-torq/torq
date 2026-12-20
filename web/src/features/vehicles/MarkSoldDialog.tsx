import { useId, useState, type SubmitEvent } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Package } from 'lucide-react'
import { api, isApiError } from '../../lib/api'
import { distanceField, parseMoneyToCents, readDistance, toInputValue } from '../../lib/format'
import { fieldErrors, useErrorText } from '../../lib/errors'
import { canOn, useCan } from '../../lib/permissions'
import { useFormat } from '../../lib/useFormat'
import type { Vehicle } from '../../lib/types'
import { useSession } from '../../app/session'
import { Button } from '../../components/Button'
import { DateField } from '../../components/DateField'
import { ConfirmDialog, Dialog } from '../../components/Dialog'
import { NumberField } from '../../components/NumberField'
import { ErrorBanner } from '../../components/ui'
import { todayISO } from '../repairs/WorkLogSection'
import { invalidateOdometerDependents } from './hooks'

export interface MarkSoldDialogProps {
  open: boolean
  onClose: () => void
  vehicle: Vehicle
  /** Opens the handover package; offered after a first sale. */
  onHandover?: () => void
}

/** Marks a vehicle as sold, or corrects the sale of a sold one (#188). */
export function MarkSoldDialog(props: MarkSoldDialogProps) {
  // Remount on open so the form starts from the vehicle as it is now.
  return props.open ? <MarkSoldDialogInner {...props} /> : null
}

interface SaleBody {
  sold_on: string
  odometer_km: number | null
  price_cents?: number | null
  confirm_large_jump: boolean
}

function MarkSoldDialogInner({ open, onClose, vehicle, onHandover }: MarkSoldDialogProps) {
  const { t } = useTranslation('vehicles')
  const { user } = useSession()
  const nf = user.number_format
  const fmt = useFormat()
  const qc = useQueryClient()
  const errorText = useErrorText()
  const formId = useId()
  const seesCosts = useCan('costs.view')
  const canExport = canOn(vehicle, 'history.export')
  const unit = vehicle.odometer_unit
  // Fixed at open: saving a first sale makes the vehicle sold while the success step shows.
  const [initialSale] = useState(vehicle.sale ?? null)
  const correcting = initialSale !== null
  const [initialOdometer] = useState(() => distanceField(initialSale?.odometer_km ?? vehicle.current_odometer_km, unit, nf))
  const [date, setDate] = useState(initialSale?.sold_on ?? todayISO())
  const [odometer, setOdometer] = useState(initialOdometer.text)
  const [price, setPrice] = useState(initialSale?.price_cents != null ? toInputValue(initialSale.price_cents / 100, nf, 2) : '')
  const [local, setLocal] = useState<Record<string, string>>({})
  const [pendingJump, setPendingJump] = useState<SaleBody | null>(null)
  const [done, setDone] = useState(false)

  const save = useMutation({
    mutationFn: (body: SaleBody) => api.put<{ vehicle: Vehicle }>(`/vehicles/${vehicle.id}/sale`, body),
    onSuccess: async () => {
      setPendingJump(null)
      await invalidateOdometerDependents(qc)
      if (correcting) onClose()
      else setDone(true)
    },
    onError: (err, body) => {
      if (isApiError(err, 'odometer.large_jump_requires_confirmation')) setPendingJump({ ...body, confirm_large_jump: true })
    },
  })

  const needsConfirm = isApiError(save.error, 'odometer.large_jump_requires_confirmation')
  const fe = { ...fieldErrors(save.error), ...local }
  const generalError = save.isError && !needsConfirm && Object.keys(fieldErrors(save.error)).length === 0 ? errorText(save.error) : undefined

  const submit = (e: SubmitEvent) => {
    e.preventDefault()
    const errs: Record<string, string> = {}
    if (date === '') errs.sold_on = 'validation.required'
    else if (date > todayISO()) errs.sold_on = 'validation.future_date'
    let km: number | null = initialSale?.odometer_km ?? null
    if (vehicle.has_odometer) {
      if (odometer.trim() === '') errs.odometer_km = 'validation.required'
      else {
        km = readDistance(odometer, initialOdometer, unit, nf)
        if (km === null) errs.odometer_km = 'validation.number'
      }
    }
    let cents: number | null = null
    if (seesCosts && price.trim() !== '') {
      cents = parseMoneyToCents(price, nf)
      if (cents === null) errs.price_cents = 'validation.number'
      else if (cents < 0) errs.price_cents = 'validation.non_negative'
    }
    setLocal(errs)
    if (Object.keys(errs).length > 0) return
    save.mutate({
      sold_on: date,
      odometer_km: km,
      // Without costs.view the server keeps the stored price; leave it out.
      ...(seesCosts ? { price_cents: cents } : {}),
      confirm_large_jump: false,
    })
  }

  if (done) {
    return (
      <Dialog
        open={open}
        onClose={onClose}
        title={t('sale.doneTitle')}
        footer={
          <>
            <Button onClick={onClose}>{t('common:actions.close')}</Button>
            {canExport && onHandover && (
              <Button variant="primary" onClick={() => { onClose(); onHandover() }}>
                <Package size={16} />
                {t('handover.open')}
              </Button>
            )}
          </>
        }
      >
        <p className="text-sm text-zinc-300">{canExport && onHandover ? t('sale.doneHandover') : t('sale.done')}</p>
      </Dialog>
    )
  }

  const jumpVars = {
    current: fmt.distance(vehicle.current_odometer_km, unit),
    next: pendingJump?.odometer_km != null ? fmt.distance(pendingJump.odometer_km, unit) : '',
  }

  return (
    <>
      <Dialog
        open={open && pendingJump === null}
        onClose={onClose}
        title={correcting ? t('sale.correctTitle') : t('sale.title')}
        footer={
          <>
            <Button onClick={onClose}>{t('common:actions.cancel')}</Button>
            <Button type="submit" form={formId} variant="primary" disabled={save.isPending}>
              {save.isPending ? t('common:actions.saving') : correcting ? t('common:actions.save') : t('sale.submit')}
            </Button>
          </>
        }
      >
        <form id={formId} onSubmit={submit} className="space-y-4" noValidate>
          {!correcting && <p className="text-sm text-zinc-400">{t('sale.hint')}</p>}
          {generalError && <ErrorBanner message={generalError} />}
          <DateField label={t('sale.date')} value={date} onChange={setDate} max={todayISO()} error={fe.sold_on} />
          {vehicle.has_odometer && (
            <NumberField
              label={t('sale.odometer')}
              unit={t(`common:units.${unit}`)}
              decimal={false}
              value={odometer}
              onChange={setOdometer}
              hint={t('odometer.current', { value: fmt.distance(vehicle.current_odometer_km, unit) })}
              error={fe.odometer_km}
            />
          )}
          {seesCosts && (
            <NumberField
              label={t('sale.price')}
              unit={user.currency_symbol ?? user.currency_code}
              value={price}
              onChange={setPrice}
              error={fe.price_cents}
              optional
            />
          )}
        </form>
      </Dialog>
      <ConfirmDialog
        open={pendingJump !== null}
        title={t('odometer.jumpTitle')}
        body={t('odometer.jumpBody', jumpVars)}
        confirmLabel={t('common:actions.confirm')}
        busy={save.isPending}
        error={save.isError && !needsConfirm ? errorText(save.error) : undefined}
        onConfirm={() => { if (pendingJump) save.mutate(pendingJump) }}
        onClose={() => { setPendingJump(null); save.reset() }}
      />
    </>
  )
}
