import { NavLink } from 'react-router'
import { useTranslation } from 'react-i18next'

const tabs = [
  { to: '/library', labelKey: 'tabs.documents' },
  { to: '/library/references', labelKey: 'tabs.references' },
  { to: '/library/converter', labelKey: 'tabs.converter' },
]

/** The library's sections, below each section's page header. */
export function LibraryTabs() {
  const { t } = useTranslation('references')
  return (
    <nav aria-label={t('tabs.label')} className="mb-6 flex gap-1 overflow-x-auto border-b border-zinc-800">
      {tabs.map((tab) => (
        <NavLink
          key={tab.to}
          to={tab.to}
          end
          className={({ isActive }) =>
            `focus-ring -mb-px whitespace-nowrap border-b-2 px-3 py-2 text-sm ${isActive ? 'border-sky-400 text-zinc-100' : 'border-transparent text-zinc-400 hover:text-zinc-200'}`
          }
        >
          {t(tab.labelKey)}
        </NavLink>
      ))}
    </nav>
  )
}
