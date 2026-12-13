import { useSession } from '../app/session'
import type { Permission, User, Vehicle } from './types'

/** Per-vehicle permissions, in the order role editors show them. */
export const vehiclePermissions: Permission[] = [
  'vehicles.edit', 'vehicles.delete', 'specs.edit', 'service_logs.write', 'service_logs.delete',
  'reminders.write', 'repairs.write', 'repairs.delete', 'condition_reports.write', 'condition_reports.delete',
  'accessories.write', 'accessories.delete', 'tyres.write', 'tyres.delete', 'fuel.write', 'fuel.delete', 'fuel_logging.manage',
  'inspections.write', 'inspections.delete', 'inspection_tracking.manage', 'library.write', 'library.delete',
  'shares.manage', 'vehicle_access.share', 'history.export',
]

/** Garage-wide permissions. */
export const garagePermissions: Permission[] = ['vehicles.create', 'categories.manage', 'repair_lists.manage', 'library.manage', 'tools.write', 'tools.delete', 'catalog.update']

/** What a role sees; areas first, then fields. */
export const viewPermissions: Permission[] = [
  'service_logs.view', 'repairs.view', 'condition_reports.view', 'accessories.view', 'tyres.view', 'fuel.view', 'inspections.view',
  'reminders.view', 'reports.view',
  'costs.view', 'notes.view', 'attachments.view', 'library.view', 'tools.view', 'vehicle_ids.view',
]

/** The "see" permission a change needs: a role can't change an area it doesn't see. */
export const needsView: Partial<Record<Permission, Permission>> = {
  'service_logs.write': 'service_logs.view',
  'service_logs.delete': 'service_logs.view',
  'repairs.write': 'repairs.view',
  'repairs.delete': 'repairs.view',
  'reminders.write': 'reminders.view',
  'accessories.write': 'accessories.view',
  'accessories.delete': 'accessories.view',
  'tyres.write': 'tyres.view',
  'tyres.delete': 'tyres.view',
  'fuel.write': 'fuel.view',
  'fuel.delete': 'fuel.view',
  'condition_reports.write': 'condition_reports.view',
  'condition_reports.delete': 'condition_reports.view',
  'inspections.write': 'inspections.view',
  'inspections.delete': 'inspections.view',
  'library.write': 'library.view',
  'library.delete': 'library.view',
  'tools.write': 'tools.view',
  'tools.delete': 'tools.view',
}

/** Whether the user holds a permission; administrators hold every one. */
export function userCan(user: Pick<User, 'role' | 'permissions'>, p: Permission): boolean {
  return user.role === 'admin' || (user.permissions?.includes(p) ?? false)
}

/** Whether the signed-in user may change the vehicle in this way. The server decides; this only hides actions. */
export function canOn(vehicle: Pick<Vehicle, 'permissions'> | undefined, p: Permission): boolean {
  return vehicle?.permissions.includes(p) ?? false
}

/** Whether the signed-in user is an administrator. */
export function useIsAdmin(): boolean {
  return useSession().user.role === 'admin'
}

/**
 * Whether the signed-in user holds a permission: garage-wide keys apply
 * everywhere; for per-vehicle keys this says the role grants it, which
 * canOn narrows to one vehicle.
 */
export function useCan(p: Permission): boolean {
  return userCan(useSession().user, p)
}
