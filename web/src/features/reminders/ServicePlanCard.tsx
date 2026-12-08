import { useId, useState } from 'react'
import { Link } from 'react-router'
import { useTranslation } from 'react-i18next'
import { ChevronDown, ChevronUp, ClipboardList } from 'lucide-react'
import { useFormat } from '../../lib/useFormat'
import type { DistanceUnit, ServiceCategory, ServicePlanItem } from '../../lib/types'
import { IconButton } from '../../components/Button'
import { Badge } from '../../components/ui'
import { categoryLabel, useCategories } from '../service-log/hooks'
import { useOdometerUnit } from '../vehicles/hooks'
import { useServicePlan } from './hooks'
import { intervalText, lastDoneText, remainingText, stateTone } from './dueText'

const EXPANDED_KEY = 'torq.servicePlanCard.expanded'

function readExpanded(): boolean {
  try {
    return localStorage.getItem(EXPANDED_KEY) === '1'
  } catch {
    return false
  }
}

function storeExpanded(open: boolean) {
  try {
    if (open) localStorage.setItem(EXPANDED_KEY, '1')
    else localStorage.removeItem(EXPANDED_KEY)
  } catch {
    // Storage may be unavailable; the state then lasts for this page only.
  }
}

/** The service plan's entry point on a vehicle's Reminders tab (#28), expandable to the plan at a glance (#131). */
export function ServicePlanCard({ vehicleId, canEdit }: { vehicleId: number; canEdit: boolean }) {
  const { t } = useTranslation('reminders')
  const plan = useServicePlan(vehicleId)
  const categories = useCategories(true)
  const unit = useOdometerUnit()(vehicleId)
  const [expanded, setExpanded] = useState(readExpanded)
  const listId = useId()
  const items = plan.data?.items ?? []
  const count = items.length
  const catById = new Map(categories.data?.items.map((c) => [c.id, c]))
  const toggle = () => {
    setExpanded((open) => {
      storeExpanded(!open)
      return !open
    })
  }
  return (
    <div className="mb-4 rounded-lg border border-zinc-800 bg-zinc-900 px-4 py-3">
      <div className="flex flex-wrap items-center gap-3">
        <ClipboardList aria-hidden size={18} className="shrink-0 text-zinc-400" />
        <div className="min-w-0 flex-1">
          <div className="text-sm font-medium text-zinc-100">{t('plan.card.title')}</div>
          <div className="text-xs text-zinc-400">{plan.isSuccess && count === 0 ? t('plan.card.empty') : t('plan.card.count', { count })}</div>
        </div>
        <div className="flex items-center gap-1">
          <Link to="plan" className="focus-ring inline-flex h-8 items-center rounded-md border border-zinc-700 bg-zinc-900 px-2.5 text-sm hover:bg-zinc-800">
            {canEdit ? t('plan.card.edit') : t('plan.card.open')}
          </Link>
          {count > 0 && (
            <IconButton
              aria-label={expanded ? t('plan.overview.hide') : t('plan.overview.show')}
              title={expanded ? t('plan.overview.hide') : t('plan.overview.show')}
              aria-expanded={expanded}
              aria-controls={listId}
              onClick={toggle}
            >
              {expanded ? <ChevronUp size={16} /> : <ChevronDown size={16} />}
            </IconButton>
          )}
        </div>
      </div>
      {count > 0 && expanded && (
        <ul id={listId} aria-label={t('plan.card.title')} className="mt-3 divide-y divide-zinc-800 border-t border-zinc-800">
          {items.map((item) => <PlanRow key={item.id} item={item} category={catById.get(item.service_category_id)} unit={unit} />)}
        </ul>
      )}
    </div>
  )
}

function PlanRow({ item, category, unit }: { item: ServicePlanItem; category: ServiceCategory | undefined; unit: DistanceUnit }) {
  const { t } = useTranslation('reminders')
  const fmt = useFormat()
  const next = item.next_due
  const state = next?.state
  const flagged = state === 'due_soon' ? 'due_soon' : state === 'overdue' ? 'overdue' : null
  return (
    <li className="py-2">
      <div className="flex flex-wrap items-baseline gap-x-2 text-sm">
        <span className="font-medium text-zinc-100">{categoryLabel(category, t)}</span>
        <span className="text-xs text-zinc-400">{intervalText({ ...item, interval_days: null }, t, fmt, unit)}</span>
      </div>
      <div className="text-xs text-zinc-400">{lastDoneText(item.last_done, t, fmt, unit)}</div>
      {next && (
        <div className="mt-0.5 flex flex-wrap items-center gap-2 text-xs tabular-nums text-zinc-300">
          {flagged && <Badge tone={stateTone[flagged]}>{t(`states.${flagged}`)}</Badge>}
          <span>{remainingText({ remaining_km: next.remaining_km, remaining_hours: next.remaining_hours, remaining_days: next.remaining_days }, t, fmt, unit)}</span>
        </div>
      )}
    </li>
  )
}
