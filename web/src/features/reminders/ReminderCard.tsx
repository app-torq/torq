import type { ReactNode } from 'react'
import { Link } from 'react-router'
import { useTranslation } from 'react-i18next'
import { ClipboardCheck } from 'lucide-react'
import { useFormat } from '../../lib/useFormat'
import { vehicleName, type Reminder, type ServiceCategory, type Vehicle } from '../../lib/types'
import { Badge } from '../../components/ui'
import { categoryLabel } from '../service-log/hooks'
import { useOdometerUnit } from '../vehicles/hooks'
import { dueText, remainingText, stateTone } from './dueText'

export function reminderName(r: Reminder, cat: ServiceCategory | undefined, t: Parameters<typeof categoryLabel>[1]): string {
  if (r.title) return r.title
  return categoryLabel(cat, t)
}

/** Whether the reminder is kept by an inspection type (#186): it can't be edited, deleted or marked done. */
export function isInspectionReminder(r: Pick<Reminder, 'inspection_type_id'>): boolean {
  return r.inspection_type_id !== undefined && r.inspection_type_id !== null
}

/** Opens the vehicle's Inspections tab, where recording an inspection completes the reminder. */
export function RecordInspectionLink({ reminder: r }: { reminder: Reminder }) {
  const { t } = useTranslation('reminders')
  return (
    <Link to={`/vehicles/${String(r.vehicle_id)}/inspections`} className="focus-ring inline-flex h-8 items-center gap-2 rounded-md border border-zinc-700 bg-zinc-900 px-2.5 text-sm hover:bg-zinc-800">
      <ClipboardCheck size={15} />
      {t('actions.recordInspection')}
    </Link>
  )
}

export function ReminderSummary({ reminder: r, category, vehicle, actions }: { reminder: Reminder; category?: ServiceCategory | undefined; vehicle?: Vehicle | undefined; actions?: ReactNode }) {
  const { t } = useTranslation('reminders')
  const fmt = useFormat()
  const unit = useOdometerUnit()(r.vehicle_id)
  return (
    <div className="flex flex-wrap items-start gap-3 py-3">
      <div className="min-w-0 flex-1">
        <div className="flex flex-wrap items-center gap-2">
          <span className="font-medium text-zinc-100">{reminderName(r, category, t)}</span>
          <Badge tone={stateTone[r.state]}>{t(`states.${r.state}`)}</Badge>
          {r.paused && <Badge>{t('paused')}</Badge>}
          {r.state_trigger && r.state !== 'upcoming' && <span className="text-xs text-zinc-400">{t(`due.trigger.${r.state_trigger}`)}</span>}
        </div>
        {vehicle && (
          <Link to={`/vehicles/${vehicle.id}/reminders`} className="text-sm text-sky-300 hover:underline">
            {vehicleName(vehicle)}
          </Link>
        )}
        <div className="mt-0.5 text-sm tabular-nums text-zinc-300">{remainingText(r, t, fmt, unit)}</div>
        <div className="text-xs text-zinc-400">{dueText(r, t, fmt, unit)}</div>
      </div>
      {actions && <div className="flex flex-wrap gap-1">{actions}</div>}
    </div>
  )
}
