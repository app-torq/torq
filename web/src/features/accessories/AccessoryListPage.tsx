import { useState } from 'react'
import { Link, useSearchParams } from 'react-router'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Plus } from 'lucide-react'
import { api } from '../../lib/api'
import { queryKeys } from '../../lib/queryKeys'
import { useFormat } from '../../lib/useFormat'
import { useErrorText } from '../../lib/errors'
import { canOn, useCan } from '../../lib/permissions'
import { vehicleName, type Accessory } from '../../lib/types'
import { Button } from '../../components/Button'
import { Dialog } from '../../components/Dialog'
import { inputClass } from '../../components/Field'
import { Card, EmptyState, ErrorBanner, Loading, PageHeader } from '../../components/ui'
import { useVehicles } from '../vehicles/hooks'
import { AccessoryGroup } from './AccessoriesTab'

const addClass = 'focus-ring inline-flex h-10 items-center gap-2 rounded-md bg-sky-500 px-4 text-sm font-medium text-zinc-950 hover:bg-sky-400'

/** The accessories of all vehicles the user can see (#120), filterable by vehicle. */
export function AccessoryListPage() {
  const { t } = useTranslation('accessories')
  const fmt = useFormat()
  const errorText = useErrorText()
  const seesCosts = useCan('costs.view')
  const [params, setParams] = useSearchParams()
  // All, so archived vehicles' accessories still show their vehicle.
  const vehicles = useVehicles('all')
  const active = useVehicles('false')
  const [picking, setPicking] = useState(false)

  const vehicleId = Number(params.get('vehicle')) || undefined
  const list = useQuery({
    queryKey: queryKeys.accessoriesAll(vehicleId),
    queryFn: () => api.get<{ items: Accessory[]; total_cents: number }>('/accessories', { vehicle_id: vehicleId }),
  })

  const setVehicle = (value: string) => {
    const next = new URLSearchParams(params)
    if (value) next.set('vehicle', value)
    else next.delete('vehicle')
    setParams(next, { replace: true })
  }
  const vehicleById = new Map(vehicles.data?.items.map((v) => [v.id, v]))
  const writable = (active.data?.items ?? []).filter((v) => canOn(v, 'accessories.write'))
  const filtered = vehicleId !== undefined && canOn(vehicleById.get(vehicleId), 'accessories.write') ? vehicleId : undefined
  const target = filtered ?? (writable.length === 1 ? writable[0]?.id : undefined)

  let add = null
  if (target !== undefined) {
    add = (
      <Link to={`/vehicles/${String(target)}/accessories/new`} className={addClass}>
        <Plus size={16} />
        {t('add')}
      </Link>
    )
  } else if (writable.length > 1) {
    add = (
      <Button variant="primary" onClick={() => { setPicking(true) }}>
        <Plus size={16} />
        {t('add')}
      </Button>
    )
  }

  const items = list.data?.items ?? []
  const fitted = items.filter((a) => !a.removed_on)
  const removed = items.filter((a) => a.removed_on)
  const vehicleOf = (a: Accessory) => vehicleById.get(a.vehicle_id)

  return (
    <div>
      <PageHeader title={t('title')} subtitle={t('intro')} actions={add} />
      <div className="mb-4 grid grid-cols-1 gap-2 sm:grid-cols-2 lg:grid-cols-4">
        <select aria-label={t('garage.vehicle')} className={inputClass} value={params.get('vehicle') ?? ''} onChange={(e) => { setVehicle(e.target.value) }}>
          <option value="">{t('garage.allVehicles')}</option>
          {vehicles.data?.items.map((v) => <option key={v.id} value={v.id}>{vehicleName(v)}</option>)}
        </select>
      </div>
      {list.isPending && <Loading />}
      {list.isError && <ErrorBanner message={errorText(list.error)} onRetry={() => void list.refetch()} />}
      {list.isSuccess && items.length === 0 && <EmptyState title={t('empty')} />}
      {list.isSuccess && items.length > 0 && (
        <div className="space-y-6">
          {seesCosts && (
            <Card>
              <div className="flex items-baseline justify-between gap-3">
                <span className="text-sm text-zinc-400">{t('total')}</span>
                <span className="text-lg font-semibold tabular-nums text-zinc-100" data-testid="accessories-total">{fmt.money(list.data.total_cents)}</span>
              </div>
            </Card>
          )}
          <AccessoryGroup title={t('fitted')} items={fitted} vehicleOf={vehicleOf} empty={t('noneFitted')} showVehicle />
          {removed.length > 0 && <AccessoryGroup title={t('removed')} items={removed} vehicleOf={vehicleOf} showVehicle />}
        </div>
      )}
      <Dialog open={picking} onClose={() => { setPicking(false) }} title={t('common:quick.pickVehicle')}>
        <ul className="space-y-1">
          {writable.map((v) => (
            <li key={v.id}>
              <Link to={`/vehicles/${String(v.id)}/accessories/new`} className="focus-ring block rounded-md px-3 py-2 text-sm text-zinc-100 hover:bg-zinc-800">
                {vehicleName(v)}
              </Link>
            </li>
          ))}
        </ul>
      </Dialog>
    </div>
  )
}
