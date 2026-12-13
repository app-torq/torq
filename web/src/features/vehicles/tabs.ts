import type { Permission, Vehicle } from '../../lib/types'

export interface VehicleTab {
  to: string
  labelKey: string
  end?: boolean
  /** Shown only to users who see this area. */
  sees?: Permission
  /** Shown only for vehicles this holds for, e.g. with fuel logging on. */
  shows?: (v: Vehicle) => boolean
}

export const vehicleTabs: VehicleTab[] = [
  { to: '', labelKey: 'tabs.overview', end: true },
  { to: 'specs', labelKey: 'tabs.specs' },
  { to: 'service', labelKey: 'tabs.service', sees: 'service_logs.view' },
  { to: 'fuel', labelKey: 'tabs.fuel', sees: 'fuel.view', shows: (v) => v.fuel_logging === true },
  { to: 'reminders', labelKey: 'tabs.reminders', sees: 'reminders.view' },
  { to: 'repairs', labelKey: 'tabs.repairs', sees: 'repairs.view' },
  { to: 'condition', labelKey: 'tabs.condition', sees: 'condition_reports.view' },
  { to: 'inspections', labelKey: 'tabs.inspections', sees: 'inspections.view', shows: (v) => v.inspection_tracking === true },
  { to: 'accessories', labelKey: 'tabs.accessories', sees: 'accessories.view' },
  { to: 'tyres', labelKey: 'tabs.tyres', sees: 'tyres.view' },
  { to: 'history', labelKey: 'tabs.history', sees: 'reports.view' },
]

/** The tabs a user sees on a vehicle. */
export function visibleTabs(v: Vehicle, sees: (p: Permission) => boolean): VehicleTab[] {
  return vehicleTabs.filter((tab) => (!tab.sees || sees(tab.sees)) && (!tab.shows || tab.shows(v)))
}
