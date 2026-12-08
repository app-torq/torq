import { Link } from 'react-router'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Plus } from 'lucide-react'
import { api } from '../../lib/api'
import { queryKeys } from '../../lib/queryKeys'
import { useFormat } from '../../lib/useFormat'
import { useErrorText } from '../../lib/errors'
import { canOn, useCan } from '../../lib/permissions'
import { vehicleName, type Accessory, type Vehicle } from '../../lib/types'
import { Badge, Card, EmptyState, ErrorBanner, Loading } from '../../components/ui'
import { useVehicleContext } from '../vehicles/VehicleDetailLayout'
import { accessoryReading } from './reading'

/** The vehicle's accessories: what's fitted, what was removed, and what they cost (#56). */
export function AccessoriesTab() {
  const vehicle = useVehicleContext()
  const { t } = useTranslation('accessories')
  const fmt = useFormat()
  const errorText = useErrorText()
  const seesCosts = useCan('costs.view')
  const list = useQuery({
    queryKey: queryKeys.accessories(vehicle.id),
    queryFn: () => api.get<{ items: Accessory[]; total_cents: number }>(`/vehicles/${vehicle.id}/accessories`),
  })
  const canAdd = canOn(vehicle, 'accessories.write')
  const addLink = (
    <Link
      to={`/vehicles/${vehicle.id}/accessories/new`}
      className="focus-ring inline-flex h-10 items-center gap-2 rounded-md bg-sky-500 px-4 text-sm font-medium text-zinc-950 hover:bg-sky-400"
    >
      <Plus size={15} />
      {t('add')}
    </Link>
  )

  if (list.isPending) return <Loading />
  if (list.isError) return <ErrorBanner message={errorText(list.error)} onRetry={() => void list.refetch()} />
  const items = list.data.items
  const fitted = items.filter((a) => !a.removed_on)
  const removed = items.filter((a) => a.removed_on)

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h2 className="text-base font-semibold text-zinc-100">{t('title')}</h2>
          <p className="text-sm text-zinc-400">{t('intro')}</p>
        </div>
        {canAdd && items.length > 0 && addLink}
      </div>
      {items.length === 0 ? (
        <EmptyState title={t('empty')} action={canAdd ? addLink : undefined} />
      ) : (
        <>
          {seesCosts && (
            <Card>
              <div className="flex items-baseline justify-between gap-3">
                <span className="text-sm text-zinc-400">{t('total')}</span>
                <span className="text-lg font-semibold tabular-nums text-zinc-100" data-testid="accessories-total">{fmt.money(list.data.total_cents)}</span>
              </div>
            </Card>
          )}
          <AccessoryGroup title={t('fitted')} items={fitted} vehicleOf={() => vehicle} empty={t('noneFitted')} />
          {removed.length > 0 && <AccessoryGroup title={t('removed')} items={removed} vehicleOf={() => vehicle} />}
        </>
      )}
    </div>
  )
}

interface GroupProps {
  title: string
  items: Accessory[]
  /** The accessory's vehicle, for its odometer unit and name. */
  vehicleOf: (a: Accessory) => Vehicle | undefined
  empty?: string
  /** Name the vehicle on each row, for the garage-wide list. */
  showVehicle?: boolean
}

/** A titled list of accessories, e.g. the fitted or the removed ones. */
export function AccessoryGroup({ title, items, vehicleOf, empty, showVehicle = false }: GroupProps) {
  return (
    <section aria-label={title} className="space-y-2">
      <h3 className="text-sm font-medium text-zinc-300">{title}</h3>
      {items.length === 0 ? <p className="text-sm text-zinc-400">{empty}</p> : (
        <ul className="space-y-2">
          {items.map((a) => <AccessoryRow key={a.id} accessory={a} vehicle={vehicleOf(a)} showVehicle={showVehicle} />)}
        </ul>
      )}
    </section>
  )
}

function AccessoryRow({ accessory: a, vehicle, showVehicle }: { accessory: Accessory; vehicle: Vehicle | undefined; showVehicle: boolean }) {
  const { t } = useTranslation('accessories')
  const fmt = useFormat()
  const seesCosts = useCan('costs.view')
  const maker = [a.manufacturer, a.model].filter(Boolean).join(' ')
  const reading = vehicle ? accessoryReading(fmt, vehicle, a) : ''
  const hasCost = a.part_cost_cents !== null || a.installation_cost_cents !== null
  return (
    <li>
      <Link
        to={`/vehicles/${a.vehicle_id}/accessories/${a.id}`}
        className="focus-ring flex flex-wrap items-start justify-between gap-3 rounded-lg border border-zinc-800 bg-zinc-900 px-4 py-3 hover:border-zinc-700"
      >
        <div className="min-w-0 space-y-1">
          <div className="font-medium text-zinc-100">{a.name}</div>
          {showVehicle && vehicle && <div className="text-sm text-zinc-300">{vehicleName(vehicle)}</div>}
          {maker && <div className="text-sm text-zinc-400">{maker}</div>}
          <div className="flex flex-wrap gap-x-3 gap-y-1 text-xs text-zinc-400">
            <span>{a.removed_on ? t('installedToRemoved', { from: fmt.date(a.installed_on), to: fmt.date(a.removed_on) }) : t('installedOn', { date: fmt.date(a.installed_on) })}</span>
            {reading && <span className="tabular-nums">{reading}</span>}
          </div>
        </div>
        <div className="flex flex-col items-end gap-1 text-sm">
          {seesCosts && hasCost && <span className="tabular-nums text-zinc-200">{fmt.money(a.total_cents)}</span>}
          {a.warranty_until && (
            a.warranty_expired
              ? <Badge tone="amber">{t('warrantyExpired', { date: fmt.date(a.warranty_until) })}</Badge>
              : <span className="text-xs text-zinc-400">{t('warrantyUntil', { date: fmt.date(a.warranty_until) })}</span>
          )}
        </div>
      </Link>
    </li>
  )
}
