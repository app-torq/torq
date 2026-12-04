import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { api } from '../../lib/api'
import { queryKeys } from '../../lib/queryKeys'
import type { ListResponse, PlanReminderResult, Reminder, ServicePlan, ServicePlanItemInput } from '../../lib/types'

export function useReminders(filters: { vehicle_id?: number; include_paused?: boolean }) {
  return useQuery({
    queryKey: queryKeys.reminderList(filters),
    queryFn: () =>
      api.get<ListResponse<Reminder>>('/reminders', {
        vehicle_id: filters.vehicle_id,
        include_paused: filters.include_paused ? 'true' : undefined,
      }),
  })
}

/** The vehicle's service plan; enabled is false where the user can't see reminders. */
export function useServicePlan(vehicleId: number | undefined, enabled = true) {
  return useQuery({
    queryKey: queryKeys.servicePlan(vehicleId ?? 0),
    queryFn: () => api.get<{ plan: ServicePlan }>(`/vehicles/${String(vehicleId)}/service-plan`).then((r) => r.plan),
    enabled: enabled && vehicleId !== undefined && vehicleId > 0,
  })
}

export function usePutServicePlan(vehicleId: number) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (items: ServicePlanItemInput[]) =>
      api.put<{ plan: ServicePlan }>(`/vehicles/${String(vehicleId)}/service-plan`, { items }).then((r) => r.plan),
    onSuccess: (plan) => { qc.setQueryData(queryKeys.servicePlan(vehicleId), plan) },
  })
}

/** Creates the plan's missing reminders; every reminder list and the plan refresh. */
export function useCreateRemindersFromPlan(vehicleId: number) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (serviceCategoryIds?: number[]) =>
      api.post<PlanReminderResult>(`/vehicles/${String(vehicleId)}/service-plan/reminders`,
        serviceCategoryIds ? { service_category_ids: serviceCategoryIds } : {}),
    onSuccess: async () => {
      await Promise.all([
        qc.invalidateQueries({ queryKey: queryKeys.reminders }),
        qc.invalidateQueries({ queryKey: queryKeys.dashboard }),
      ])
    },
  })
}
