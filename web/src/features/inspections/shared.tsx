import type { QueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { invalidateOdometerDependents } from '../vehicles/hooks'
import type { InspectionResult, InspectionType } from '../../lib/types'
import { Badge, type Tone } from '../../components/ui'

/** Results in the order the form offers them. */
export const inspectionResults: InspectionResult[] = ['passed', 'passed_with_defects', 'failed']

export const resultTone: Record<InspectionResult, Tone> = { passed: 'emerald', passed_with_defects: 'amber', failed: 'red' }

export function ResultBadge({ result }: { result: InspectionResult }) {
  const { t } = useTranslation('inspections')
  return <Badge tone={resultTone[result]}>{t(`results.${result}`)}</Badge>
}

/**
 * The date n months after an ISO date, clamped to the month's last day
 * (2025-01-31 + 1 → 2025-02-28), as the server computes it (engine.AddMonths).
 * Null for a date it can't read.
 */
export function addMonths(iso: string, n: number): string | null {
  const m = /^(\d{4})-(\d{2})-(\d{2})$/.exec(iso)
  if (!m) return null
  const [y, mo, d] = [Number(m[1]), Number(m[2]) - 1, Number(m[3])]
  const first = new Date(Date.UTC(y, mo + n, 1))
  const last = new Date(Date.UTC(first.getUTCFullYear(), first.getUTCMonth() + 1, 0)).getUTCDate()
  const day = Math.min(d, last)
  const pad = (v: number) => String(v).padStart(2, '0')
  return `${String(first.getUTCFullYear())}-${pad(first.getUTCMonth() + 1)}-${pad(day)}`
}

/** Whole days from one ISO date to another; negative when to is earlier. */
export function daysBetween(from: string, to: string): number {
  return Math.round((Date.parse(`${to}T00:00:00Z`) - Date.parse(`${from}T00:00:00Z`)) / 86_400_000)
}

export type DueState = 'upcoming' | 'due_soon' | 'overdue'

/** The state of a type's next due date like its reminder's: overdue after it, due soon within the lead days. */
export function dueState(type: Pick<InspectionType, 'next_due_date' | 'lead_days'>, today: string): DueState | null {
  if (type.next_due_date === null) return null
  const left = daysBetween(today, type.next_due_date)
  if (left < 0) return 'overdue'
  if (left <= type.lead_days) return 'due_soon'
  return 'upcoming'
}

export const dueTone: Record<DueState, Tone> = { upcoming: 'zinc', due_soon: 'amber', overdue: 'red' }

/** Refreshes inspections, types, reminders and the odometer after a change. */
export function invalidateInspections(qc: QueryClient): Promise<unknown> {
  // Inspection keys live under vehicles, which invalidateOdometerDependents refreshes with the reminders.
  return invalidateOdometerDependents(qc)
}
