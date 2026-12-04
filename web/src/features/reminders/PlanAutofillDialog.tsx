import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { ExternalLink } from 'lucide-react'
import { useFormat } from '../../lib/useFormat'
import type { DistanceUnit, ServiceCategory, ServicePlanAutofill } from '../../lib/types'
import { Button } from '../../components/Button'
import { Checkbox } from '../../components/Field'
import { Dialog } from '../../components/Dialog'
import { Notice } from '../../components/ui'
import { categoryLabel } from '../service-log/hooks'
import { intervalText } from './dueText'
import type { PlanSuggestion } from './servicePlan'

/** A suggestion as the dialog lists it. */
export interface SuggestionRow extends PlanSuggestion {
  sourceUrl: string | null
  sourceName: string | null
  /** The plan's current intervals for the category, null when it isn't in the plan. */
  current: { km: number | null; months: number | null; hours: number | null } | null
}

/** The dialog's rows in plan order, then the categories not in the plan; none ticked. */
export function suggestionRows(
  items: ServicePlanAutofill['items'],
  current: Map<number, { km: number | null; months: number | null; hours: number | null }>,
  order: number[],
): SuggestionRow[] {
  const rows = Object.entries(items).map(([id, s]) => ({
    categoryId: Number(id), km: s.interval_km, months: s.interval_months, hours: s.interval_hours,
    sourceUrl: s.source_url, sourceName: s.source_name, current: current.get(Number(id)) ?? null,
  }))
  const rank = (id: number) => {
    const i = order.indexOf(id)
    return i < 0 ? order.length : i
  }
  return rows.sort((a, b) => rank(a.categoryId) - rank(b.categoryId) || a.categoryId - b.categoryId)
}

/**
 * Lists the plan auto-fill's suggestions with their sources; the ticked ones
 * go into the form, and nothing is saved until the plan is saved.
 */
export function PlanAutofillDialog({ rows, categories, unit, onApply, onClose }: {
  rows: SuggestionRow[]
  categories: Map<number, ServiceCategory>
  unit: DistanceUnit
  onApply: (picks: PlanSuggestion[]) => void
  onClose: () => void
}) {
  const { t } = useTranslation('reminders')
  const fmt = useFormat()
  const [ticked, setTicked] = useState<ReadonlySet<number>>(new Set())
  const interval = (v: { km: number | null; months: number | null; hours: number | null }) =>
    intervalText({ interval_km: v.km, interval_months: v.months, interval_hours: v.hours, interval_days: null }, t, fmt, unit)
  const toggle = (id: number, on: boolean) => {
    setTicked((prev) => {
      const next = new Set(prev)
      if (on) next.add(id)
      else next.delete(id)
      return next
    })
  }
  return (
    <Dialog
      open
      wide
      onClose={onClose}
      title={t('plan.autofill.title')}
      footer={
        <>
          <Button onClick={onClose}>{t('common:actions.cancel')}</Button>
          <Button variant="primary" disabled={ticked.size === 0} onClick={() => { onApply(rows.filter((r) => ticked.has(r.categoryId))); onClose() }}>
            {t('plan.autofill.apply', { count: ticked.size })}
          </Button>
        </>
      }
    >
      <div className="space-y-3">
        <p className="text-sm text-zinc-400">{t('plan.autofill.intro')}</p>
        {rows.length === 0 && <Notice tone="amber">{t('plan.autofill.none')}</Notice>}
        <ul className="divide-y divide-zinc-800 rounded-lg border border-zinc-800">
          {rows.map((r) => (
            <li key={r.categoryId} className="space-y-1 p-3">
              <Checkbox
                label={<span className="font-medium text-zinc-100">{categoryLabel(categories.get(r.categoryId), t)}: {interval(r)}</span>}
                checked={ticked.has(r.categoryId)}
                onChange={(on) => { toggle(r.categoryId, on) }}
              />
              <div className="flex flex-wrap gap-x-4 gap-y-1 pl-7 text-xs text-zinc-400">
                <span>{r.current ? t('plan.autofill.current', { interval: interval(r.current) }) : t('plan.autofill.notInPlan')}</span>
                {r.sourceUrl && (
                  <a href={r.sourceUrl} target="_blank" rel="noopener noreferrer" className="focus-ring inline-flex items-center gap-1 text-sky-300 hover:text-sky-200">
                    {t('plan.autofill.source', { name: r.sourceName ?? r.sourceUrl })}
                    <ExternalLink aria-hidden size={11} />
                  </a>
                )}
              </div>
            </li>
          ))}
        </ul>
      </div>
    </Dialog>
  )
}
