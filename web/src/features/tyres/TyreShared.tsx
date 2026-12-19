import { useState } from 'react'
import { Link } from 'react-router'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Pencil, Plus, Trash2 } from 'lucide-react'
import { api } from '../../lib/api'
import { queryKeys } from '../../lib/queryKeys'
import { useFormat } from '../../lib/useFormat'
import { useErrorText } from '../../lib/errors'
import { useCan } from '../../lib/permissions'
import type { TyreSeason, TyreSet, TyreSwap, Vehicle } from '../../lib/types'
import { IconButton } from '../../components/Button'
import { ConfirmDialog } from '../../components/Dialog'
import { Badge } from '../../components/ui'
import { mountedStatusKey, tyreSwapAxleLabel, tyreSwapSetsLine } from '../reports/tyreLines'
import { parseDotAge, treadStatus, tyreReading } from './dot'
import { RichText } from '../../components/RichText'

export function SeasonBadge({ season }: { season: TyreSeason }) {
  const { t } = useTranslation('tyres')
  return <Badge tone="zinc">{t(`seasons.${season}`)}</Badge>
}

export function SetStatusBadge({ set }: { set: Pick<TyreSet, 'mounted' | 'mounted_axle' | 'retired'> }) {
  const { t } = useTranslation('tyres')
  if (set.mounted) return <Badge tone="emerald">{t(mountedStatusKey(set.mounted_axle))}</Badge>
  if (set.retired) return <Badge tone="zinc">{t('status.retired')}</Badge>
  return <Badge tone="sky">{t('status.stored')}</Badge>
}

export function TreadStatusBadge({ minDepthMM, season }: { minDepthMM: number | null; season: TyreSeason }) {
  const { t } = useTranslation('tyres')
  const status = treadStatus(minDepthMM, season)
  if (status === 'critical') return <Badge tone="red">{t('tread.critical')}</Badge>
  if (status === 'low') return <Badge tone="amber">{t('tread.low')}</Badge>
  return null
}

/** Displays a DOT code, its computed age, and an amber/red badge when 6+ or 10+ years old. */
export function DotAgeDisplay({ dot, prefix }: { dot: string; prefix?: string }) {
  const { t } = useTranslation('tyres')
  if (!dot) return null
  const parsed = parseDotAge(dot)
  const ageText = parsed
    ? (parsed.ageYears === 0 ? t('dotAge.lessThanYear') : t('dotAge.year', { count: parsed.ageYears }))
    : null
  const label = ageText ? t('dotAge.label', { dot, age: ageText }) : `DOT ${dot}`
  return (
    <span className="inline-flex flex-wrap items-center gap-1.5">
      <span>{prefix ? `${prefix}: ${label}` : label}</span>
      {parsed?.status === 'old' && <Badge tone="red">{t('dotAge.old')}</Badge>}
      {parsed?.status === 'caution' && <Badge tone="amber">{t('dotAge.caution')}</Badge>}
    </span>
  )
}

interface SwapHistoryListProps {
  vehicle: Vehicle
  swaps: TyreSwap[]
  canWrite: boolean
  canDelete: boolean
  onEdit: (swap: TyreSwap) => void
  linkSets?: boolean
}

/** Chronological list of tyre swap events with permission-gated edit and delete actions. */
export function SwapHistoryList({ vehicle, swaps, canWrite, canDelete, onEdit, linkSets = false }: SwapHistoryListProps) {
  const { t } = useTranslation('tyres')
  const fmt = useFormat()
  const qc = useQueryClient()
  const errorText = useErrorText()
  const seesNotes = useCan('notes.view')
  const [deleting, setDeleting] = useState<TyreSwap | null>(null)

  const remove = useMutation({
    mutationFn: (id: number) => api.del(`/tyre-swaps/${id}`),
    onSuccess: async () => {
      setDeleting(null)
      await Promise.all([
        qc.invalidateQueries({ queryKey: queryKeys.tyreSets(vehicle.id) }),
        qc.invalidateQueries({ queryKey: queryKeys.tyreSwaps(vehicle.id) }),
        qc.invalidateQueries({ queryKey: ['tyre-sets'] }),
        qc.invalidateQueries({ queryKey: queryKeys.timeline(vehicle.id) }),
        qc.invalidateQueries({ queryKey: queryKeys.reports }),
      ])
    },
  })

  if (swaps.length === 0) {
    return <p className="text-sm text-zinc-400">{t('swaps.empty')}</p>
  }

  return (
    <>
      <ul className="space-y-2">
        {swaps.map((sw) => {
          const reading = tyreReading(fmt, vehicle, sw)
          const setsLine = tyreSwapSetsLine(sw, t)
          const axleLabel = tyreSwapAxleLabel(sw.axle, t)
          return (
            <li
              key={sw.id}
              className="flex flex-wrap items-start justify-between gap-3 rounded-lg border border-zinc-800 bg-zinc-900 px-4 py-3"
            >
              <div className="min-w-0 space-y-1">
                <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-sm">
                  <span className="font-medium tabular-nums text-zinc-100">{fmt.date(sw.swapped_on)}</span>
                  {linkSets ? (
                    <span className="flex flex-wrap items-center gap-x-2 text-zinc-300">
                      {sw.mounted_set_name && (
                        sw.mounted_set_id !== null
                          ? <Link to={`/vehicles/${vehicle.id}/tyres/${sw.mounted_set_id}`} className="focus-ring rounded text-sky-300 hover:underline">{t('swaps.mountedLabel', { name: sw.mounted_set_name })}</Link>
                          : <span>{t('swaps.mountedLabel', { name: sw.mounted_set_name })}</span>
                      )}
                      {sw.mounted_set_name && sw.unmounted_set_name && <span aria-hidden>·</span>}
                      {sw.unmounted_set_name && (
                        sw.unmounted_set_id !== null
                          ? <Link to={`/vehicles/${vehicle.id}/tyres/${sw.unmounted_set_id}`} className="focus-ring rounded text-sky-300 hover:underline">{t('swaps.unmountedLabel', { name: sw.unmounted_set_name })}</Link>
                          : <span>{t('swaps.unmountedLabel', { name: sw.unmounted_set_name })}</span>
                      )}
                      {axleLabel && (sw.mounted_set_name || sw.unmounted_set_name) && (
                        <>
                          <span aria-hidden>·</span>
                          <span>{axleLabel}</span>
                        </>
                      )}
                    </span>
                  ) : (
                    setsLine && <span className="text-zinc-300">{setsLine}</span>
                  )}
                </div>
                {reading && <div className="text-xs tabular-nums text-zinc-400">{reading}</div>}
                {sw.service_log_id !== null && (
                  <Link to={`/service/${sw.service_log_id}`} className="focus-ring inline-block rounded text-xs text-sky-300 hover:underline">
                    {t('swaps.serviceLogLink')}
                  </Link>
                )}
                {seesNotes && sw.notes && <RichText text={sw.notes} className="text-xs text-zinc-400" />}
              </div>
              {(canWrite || canDelete) && (
                <div className="flex items-center gap-1">
                  {canWrite && (
                    <IconButton aria-label={t('common:actions.edit')} onClick={() => { onEdit(sw) }}>
                      <Pencil size={15} />
                    </IconButton>
                  )}
                  {canDelete && (
                    <IconButton aria-label={t('common:actions.delete')} onClick={() => { setDeleting(sw) }}>
                      <Trash2 size={15} />
                    </IconButton>
                  )}
                </div>
              )}
            </li>
          )
        })}
      </ul>
      <ConfirmDialog
        open={deleting !== null}
        title={t('swaps.deleteTitle')}
        body={deleting ? t('swaps.deleteBody', { date: fmt.date(deleting.swapped_on) }) : ''}
        confirmLabel={t('common:actions.delete')}
        danger
        busy={remove.isPending}
        error={remove.isError ? errorText(remove.error) : undefined}
        onConfirm={() => { if (deleting) remove.mutate(deleting.id) }}
        onClose={() => { setDeleting(null); remove.reset() }}
      />
    </>
  )
}

export function AddTyreSetLink({ vehicleId }: { vehicleId: number }) {
  const { t } = useTranslation('tyres')
  return (
    <Link
      to={`/vehicles/${vehicleId}/tyres/new`}
      className="focus-ring inline-flex h-10 items-center gap-2 rounded-md bg-sky-500 px-4 text-sm font-medium text-zinc-950 hover:bg-sky-400"
    >
      <Plus size={15} />
      {t('add')}
    </Link>
  )
}
