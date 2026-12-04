import { Link } from 'react-router'
import { useTranslation } from 'react-i18next'
import { ClipboardList } from 'lucide-react'
import { useServicePlan } from './hooks'

/** The service plan's entry point on a vehicle's Reminders tab (#28). */
export function ServicePlanCard({ vehicleId, canEdit }: { vehicleId: number; canEdit: boolean }) {
  const { t } = useTranslation('reminders')
  const plan = useServicePlan(vehicleId)
  const count = plan.data?.items.length ?? 0
  return (
    <div className="mb-4 flex flex-wrap items-center gap-3 rounded-lg border border-zinc-800 bg-zinc-900 px-4 py-3">
      <ClipboardList aria-hidden size={18} className="shrink-0 text-zinc-400" />
      <div className="min-w-0 flex-1">
        <div className="text-sm font-medium text-zinc-100">{t('plan.card.title')}</div>
        <div className="text-xs text-zinc-400">{plan.isSuccess && count === 0 ? t('plan.card.empty') : t('plan.card.count', { count })}</div>
      </div>
      <Link to="plan" className="focus-ring inline-flex h-8 items-center rounded-md border border-zinc-700 bg-zinc-900 px-2.5 text-sm hover:bg-zinc-800">
        {canEdit ? t('plan.card.edit') : t('plan.card.open')}
      </Link>
    </div>
  )
}
