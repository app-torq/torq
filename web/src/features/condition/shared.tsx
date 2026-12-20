import type { QueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { queryKeys } from '../../lib/queryKeys'
import { useFormat } from '../../lib/useFormat'
import type { ConditionAreaCode, ConditionMeasurements, ConditionRating } from '../../lib/types'
import { Badge, type Tone } from '../../components/ui'
import { groupKind, presentIn, type MeasurementGroup } from './measurements'

/** The six areas in the order a report shows them. */
export const conditionAreas: ConditionAreaCode[] = ['body_paint', 'interior', 'underbody_rust', 'leaks', 'tyres', 'brakes']

/** Ratings in the order the selector offers them. */
export const conditionRatings: ConditionRating[] = ['good', 'fair', 'poor', 'not_checked']

export const ratingTone: Record<ConditionRating, Tone> = { good: 'emerald', fair: 'amber', poor: 'red', not_checked: 'zinc' }

export function RatingBadge({ rating }: { rating: ConditionRating }) {
  const { t } = useTranslation('condition')
  return <Badge tone={ratingTone[rating]}>{t(`ratings.${rating}`)}</Badge>
}

/** Refreshes a vehicle's report list and one report after a finding or photo change, and the damage map that links findings. */
export function invalidateCondition(qc: QueryClient, vehicleId: number, reportId?: number): Promise<unknown> {
  return Promise.all([
    qc.invalidateQueries({ queryKey: queryKeys.conditionReports(vehicleId) }),
    invalidateDamageMap(qc, vehicleId),
    ...(reportId ? [qc.invalidateQueries({ queryKey: queryKeys.conditionReport(reportId) })] : []),
  ])
}

/** Measured values of some groups in the user's length unit; nothing when none was measured. */
export function MeasurementList({ measurements, groups }: { measurements: ConditionMeasurements; groups: MeasurementGroup[] }) {
  const { t } = useTranslation('condition')
  const fmt = useFormat()
  const rows = groups.flatMap((g) => {
    const defs = presentIn(measurements, g)
    return defs.length > 0 ? [{ group: g, defs }] : []
  })
  if (rows.length === 0) return null
  return (
    <div className="space-y-2">
      <h3 className="text-xs uppercase tracking-wide text-zinc-400">{t('measurements.title')}</h3>
      <dl className="space-y-1 text-sm">
        {rows.map(({ group, defs }) => (
          <div key={group} className="flex flex-wrap gap-x-3 gap-y-0.5">
            <dt className="text-zinc-400">{t(`measurements.groups.${group}`)}</dt>
            {defs.map((d) => (
              <dd key={d.key} className="tabular-nums text-zinc-200">
                {t('measurements.value', { position: t(`measurements.positions.${d.position}`), value: fmt.lengthRange(measurements[d.key] ?? 0, null, groupKind[group]) })}
              </dd>
            ))}
          </div>
        ))}
      </dl>
    </div>
  )
}

/** Refreshes a vehicle's damage marks and the findings they can link. */
export function invalidateDamageMap(qc: QueryClient, vehicleId: number): Promise<unknown> {
  return Promise.all([
    qc.invalidateQueries({ queryKey: queryKeys.damageMarks(vehicleId) }),
    qc.invalidateQueries({ queryKey: queryKeys.conditionFindings(vehicleId) }),
  ])
}
