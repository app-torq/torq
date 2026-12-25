import type { LucideIcon } from 'lucide-react'
import type { Permission } from '../lib/types'
import { Bell, BookOpen, Car, ChartColumn, Cog, Hammer, LayoutDashboard, NotebookPen, Package, Wrench } from 'lucide-react'

export interface NavItem {
  to: string
  labelKey: string
  icon: LucideIcon
  end?: boolean
  /** Shown only to users who see these areas. */
  sees?: Permission[]
}

export const mainNav: NavItem[] = [
  { to: '/', labelKey: 'nav.dashboard', icon: LayoutDashboard, end: true },
  { to: '/vehicles', labelKey: 'nav.vehicles', icon: Car },
  { to: '/service', labelKey: 'nav.serviceLog', icon: NotebookPen, sees: ['service_logs.view'] },
  { to: '/repairs', labelKey: 'nav.repairs', icon: Hammer, sees: ['repairs.view'] },
  { to: '/accessories', labelKey: 'nav.accessories', icon: Package, sees: ['accessories.view'] },
  { to: '/library', labelKey: 'nav.library', icon: BookOpen, sees: ['library.view'] },
  { to: '/tools', labelKey: 'nav.tools', icon: Wrench, sees: ['tools.view'] },
  { to: '/reminders', labelKey: 'nav.reminders', icon: Bell, sees: ['reminders.view'] },
  { to: '/reports', labelKey: 'nav.reports', icon: ChartColumn, sees: ['reports.view', 'costs.view'] },
  { to: '/settings', labelKey: 'nav.settings', icon: Cog },
]

export interface SettingsNavItem {
  to: string
  labelKey: string
  adminOnly?: boolean
  /** Shown only to users with this garage-wide permission. */
  permission?: Permission
}

export const settingsNav: SettingsNavItem[] = [
  { to: '/settings/preferences', labelKey: 'nav.preferences' },
  { to: '/settings/notifications', labelKey: 'nav.notifications' },
  { to: '/settings/security', labelKey: 'nav.security' },
  { to: '/settings/devices', labelKey: 'nav.devices' },
  { to: '/settings/api-tokens', labelKey: 'nav.apiTokens' },
  { to: '/settings/categories', labelKey: 'nav.categories', permission: 'categories.manage' },
  { to: '/settings/priorities', labelKey: 'nav.priorities', permission: 'repair_lists.manage' },
  { to: '/settings/tags', labelKey: 'nav.tags', permission: 'repair_lists.manage' },
  { to: '/settings/users', labelKey: 'nav.users', adminOnly: true },
  { to: '/settings/roles', labelKey: 'nav.roles', adminOnly: true },
  { to: '/settings/webhooks', labelKey: 'nav.webhooks', adminOnly: true },
  { to: '/settings/email', labelKey: 'nav.emailServer', adminOnly: true },
  { to: '/settings/instance', labelKey: 'nav.instance', adminOnly: true },
  { to: '/settings/about', labelKey: 'nav.about' },
]

/** Whether a path is a library document's reader (/library/12), not a section like /library/converter. */
export function isLibraryReaderPath(pathname: string): boolean {
  return /^\/library\/\d+\/?$/.test(pathname)
}
