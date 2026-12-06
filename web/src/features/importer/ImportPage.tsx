import { useState } from 'react'
import { useParams } from 'react-router'
import { useTranslation } from 'react-i18next'
import { useSession } from '../../app/session'
import { Forbidden } from '../../app/RequireAdmin'
import { BackLink } from '../../components/BackLink'
import { Loading, Notice, PageHeader } from '../../components/ui'
import { canOn, useCan } from '../../lib/permissions'
import { useVehicles } from '../vehicles/hooks'
import { ExternalFlow, type ExternalMode } from './ExternalFlow'
import { TorqJsonFlow } from './TorqJsonFlow'

type ImportMode = 'torq' | ExternalMode

export function ImportPage() {
  const { id } = useParams()
  const initialVehicleId = id ? Number(id) : undefined
  const { t } = useTranslation('importer')
  const { instance } = useSession()
  const canCreate = useCan('vehicles.create')
  const vehiclesQuery = useVehicles('false')

  const defaultMode: ImportMode = initialVehicleId !== undefined || !canCreate ? 'lubelogger' : 'torq'
  const [selectedMode, setSelectedMode] = useState<ImportMode>(defaultMode)
  const mode: ImportMode = selectedMode === 'torq' && !canCreate ? 'lubelogger' : selectedMode

  const canWriteAny = (vehiclesQuery.data?.items ?? []).some(
    (v) => canOn(v, 'service_logs.write') || canOn(v, 'repairs.write') || canOn(v, 'accessories.write'),
  )

  if (!canCreate && vehiclesQuery.isPending) {
    return <Loading />
  }
  if (!canCreate && !canWriteAny) {
    return <Forbidden />
  }

  const showExternalTabs = vehiclesQuery.isPending || canWriteAny || initialVehicleId !== undefined

  const tabs: readonly { id: ImportMode; labelKey: string }[] = [
    ...(canCreate ? [{ id: 'torq' as const, labelKey: 'modes.torq' }] : []),
    ...(showExternalTabs
      ? [
          { id: 'lubelogger' as const, labelKey: 'modes.lubelogger' },
          { id: 'hammond' as const, labelKey: 'modes.hammond' },
          { id: 'generic' as const, labelKey: 'modes.csv' },
        ]
      : []),
  ]

  const activeMode: ImportMode = tabs.some((tab) => tab.id === mode) ? mode : (tabs[0]?.id ?? 'torq')

  return (
    <div className="space-y-6">
      <BackLink fallback={initialVehicleId !== undefined ? `/vehicles/${initialVehicleId}` : '/vehicles'} />
      <PageHeader title={t('title')} subtitle={t('subtitle')} />

      {instance.demo_mode && <Notice tone="amber">{t('demoNotice')}</Notice>}

      <div
        role="tablist"
        aria-label={t('title')}
        className="flex flex-wrap gap-1 border-b border-zinc-800"
      >
        {tabs.map((tab) => {
          const active = activeMode === tab.id
          return (
            <button
              key={tab.id}
              type="button"
              role="tab"
              aria-selected={active}
              onClick={() => { setSelectedMode(tab.id) }}
              className={`focus-ring -mb-px whitespace-nowrap border-b-2 px-3 py-2 text-sm font-medium transition-colors ${
                active
                  ? 'border-sky-400 text-zinc-100'
                  : 'border-transparent text-zinc-400 hover:text-zinc-200'
              }`}
            >
              {t(tab.labelKey)}
            </button>
          )
        })}
      </div>

      {activeMode === 'torq' ? (
        <TorqJsonFlow />
      ) : (
        <ExternalFlow key={activeMode} mode={activeMode} initialVehicleId={initialVehicleId} />
      )}
    </div>
  )
}
