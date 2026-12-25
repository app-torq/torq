import { useQuery } from '@tanstack/react-query'
import type { TFunction } from 'i18next'
import { api } from '../../lib/api'
import { queryKeys } from '../../lib/queryKeys'
import type { ListResponse, ServiceCategory, ServiceItemDefaults, VehicleType } from '../../lib/types'

export function useCategories(includeArchived = false) {
  return useQuery({
    queryKey: [...queryKeys.categories, includeArchived],
    queryFn: () => api.get<ListResponse<ServiceCategory>>('/service-categories', { include_archived: includeArchived ? 'true' : undefined }),
    staleTime: 60_000,
  })
}

/** Parts used last time (and planned) per category of a vehicle, for prefilling items. */
export function useServiceItemDefaults(vehicleId: number | undefined, excludeLogId: number | undefined, enabled: boolean) {
  return useQuery({
    queryKey: queryKeys.serviceItemDefaults(vehicleId, excludeLogId),
    queryFn: () =>
      api
        .get<{ items: ServiceItemDefaults[] }>(`/vehicles/${vehicleId ?? ''}/service-item-defaults`, {
          exclude_service_log_id: excludeLogId === undefined ? undefined : String(excludeLogId),
        })
        .then((r) => r.items),
    enabled: enabled && vehicleId !== undefined,
  })
}

/**
 * Whether a picker offers c for a vehicle of type (specs/006-motorcycles):
 * categories for all types always, motorcycle built-ins only for
 * motorcycles, car built-ins for every other type (a van is serviced like a
 * car), everything while no vehicle is chosen.
 */
export function appliesTo(c: ServiceCategory, type: VehicleType | undefined): boolean {
  return c.vehicle_type === null || type === undefined || c.vehicle_type === type || (c.vehicle_type === 'car' && type !== 'motorcycle')
}

/** Display name: translated for built-ins, as entered for custom categories. */
export function categoryLabel(c: ServiceCategory | undefined, t: TFunction): string {
  if (!c) return ''
  if (c.builtin_key) return t(`service:categories.${c.builtin_key}`)
  return c.custom_name ?? ''
}

/** An item as listed: its category, then its name when it has one (issue #227). */
export function itemLabel(category: string, name: string | undefined): string {
  const n = name?.trim() ?? ''
  return n === '' ? category : `${category} – ${n}`
}
