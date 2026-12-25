import type { RouteObject } from 'react-router'
import { VehicleOverview } from '../features/vehicles/VehicleOverview'
import { HourReadingsPage, OdometerReadingsPage } from '../features/vehicles/ReadingsPage'
import { SpecSheetPage } from '../features/vehicles/SpecSheet'
import { useVehicleContext } from '../features/vehicles/VehicleDetailLayout'
import { ServiceLogListPage } from '../features/service-log/ServiceLogListPage'
import { ReminderListPage } from '../features/reminders/ReminderListPage'
import { ServicePlanPage } from '../features/reminders/ServicePlanPage'
import { RepairBoardPage } from '../features/repairs/RepairBoardPage'
import { TimelinePage } from '../features/reports/TimelinePage'
import { RequirePermission } from './RequireAdmin'
import { AccessoriesTab } from '../features/accessories/AccessoriesTab'
import { AccessoryDetailPage } from '../features/accessories/AccessoryDetailPage'
import { AccessoryFormPage } from '../features/accessories/AccessoryFormPage'
import { TyresTab } from '../features/tyres/TyresTab'
import { TyreSetDetailPage } from '../features/tyres/TyreSetDetailPage'
import { TyreSetFormPage } from '../features/tyres/TyreSetFormPage'
import { SpareWheelFormPage } from '../features/tyres/SpareWheelFormPage'
import { FuelPage } from '../features/fuel/FuelPage'
import { ConditionPage } from '../features/condition/ConditionPage'
import { ReportPage as ConditionReportPage } from '../features/condition/ReportPage'
import { ComparePage as ConditionComparePage } from '../features/condition/ComparePage'
import { DamageMapPage } from '../features/condition/DamageMapPage'
import { InspectionsPage } from '../features/inspections/InspectionsPage'
import { InspectionPage } from '../features/inspections/InspectionPage'

function VehicleServiceTab() {
  return <ServiceLogListPage vehicleId={useVehicleContext().id} />
}

function VehicleRepairsTab() {
  return <RepairBoardPage vehicleId={useVehicleContext().id} />
}

function VehicleRemindersTab() {
  return <ReminderListPage vehicleId={useVehicleContext().id} />
}

/** Tabs under /vehicles/:id (see features/vehicles/tabs.ts). */
export const vehicleChildRoutes: RouteObject[] = [
  { index: true, element: <VehicleOverview /> },
  { path: 'readings', element: <OdometerReadingsPage /> },
  { path: 'readings/hours/:meterId', element: <HourReadingsPage /> },
  { path: 'specs', element: <SpecSheetPage /> },
  { path: 'service', element: <RequirePermission permission="service_logs.view"><VehicleServiceTab /></RequirePermission> },
  { path: 'fuel', element: <RequirePermission permission="fuel.view"><FuelPage /></RequirePermission> },
  { path: 'reminders', element: <RequirePermission permission="reminders.view"><VehicleRemindersTab /></RequirePermission> },
  { path: 'reminders/plan', element: <RequirePermission permission="reminders.view"><ServicePlanPage /></RequirePermission> },
  { path: 'repairs', element: <RequirePermission permission="repairs.view"><VehicleRepairsTab /></RequirePermission> },
  { path: 'condition', element: <RequirePermission permission="condition_reports.view"><ConditionPage /></RequirePermission> },
  { path: 'condition/compare', element: <RequirePermission permission="condition_reports.view"><ConditionComparePage /></RequirePermission> },
  { path: 'condition/damage-map', element: <RequirePermission permission="condition_reports.view"><DamageMapPage /></RequirePermission> },
  { path: 'condition/:reportId', element: <RequirePermission permission="condition_reports.view"><ConditionReportPage /></RequirePermission> },
  { path: 'inspections', element: <RequirePermission permission="inspections.view"><InspectionsPage /></RequirePermission> },
  { path: 'inspections/:inspectionId', element: <RequirePermission permission="inspections.view"><InspectionPage /></RequirePermission> },
  { path: 'accessories', element: <RequirePermission permission="accessories.view"><AccessoriesTab /></RequirePermission> },
  { path: 'accessories/new', element: <RequirePermission permission="accessories.view"><AccessoryFormPage /></RequirePermission> },
  { path: 'accessories/:accessoryId', element: <RequirePermission permission="accessories.view"><AccessoryDetailPage /></RequirePermission> },
  { path: 'accessories/:accessoryId/edit', element: <RequirePermission permission="accessories.view"><AccessoryFormPage /></RequirePermission> },
  { path: 'tyres', element: <RequirePermission permission="tyres.view"><TyresTab /></RequirePermission> },
  { path: 'tyres/new', element: <RequirePermission permission="tyres.view"><TyreSetFormPage /></RequirePermission> },
  { path: 'tyres/spare', element: <RequirePermission permission="tyres.view"><SpareWheelFormPage /></RequirePermission> },
  { path: 'tyres/:setId', element: <RequirePermission permission="tyres.view"><TyreSetDetailPage /></RequirePermission> },
  { path: 'tyres/:setId/edit', element: <RequirePermission permission="tyres.view"><TyreSetFormPage /></RequirePermission> },
  { path: 'history', element: <RequirePermission permission="reports.view"><TimelinePage /></RequirePermission> },
]
