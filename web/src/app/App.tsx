import { lazy, Suspense } from 'react'
import { MutationCache, QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { createBrowserRouter, Navigate, RouterProvider } from 'react-router'
import '../i18n'
import { AuthGate } from './AuthGate'
import { Layout } from './Layout'
import { RequireAdmin, RequirePermission } from './RequireAdmin'
import { NotFoundPage } from './NotFoundPage'
import { SettingsLayout } from '../features/settings/SettingsLayout'
import { PreferencesPage } from '../features/settings/PreferencesPage'
import { UsersPage } from '../features/settings/UsersPage'
import { RolesPage } from '../features/settings/RolesPage'
import { DevicesPage } from '../features/settings/DevicesPage'
import { ApiTokensPage } from '../features/settings/ApiTokensPage'
import { WebhooksPage } from '../features/settings/WebhooksPage'
import { EmailServerPage } from '../features/settings/EmailServerPage'
import { EmailNotificationsPage } from '../features/settings/EmailNotificationsPage'
import { InstanceSettingsPage } from '../features/settings/InstanceSettingsPage'
import { AboutPage } from '../features/settings/AboutPage'
import { SecurityPage } from '../features/settings/SecurityPage'
import { DashboardPage } from '../features/dashboard/DashboardPage'
import { VehicleListPage } from '../features/vehicles/VehicleListPage'
import { VehicleFormPage } from '../features/vehicles/VehicleFormPage'
import { VehicleDetailLayout } from '../features/vehicles/VehicleDetailLayout'
import { vehicleChildRoutes } from './vehicleRoutes'
import { ServiceLogListPage } from '../features/service-log/ServiceLogListPage'
import { ServiceLogFormPage } from '../features/service-log/ServiceLogForm'
import { ServiceLogDetailPage } from '../features/service-log/ServiceLogDetailPage'
import { ReminderListPage } from '../features/reminders/ReminderListPage'
import { CategoriesPage } from '../features/settings/CategoriesPage'
import { PrioritiesPage } from '../features/settings/PrioritiesPage'
import { TagsPage } from '../features/settings/TagsPage'
import { RepairBoardPage } from '../features/repairs/RepairBoardPage'
import { RepairDetailPage } from '../features/repairs/RepairDetailPage'
import { AccessoryListPage } from '../features/accessories/AccessoryListPage'
import { ReportsPage } from '../features/reports/ReportsPage'
import { HistoryPrintPage } from '../features/reports/HistoryPrintPage'
import { VehicleQrPrintPage } from '../features/vehicles/VehicleQrPrintPage'
import { markClean } from './pwa/dirty'
import { SharePage, shareToken } from '../features/share/SharePage'
import { AccountLinkPage, isAccountLinkPath } from '../features/auth/AccountLinkPages'
import { SearchPage } from '../features/search/SearchPage'
import { ImportPage } from '../features/importer/ImportPage'
import { Loading } from '../components/ui'
import { ToolsPage } from '../features/tools/ToolsPage'
import { LocationPage as ToolLocationPage } from '../features/tools/LocationPage'
import { UnitPage as ToolUnitPage } from '../features/tools/UnitPage'
import { CompartmentPage as ToolCompartmentPage } from '../features/tools/CompartmentPage'
import { ToolDetailPage } from '../features/tools/ToolDetailPage'
import { LabelPrintPage as ToolLabelPrintPage } from '../features/tools/LabelPrintPage'

// The library loads on first use; the viewer brings pdf.js, which loads only when a document is opened.
const LibraryPage = lazy(() => import('../features/library/LibraryPage').then((m) => ({ default: m.LibraryPage })))
const ConverterPage = lazy(() => import('../features/library/ConverterPage').then((m) => ({ default: m.ConverterPage })))
const ReferencesPage = lazy(() => import('../features/library/ReferencesPage').then((m) => ({ default: m.ReferencesPage })))
const DocumentViewer = lazy(() => import('../features/library/DocumentViewer').then((m) => ({ default: m.DocumentViewer })))

const queryClient = new QueryClient({
  // A successful save leaves nothing unsaved, so updates may apply again.
  mutationCache: new MutationCache({ onSuccess: () => { markClean() } }),
  defaultOptions: { queries: { retry: 1, staleTime: 15_000, refetchOnWindowFocus: true } },
})

const router = createBrowserRouter([
  // The printable history and QR labels render without the app chrome.
  { path: '/vehicles/:id/history/print', element: <HistoryPrintPage /> },
  { path: '/vehicles/:id/qr/print', element: <VehicleQrPrintPage /> },
  { path: '/tools/labels', element: <RequirePermission permission="tools.view"><ToolLabelPrintPage /></RequirePermission> },
  {
    path: '/',
    element: <Layout />,
    children: [
      { index: true, element: <DashboardPage /> },
      { path: 'vehicles', element: <VehicleListPage /> },
      { path: 'vehicles/new', element: <VehicleFormPage /> },
      { path: 'vehicles/:id/edit', element: <VehicleFormPage /> },
      { path: 'vehicles/:id/import', element: <ImportPage /> },
      { path: 'import', element: <ImportPage /> },
      {
        path: 'vehicles/:id',
        element: <VehicleDetailLayout />,
        children: vehicleChildRoutes,
      },
      { path: 'service', element: <RequirePermission permission="service_logs.view"><ServiceLogListPage /></RequirePermission> },
      { path: 'service/new', element: <RequirePermission permission="service_logs.view"><ServiceLogFormPage /></RequirePermission> },
      { path: 'service/:id', element: <RequirePermission permission="service_logs.view"><ServiceLogDetailPage /></RequirePermission> },
      { path: 'service/:id/edit', element: <RequirePermission permission="service_logs.view"><ServiceLogFormPage /></RequirePermission> },
      { path: 'reminders', element: <RequirePermission permission="reminders.view"><ReminderListPage /></RequirePermission> },
      { path: 'repairs', element: <RequirePermission permission="repairs.view"><RepairBoardPage /></RequirePermission> },
      { path: 'repairs/:id', element: <RequirePermission permission="repairs.view"><RepairDetailPage /></RequirePermission> },
      { path: 'accessories', element: <RequirePermission permission="accessories.view"><AccessoryListPage /></RequirePermission> },
      { path: 'reports', element: <RequirePermission permission="reports.view"><RequirePermission permission="costs.view"><ReportsPage /></RequirePermission></RequirePermission> },
      { path: 'library', element: <RequirePermission permission="library.view"><Suspense fallback={<Loading />}><LibraryPage /></Suspense></RequirePermission> },
      { path: 'library/references', element: <RequirePermission permission="library.view"><Suspense fallback={<Loading />}><ReferencesPage /></Suspense></RequirePermission> },
      { path: 'library/converter', element: <RequirePermission permission="library.view"><Suspense fallback={<Loading />}><ConverterPage /></Suspense></RequirePermission> },
      { path: 'library/:id', element: <RequirePermission permission="library.view"><Suspense fallback={<Loading />}><DocumentViewer /></Suspense></RequirePermission> },
      { path: 'tools', element: <RequirePermission permission="tools.view"><ToolsPage /></RequirePermission> },
      { path: 'tools/locations/:id', element: <RequirePermission permission="tools.view"><ToolLocationPage /></RequirePermission> },
      { path: 'tools/units/:id', element: <RequirePermission permission="tools.view"><ToolUnitPage /></RequirePermission> },
      { path: 'tools/compartments/:id', element: <RequirePermission permission="tools.view"><ToolCompartmentPage /></RequirePermission> },
      { path: 'tools/items/:id', element: <RequirePermission permission="tools.view"><ToolDetailPage /></RequirePermission> },
      { path: 'search', element: <SearchPage /> },
      {
        path: 'settings',
        element: <SettingsLayout />,
        children: [
          { index: true, element: <Navigate to="preferences" replace /> },
          { path: 'preferences', element: <PreferencesPage /> },
          { path: 'notifications', element: <EmailNotificationsPage /> },
          { path: 'security', element: <SecurityPage /> },
          { path: 'password', element: <Navigate to="../security" replace /> },
          { path: 'devices', element: <DevicesPage /> },
          { path: 'api-tokens', element: <ApiTokensPage /> },
          { path: 'categories', element: <RequirePermission permission="categories.manage"><CategoriesPage /></RequirePermission> },
          { path: 'priorities', element: <RequirePermission permission="repair_lists.manage"><PrioritiesPage /></RequirePermission> },
          { path: 'tags', element: <RequirePermission permission="repair_lists.manage"><TagsPage /></RequirePermission> },
          { path: 'users', element: <RequireAdmin><UsersPage /></RequireAdmin> },
          { path: 'roles', element: <RequireAdmin><RolesPage /></RequireAdmin> },
          { path: 'webhooks', element: <RequireAdmin><WebhooksPage /></RequireAdmin> },
          { path: 'email', element: <RequireAdmin><EmailServerPage /></RequireAdmin> },
          { path: 'instance', element: <RequireAdmin><InstanceSettingsPage /></RequireAdmin> },
          { path: 'about', element: <AboutPage /> },
        ],
      },
      { path: '*', element: <NotFoundPage /> },
    ],
  },
])

export function App() {
  // A public share link needs no account, so it renders outside the sign-in gate.
  const path = window.location.pathname
  if (path.startsWith('/s/')) {
    return (
      <QueryClientProvider client={queryClient}>
        <SharePage token={shareToken(path)} />
      </QueryClientProvider>
    )
  }
  // Password reset and address confirmation links work signed out (#60).
  if (isAccountLinkPath(path)) {
    return (
      <QueryClientProvider client={queryClient}>
        <AccountLinkPage path={path} />
      </QueryClientProvider>
    )
  }
  return (
    <QueryClientProvider client={queryClient}>
      <AuthGate>
        <RouterProvider router={router} />
      </AuthGate>
    </QueryClientProvider>
  )
}
