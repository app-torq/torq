import { useState, type ReactNode } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Pencil, Plus, Trash2 } from 'lucide-react'
import { deleteFillUp, listFillUps } from '../../lib/api'
import { queryKeys } from '../../lib/queryKeys'
import { useFormat } from '../../lib/useFormat'
import { useErrorText } from '../../lib/errors'
import { canOn, useCan } from '../../lib/permissions'
import { ECONOMY, economyIn } from '../../lib/units'
import type { FillUp, FillUpSummary, Vehicle } from '../../lib/types'
import { useSession } from '../../app/session'
import { NotFoundPage } from '../../app/NotFoundPage'
import { Button, IconButton } from '../../components/Button'
import { ConfirmDialog } from '../../components/Dialog'
import { Badge, EmptyState, ErrorBanner, Loading, Table } from '../../components/ui'
import { useVehicleContext } from '../vehicles/VehicleDetailLayout'
import { EconomyChart, type EconomyPoint } from './EconomyChart'
import { FillUpDialog } from './FillUpDialog'

/** Vehicle Fuel tab (#184): summary, economy trend and the fill-ups. Shown only while fuel logging is on. */
export function FuelPage() {
  const vehicle = useVehicleContext()
  if (vehicle.fuel_logging !== true) return <NotFoundPage />
  return <FuelTab vehicle={vehicle} />
}

type DialogState = { fillUp?: FillUp } | null

function FuelTab({ vehicle }: { vehicle: Vehicle }) {
  const { t } = useTranslation('fuel')
  const errorText = useErrorText()
  const canWrite = canOn(vehicle, 'fuel.write')
  const canDelete = canOn(vehicle, 'fuel.delete')
  const [dialog, setDialog] = useState<DialogState>(null)
  const [deleting, setDeleting] = useState<FillUp | null>(null)

  const query = useQuery({ queryKey: queryKeys.fillUps(vehicle.id), queryFn: () => listFillUps(vehicle.id) })

  if (query.isPending) return <Loading />
  if (query.isError) return <ErrorBanner message={errorText(query.error)} onRetry={() => void query.refetch()} />

  const { items, summary } = query.data
  const addButton = canWrite ? (
    <Button variant="primary" onClick={() => { setDialog({}) }}>
      <Plus size={15} />
      {t('add')}
    </Button>
  ) : undefined

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h2 className="text-base font-semibold text-zinc-100">{t('title')}</h2>
          <p className="text-sm text-zinc-400">{t('intro')}</p>
        </div>
        {items.length > 0 && addButton}
      </div>

      {items.length === 0 ? (
        <EmptyState title={t('empty')} action={addButton} />
      ) : (
        <>
          <Summary vehicle={vehicle} summary={summary} />
          {vehicle.has_odometer && <Trend items={items} />}
          <FillUpList
            vehicle={vehicle}
            items={items}
            onEdit={canWrite ? (f) => { setDialog({ fillUp: f }) } : undefined}
            onDelete={canDelete ? setDeleting : undefined}
          />
        </>
      )}

      {dialog && (
        <FillUpDialog open onClose={() => { setDialog(null) }} vehicle={vehicle} {...(dialog.fillUp ? { fillUp: dialog.fillUp } : {})} />
      )}
      <DeleteDialog fillUp={deleting} onClose={() => { setDeleting(null) }} />
    </div>
  )
}

function Stat({ label, value, detail }: { label: string; value: ReactNode; detail?: ReactNode }) {
  return (
    <div className="rounded-lg border border-zinc-800 bg-zinc-900 px-4 py-3">
      <dt className="text-xs uppercase tracking-wide text-zinc-400">{label}</dt>
      <dd className="mt-1 text-lg font-semibold tabular-nums text-zinc-100">{value}</dd>
      {detail && <dd className="text-xs text-zinc-400">{detail}</dd>}
    </div>
  )
}

/** Totals and the average economy: measured fuel over measured distance, not the mean of the figures. */
function Summary({ vehicle, summary }: { vehicle: Vehicle; summary: FillUpSummary }) {
  const { t } = useTranslation('fuel')
  const fmt = useFormat()
  const seesCosts = useCan('costs.view')
  const average = vehicle.has_odometer ? fmt.economy(summary.measured_distance_km, summary.measured_volume_ml) : null
  return (
    <section aria-label={t('summary.label')} className="space-y-2">
      <dl className="grid grid-cols-2 gap-3 lg:grid-cols-4">
        {average && <Stat label={t('summary.economy')} value={average} />}
        {seesCosts && <Stat label={t('summary.cost')} value={fmt.money(summary.total_cost_cents)} />}
        <Stat label={t('summary.volume')} value={fmt.fuelVolume(summary.total_volume_ml)} detail={t('summary.count', { count: summary.count })} />
        {average && <Stat label={t('summary.distance')} value={fmt.distance(summary.measured_distance_km, vehicle.odometer_unit)} />}
      </dl>
      {vehicle.has_odometer && !average && <p className="text-sm text-zinc-400">{t('summary.needsTwoFull')}</p>}
    </section>
  )
}

/** The economy chart, from two figures on. */
function Trend({ items }: { items: FillUp[] }) {
  const { t } = useTranslation('fuel')
  const fmt = useFormat()
  const { user } = useSession()
  const unit = user.fuel_economy_unit ?? 'l_per_100km'
  const points: EconomyPoint[] = items
    .flatMap((f) => {
      if (f.economy_distance_km === null || f.economy_volume_ml === null) return []
      const value = economyIn(f.economy_distance_km, f.economy_volume_ml, unit)
      const text = fmt.economy(f.economy_distance_km, f.economy_volume_ml)
      return value === null || text === null ? [] : [{ date: f.fill_date, value, text, odometer: f.odometer_km ?? 0 }]
    })
    // The list is newest first; the chart runs oldest first.
    .sort((a, b) => (a.date === b.date ? a.odometer - b.odometer : a.date < b.date ? -1 : 1))
  if (points.length < 2) return null
  return (
    <section aria-label={t('chart.title')} className="space-y-2 rounded-lg border border-zinc-800 bg-zinc-900 p-4">
      <h3 className="text-sm font-medium text-zinc-300">{t('chart.title')}</h3>
      <EconomyChart points={points} unitLabel={t(`common:units.${ECONOMY[unit].label}`)} />
    </section>
  )
}

interface ListProps {
  vehicle: Vehicle
  items: FillUp[]
  onEdit?: ((f: FillUp) => void) | undefined
  onDelete?: ((f: FillUp) => void) | undefined
}

function Markers({ fillUp }: { fillUp: FillUp }) {
  const { t } = useTranslation('fuel')
  if (fillUp.full_tank && !fillUp.missed_previous) return null
  return (
    <span className="inline-flex flex-wrap gap-1">
      {!fillUp.full_tank && <Badge>{t('markers.partial')}</Badge>}
      {fillUp.missed_previous && <Badge tone="amber">{t('markers.missedPrevious')}</Badge>}
    </span>
  )
}

function Actions({ fillUp, onEdit, onDelete }: { fillUp: FillUp; onEdit?: ((f: FillUp) => void) | undefined; onDelete?: ((f: FillUp) => void) | undefined }) {
  const { t } = useTranslation('fuel')
  if (!onEdit && !onDelete) return null
  return (
    <div className="flex items-center gap-1">
      {onEdit && (
        <IconButton aria-label={t('common:actions.edit')} onClick={() => { onEdit(fillUp) }}>
          <Pencil size={15} />
        </IconButton>
      )}
      {onDelete && (
        <IconButton aria-label={t('common:actions.delete')} onClick={() => { onDelete(fillUp) }}>
          <Trash2 size={15} />
        </IconButton>
      )}
    </div>
  )
}

/** Fill-ups as a table on wide screens and stacked cards on narrow ones. */
function FillUpList({ vehicle, items, onEdit, onDelete }: ListProps) {
  const { t } = useTranslation('fuel')
  const fmt = useFormat()
  const seesCosts = useCan('costs.view')
  const seesNotes = useCan('notes.view')
  const none = t('list.none')
  const odometer = (f: FillUp) => (f.odometer_km === null ? none : fmt.distance(f.odometer_km, vehicle.odometer_unit))
  const price = (f: FillUp) => (f.price_per_l_cents === null ? none : fmt.fuelPrice(f.price_per_l_cents))
  const total = (f: FillUp) => (f.total_cost_cents === null ? none : fmt.money(f.total_cost_cents))
  const economy = (f: FillUp) =>
    (f.economy_distance_km === null || f.economy_volume_ml === null ? null : fmt.economy(f.economy_distance_km, f.economy_volume_ml)) ?? none
  const hasActions = Boolean(onEdit ?? onDelete)

  return (
    <section aria-label={t('list.label')} className="space-y-2">
      <div className="hidden md:block">
        <Table>
          <thead>
            <tr>
              <th>{t('list.date')}</th>
              {vehicle.has_odometer && <th className="text-right">{t('list.odometer')}</th>}
              <th className="text-right">{t('list.volume')}</th>
              {seesCosts && <th className="text-right">{t('list.price')}</th>}
              {seesCosts && <th className="text-right">{t('list.total')}</th>}
              {vehicle.has_odometer && <th className="text-right">{t('list.economy')}</th>}
              <th />
              {seesNotes && <th>{t('list.notes')}</th>}
              {hasActions && <th><span className="sr-only">{t('list.actions')}</span></th>}
            </tr>
          </thead>
          <tbody>
            {items.map((f) => (
              <tr key={f.id}>
                <td className="tabular-nums">{fmt.date(f.fill_date)}</td>
                {vehicle.has_odometer && <td className="text-right tabular-nums">{odometer(f)}</td>}
                <td className="text-right tabular-nums">{fmt.fuelVolume(f.volume_ml)}</td>
                {seesCosts && <td className="text-right tabular-nums">{price(f)}</td>}
                {seesCosts && <td className="text-right tabular-nums">{total(f)}</td>}
                {vehicle.has_odometer && <td className="text-right tabular-nums">{economy(f)}</td>}
                <td><Markers fillUp={f} /></td>
                {seesNotes && <td className="max-w-64 truncate text-zinc-400" title={f.notes}>{f.notes}</td>}
                {hasActions && <td><Actions fillUp={f} onEdit={onEdit} onDelete={onDelete} /></td>}
              </tr>
            ))}
          </tbody>
        </Table>
      </div>
      <ul className="space-y-2 md:hidden">
        {items.map((f) => (
          <li key={f.id} className="flex items-start justify-between gap-3 rounded-lg border border-zinc-800 bg-zinc-900 px-4 py-3">
            <div className="min-w-0 space-y-1 text-sm">
              <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
                <span className="font-medium tabular-nums text-zinc-100">{fmt.date(f.fill_date)}</span>
                <Markers fillUp={f} />
              </div>
              <div className="flex flex-wrap gap-x-3 gap-y-1 tabular-nums text-zinc-300">
                <span>{fmt.fuelVolume(f.volume_ml)}</span>
                {seesCosts && f.total_cost_cents !== null && <span>{total(f)}</span>}
                {seesCosts && f.price_per_l_cents !== null && <span className="text-zinc-400">{price(f)}</span>}
              </div>
              {vehicle.has_odometer && (
                <div className="flex flex-wrap gap-x-3 gap-y-1 text-xs tabular-nums text-zinc-400">
                  <span>{t('list.odometer')}: {odometer(f)}</span>
                  <span>{t('list.economy')}: {economy(f)}</span>
                </div>
              )}
              {seesNotes && f.notes && <p className="break-words text-xs text-zinc-400">{f.notes}</p>}
            </div>
            <Actions fillUp={f} onEdit={onEdit} onDelete={onDelete} />
          </li>
        ))}
      </ul>
    </section>
  )
}

function DeleteDialog({ fillUp, onClose }: { fillUp: FillUp | null; onClose: () => void }) {
  const { t } = useTranslation('fuel')
  const fmt = useFormat()
  const qc = useQueryClient()
  const errorText = useErrorText()
  const remove = useMutation({
    mutationFn: (id: number) => deleteFillUp(id),
    onSuccess: async () => {
      await Promise.all([
        qc.invalidateQueries({ queryKey: queryKeys.vehicles }),
        qc.invalidateQueries({ queryKey: queryKeys.reports }),
        qc.invalidateQueries({ queryKey: queryKeys.dashboard }),
      ])
      onClose()
    },
  })
  return (
    <ConfirmDialog
      open={fillUp !== null}
      title={t('deleteTitle')}
      body={fillUp ? t('deleteBody', { date: fmt.date(fillUp.fill_date) }) : ''}
      confirmLabel={t('common:actions.delete')}
      danger
      busy={remove.isPending}
      error={remove.isError ? errorText(remove.error) : undefined}
      onConfirm={() => { if (fillUp) remove.mutate(fillUp.id) }}
      onClose={() => { onClose(); remove.reset() }}
    />
  )
}
