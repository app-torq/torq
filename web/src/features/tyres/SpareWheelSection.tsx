import { useState } from 'react'
import { Link } from 'react-router'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Pencil, Plus, Trash2 } from 'lucide-react'
import { api } from '../../lib/api'
import { queryKeys } from '../../lib/queryKeys'
import { useFormat } from '../../lib/useFormat'
import { useErrorText } from '../../lib/errors'
import { canOn, useCan } from '../../lib/permissions'
import type { TyreSpareWheel } from '../../lib/types'
import { IconButton } from '../../components/Button'
import { ConfirmDialog } from '../../components/Dialog'
import { ErrorBanner } from '../../components/ui'
import { RichText } from '../../components/RichText'
import { useVehicleContext } from '../vehicles/VehicleDetailLayout'
import { DotAgeDisplay } from './TyreShared'

/** The vehicle's spare wheel on the tyres tab: a card with edit and delete, or a prompt to record one. */
export function SpareWheelSection() {
  const vehicle = useVehicleContext()
  const { t } = useTranslation('tyres')
  const qc = useQueryClient()
  const errorText = useErrorText()
  const canWrite = canOn(vehicle, 'tyres.write')
  const canDelete = canOn(vehicle, 'tyres.delete')
  const [deleting, setDeleting] = useState(false)

  const query = useQuery({
    queryKey: queryKeys.tyreSpareWheel(vehicle.id),
    queryFn: () =>
      api.get<{ spare_wheel: TyreSpareWheel | null }>(`/vehicles/${vehicle.id}/spare-wheel`).then((r) => r.spare_wheel ?? null),
  })

  const remove = useMutation({
    mutationFn: () => api.del(`/vehicles/${vehicle.id}/spare-wheel`),
    onSuccess: async () => {
      setDeleting(false)
      qc.setQueryData(queryKeys.tyreSpareWheel(vehicle.id), null)
      await qc.invalidateQueries({ queryKey: queryKeys.reports })
    },
  })

  const title = t('spare.title')
  const editTo = `/vehicles/${vehicle.id}/tyres/spare`

  if (query.isPending) return null
  if (query.isError) return <ErrorBanner message={errorText(query.error)} onRetry={() => void query.refetch()} />

  const sw = query.data

  return (
    <section aria-label={title} className="space-y-2">
      <h3 className="text-sm font-medium text-zinc-300">{title}</h3>
      {sw === null ? (
        <div className="flex flex-wrap items-center justify-between gap-3">
          <p className="text-sm text-zinc-400">{t('spare.empty')}</p>
          {canWrite && (
            <Link
              to={editTo}
              className="focus-ring inline-flex h-9 items-center gap-2 rounded-md border border-zinc-700 bg-zinc-900 px-3 text-sm hover:bg-zinc-800"
            >
              <Plus size={15} />
              {t('spare.add')}
            </Link>
          )}
        </div>
      ) : (
        <div className="flex flex-wrap items-start justify-between gap-3 rounded-lg border border-zinc-800 bg-zinc-900 px-4 py-3">
          <SpareWheelDetails sw={sw} />
          {(canWrite || canDelete) && (
            <div className="flex items-center gap-1">
              {canWrite && (
                <Link
                  to={editTo}
                  aria-label={t('spare.edit')}
                  title={t('spare.edit')}
                  className="focus-ring inline-flex h-8 w-8 items-center justify-center rounded-md text-zinc-400 hover:bg-zinc-800 hover:text-zinc-100"
                >
                  <Pencil size={15} />
                </Link>
              )}
              {canDelete && (
                <IconButton aria-label={t('common:actions.delete')} onClick={() => { setDeleting(true) }}>
                  <Trash2 size={15} />
                </IconButton>
              )}
            </div>
          )}
        </div>
      )}

      <ConfirmDialog
        open={deleting}
        title={t('spare.deleteTitle')}
        body={t('spare.deleteBody')}
        confirmLabel={t('common:actions.delete')}
        danger
        busy={remove.isPending}
        error={remove.isError ? errorText(remove.error) : undefined}
        onConfirm={() => { remove.mutate() }}
        onClose={() => { setDeleting(false); remove.reset() }}
      />
    </section>
  )
}

function SpareWheelDetails({ sw }: { sw: TyreSpareWheel }) {
  const vehicle = useVehicleContext()
  const { t } = useTranslation('tyres')
  const fmt = useFormat()
  const seesNotes = useCan('notes.view')
  const hasTyre = sw.kind !== 'none'
  const maker = [sw.brand, sw.model].filter(Boolean).join(' ')
  const wheel = [sw.wheel_type ? t(`spare.wheelTypes.${sw.wheel_type}`) : null, sw.wheel_size || null].filter(Boolean).join(' ')
  return (
    <div className="min-w-0 flex-1 space-y-1.5">
      <div className="font-medium text-zinc-100">{hasTyre ? t(`spare.kinds.${sw.kind}`) : t('spare.noneLine')}</div>

      {hasTyre && (maker || sw.size) && (
        <div className="flex flex-wrap gap-x-3 gap-y-1 text-sm text-zinc-300">
          {maker && <span>{maker}</span>}
          {sw.size && <span className="font-mono text-xs text-zinc-300">{sw.size}</span>}
        </div>
      )}

      <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-xs text-zinc-400">
        {hasTyre && sw.dot && <DotAgeDisplay dot={sw.dot} />}
        {hasTyre && sw.tread_mm !== null && (
          <span className="tabular-nums">{t('spare.fields.tread')}: {fmt.lengthRange(sw.tread_mm, null, 'tread')}</span>
        )}
        {hasTyre && wheel && <span>{t('spare.fields.wheel')}: {wheel}</span>}
        {hasTyre && sw.location && <span>{t('spare.fields.location')}: {t(`spare.locations.${sw.location}`)}</span>}
        {hasTyre && sw.pressure_bar !== null && (
          <span className="tabular-nums">{t('spare.fields.pressure')}: {fmt.pressure(sw.pressure_bar)}</span>
        )}
        {sw.kind === 'space_saver' && sw.max_speed_kmh !== null && (
          <span className="tabular-nums">{t('spare.maxSpeedValue', { speed: fmt.speed(sw.max_speed_kmh, vehicle.odometer_unit) })}</span>
        )}
      </div>

      {(sw.purchase_date || sw.purchase_cost_cents !== null || sw.last_checked_on) && (
        <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-xs text-zinc-400">
          {sw.purchase_date && <span className="tabular-nums">{t('fields.purchaseDate')}: {fmt.date(sw.purchase_date)}</span>}
          {sw.purchase_cost_cents !== null && (
            <span className="tabular-nums">{t('spare.fields.purchaseCost')}: {fmt.money(sw.purchase_cost_cents)}</span>
          )}
          {sw.last_checked_on && <span className="tabular-nums">{t('spare.fields.lastChecked')}: {fmt.date(sw.last_checked_on)}</span>}
        </div>
      )}

      {seesNotes && sw.notes && <RichText text={sw.notes} className="text-xs text-zinc-400" />}
    </div>
  )
}
