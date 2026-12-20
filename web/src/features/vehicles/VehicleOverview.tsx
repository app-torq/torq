import { useState } from 'react'
import { Link, useNavigate } from 'react-router'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Archive, ArchiveRestore, BadgeCheck, Package, Pencil, Trash2, Upload } from 'lucide-react'
import { api } from '../../lib/api'
import { queryKeys } from '../../lib/queryKeys'
import { useFormat } from '../../lib/useFormat'
import { distanceField, powerW, readDistance } from '../../lib/format'
import { useErrorText } from '../../lib/errors'
import { canOn, useCan, useIsAdmin } from '../../lib/permissions'
import { vehicleName, type ListResponse, type OdometerReading } from '../../lib/types'
import { Button } from '../../components/Button'
import { ConfirmDialog } from '../../components/Dialog'
import { Card, DefinitionList, ErrorBanner, Notice } from '../../components/ui'
import { useSession } from '../../app/session'
import { invalidateOdometerDependents } from './hooks'
import { OdometerQuickUpdate } from './OdometerQuickUpdate'
import { VehicleQrCard } from './VehicleQrCard'
import { VehicleAccessCard } from './VehicleAccessCard'
import { SharedWithCard } from './SharedWithCard'
import { AddHourMeter, HourMeterCard } from './HourMeterCard'
import { useVehicleContext } from './VehicleDetailLayout'
import { ReadingHistory, type ReadingKind } from './ReadingHistory'
import { MarkSoldDialog } from './MarkSoldDialog'
import { HandoverDialog } from './HandoverDialog'

export function VehicleOverview() {
  const v = useVehicleContext()
  const { t } = useTranslation('vehicles')
  const fmt = useFormat()
  const { user } = useSession()
  const qc = useQueryClient()
  const navigate = useNavigate()
  const errorText = useErrorText()
  const [deleting, setDeleting] = useState(false)
  const [selling, setSelling] = useState(false)
  const [handingOver, setHandingOver] = useState(false)
  const canEdit = canOn(v, 'vehicles.edit')
  const canDelete = canOn(v, 'vehicles.delete')
  const canImportRecords = canOn(v, 'service_logs.write') || canOn(v, 'repairs.write') || canOn(v, 'accessories.write')
  const isAdmin = useIsAdmin()
  const seesIds = useCan('vehicle_ids.view')
  const canExport = canOn(v, 'history.export')
  const sale = v.sale ?? null

  const readings = useQuery({
    queryKey: queryKeys.odometerReadings(v.id),
    queryFn: () => api.get<ListResponse<OdometerReading>>(`/vehicles/${v.id}/odometer-readings`),
    enabled: v.has_odometer,
  })

  const archive = useMutation({
    mutationFn: () => api.post(`/vehicles/${v.id}/${v.archived ? 'unarchive' : 'archive'}`),
    onSuccess: () => invalidateOdometerDependents(qc),
  })
  const remove = useMutation({
    mutationFn: () => api.del(`/vehicles/${v.id}`, { confirm_name: vehicleName(v) }),
    onSuccess: async () => {
      qc.removeQueries({ queryKey: queryKeys.vehicle(v.id) })
      await invalidateOdometerDependents(qc)
      void navigate('/vehicles')
    },
  })

  const odometerKind: ReadingKind = {
    path: `/vehicles/${v.id}/odometer-readings`,
    field: 'odometer_km',
    codePrefix: 'odometer',
    unitLabel: t(`common:units.${v.odometer_unit}`),
    decimal: false,
    format: (km) => fmt.distance(km, v.odometer_unit),
    toInput: (km) => distanceField(km, v.odometer_unit, user.number_format).text,
    parse: (text, km) => readDistance(text, distanceField(km, v.odometer_unit, user.number_format), v.odometer_unit, user.number_format),
    current: v.current_odometer_km,
  }

  const none = t('common:state.none')
  // "Sold on 18 Dec 2026 at 142,300 km for €6,500"; parts the sale doesn't have are left out.
  const saleText = sale
    ? t(`sale.summary${sale.odometer_km !== null ? 'Odometer' : ''}${sale.price_cents !== null ? 'Price' : ''}`, {
        date: fmt.date(sale.sold_on),
        odometer: sale.odometer_km !== null ? fmt.distance(sale.odometer_km, v.odometer_unit) : '',
        price: sale.price_cents !== null ? fmt.money(sale.price_cents) : '',
      })
    : ''
  return (
    <div className="grid grid-cols-1 gap-6 lg:grid-cols-2">
      {v.shared_by && (
        <div className="lg:col-span-2">
          <Notice>{t('sharedWith.sharedByYou', { name: v.shared_by.display_name })}</Notice>
        </div>
      )}
      <Card
        title={t('details')}
        actions={
          canImportRecords ? (
            <Link
              to={`/vehicles/${v.id}/import`}
              className="focus-ring inline-flex h-8 items-center gap-1.5 rounded-md border border-zinc-700 bg-zinc-900 px-2.5 text-sm font-medium text-zinc-100 hover:bg-zinc-800"
            >
              <Upload size={14} aria-hidden />
              {t('importRecords')}
            </Link>
          ) : undefined
        }
      >
        <DefinitionList
          items={[
            { label: t('fields.vehicleType'), value: t(`vehicleType.${v.vehicle_type === 'motorcycle' ? 'motorcycle' : 'car'}`) },
            { label: t('fields.make'), value: v.make },
            { label: t('fields.model'), value: v.model },
            { label: t('fields.chassisCode'), value: v.chassis_code || none },
            { label: t('fields.engineCode'), value: v.engine_code || none },
            { label: t('fields.displacement'), value: v.displacement_cc != null ? <span className="tabular-nums">{fmt.displacement(v.displacement_cc, v.displacement_unit)}</span> : none },
            { label: t('fields.power'), value: v.power_kw != null ? <span className="tabular-nums">{fmt.power(powerW(v) ?? 0, v.power_unit)}</span> : none },
            { label: t('fields.fuelType'), value: v.fuel_type ? t(`fuel.${v.fuel_type}`) : none },
            { label: t('fields.hsnTsn'), value: v.hsn || v.tsn ? <span className="font-mono">{`${v.hsn ?? '—'} / ${v.tsn ?? '—'}`}</span> : none },
            { label: t('fields.modelYear'), value: v.model_year ?? none },
            ...(seesIds ? [
              { label: t('fields.licensePlate'), value: v.license_plate ?? none },
              { label: t('fields.vin'), value: <span className="font-mono">{v.vin ?? none}</span> },
            ] : []),
            ...(v.has_odometer ? [{ label: t('fields.odometer'), value: <span className="tabular-nums">{fmt.distance(v.current_odometer_km, v.odometer_unit)}</span> }] : []),
            ...v.hour_meters.map((m) => ({ label: m.name, value: <span className="tabular-nums">{fmt.hours(m.current_hours)}</span> })),
          ]}
        />
      </Card>
      {v.has_odometer && (
      <Card title={t('odometer.title')}>
        <div className="space-y-4">
          {!v.archived && canEdit && <OdometerQuickUpdate vehicle={v} />}
          <div>
            <h3 className="mb-2 text-xs uppercase tracking-wide text-zinc-400">{t('odometer.history')}</h3>
            {readings.isError && <ErrorBanner message={errorText(readings.error)} />}
            {readings.data && (
              <ReadingHistory
                rows={readings.data.items.map((r) => ({ ...r, value: r.odometer_km, original_value: r.original_odometer_km }))}
                kind={odometerKind}
                editable={!v.archived && canEdit}
              />
            )}
          </div>
        </div>
      </Card>
      )}
      {v.hour_meters.map((m) => <HourMeterCard key={m.id} vehicle={v} meter={m} />)}
      {v.has_odometer && v.hour_meters.length === 0 && !v.archived && canEdit && <AddHourMeter vehicle={v} />}
      <VehicleQrCard vehicle={v} />
      {isAdmin ? <VehicleAccessCard vehicle={v} /> : <SharedWithCard vehicle={v} />}
      {(canEdit || canDelete || canExport) && (
      <Card className="lg:col-span-2">
        {sale && (
          <p className="mb-3 flex items-center gap-2 text-sm font-medium text-zinc-100">
            <BadgeCheck size={16} className="shrink-0 text-emerald-400" aria-hidden />
            {saleText}
          </p>
        )}
        <div className="flex flex-wrap items-center justify-between gap-3">
          <p className="max-w-xl text-sm text-zinc-400">{sale ? t('sale.restoreHint') : t('archiveHint')}</p>
          <div className="flex flex-wrap gap-2">
            {canExport && (
              <Button onClick={() => { setHandingOver(true) }}>
                <Package size={16} />
                {t('handover.open')}
              </Button>
            )}
            {canEdit && (
              <Button onClick={() => { setSelling(true) }}>
                {sale ? <Pencil size={16} /> : <BadgeCheck size={16} />}
                {sale ? t('sale.correct') : t('sale.markSold')}
              </Button>
            )}
            {canEdit && (
              <Button onClick={() => { archive.mutate() }} disabled={archive.isPending}>
                {v.archived ? <ArchiveRestore size={16} /> : <Archive size={16} />}
                {v.archived ? t('actions.unarchive') : t('actions.archive')}
              </Button>
            )}
            {canDelete && (
              <Button variant="danger" onClick={() => { setDeleting(true) }}>
                <Trash2 size={16} />
                {t('actions.delete')}
              </Button>
            )}
          </div>
        </div>
        {archive.isError && <div className="mt-3"><ErrorBanner message={errorText(archive.error)} /></div>}
      </Card>
      )}
      <MarkSoldDialog open={selling} onClose={() => { setSelling(false) }} vehicle={v} onHandover={() => { setHandingOver(true) }} />
      <HandoverDialog open={handingOver} onClose={() => { setHandingOver(false) }} vehicle={v} />
      <ConfirmDialog
        open={deleting}
        title={t('deleteTitle')}
        body={t('deleteBody', { name: vehicleName(v) })}
        confirmLabel={t('common:actions.delete')}
        danger
        typeToConfirm={vehicleName(v)}
        busy={remove.isPending}
        error={remove.isError ? errorText(remove.error) : undefined}
        onConfirm={() => { remove.mutate() }}
        onClose={() => { setDeleting(false); remove.reset() }}
      />
    </div>
  )
}
