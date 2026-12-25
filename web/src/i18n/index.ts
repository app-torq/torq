import i18n from 'i18next'
import { initReactI18next } from 'react-i18next'
import type { Locale } from '../lib/types'

const modules = import.meta.glob<{ default: Record<string, unknown> }>('./locales/*/*.json', { eager: true })

type Resources = Record<string, Record<string, Record<string, unknown>>>

const resources: Resources = {}
for (const [path, mod] of Object.entries(modules)) {
  const m = /\.\/locales\/(\w+)\/(\w+)\.json$/.exec(path)
  if (!m?.[1] || !m[2]) continue
  const lng = m[1]
  const ns = m[2]
  resources[lng] ??= {}
  resources[lng][ns] = mod.default
}

export const namespaces = [
  'common',
  'auth',
  'vehicles',
  'specs',
  'service',
  'repairs',
  'accessories',
  'tyres',
  'fuel',
  'condition',
  'inspections',
  'reminders',
  'reports',
  'settings',
  'webhooks',
  'email',
  'errors',
  'share',
  'search',
  'importer',
  'library',
  'references',
  'tools',
] as const

/** Language codes, one per `locales/<code>/` folder: adding a language needs no code change. English first. */
export const languages = Object.keys(resources).sort((a, b) => (a === 'en' ? -1 : b === 'en' ? 1 : a.localeCompare(b)))

/** Options for a language picker; each language shows under its own name (`languageName` in its common.json). */
export const languageOptions = languages.map((code) => {
  const name = resources[code]?.common?.languageName
  return { value: code, label: typeof name === 'string' ? name : code }
})

/** The supported language closest to a BCP 47 tag such as a browser language (`de-AT` gives `de`); English when none. */
export function browserLang(tag: string | undefined): Locale {
  const primary = tag?.toLowerCase().split('-')[0] ?? ''
  return languages.includes(primary) ? primary : 'en'
}

void i18n.use(initReactI18next).init({
  resources,
  lng: 'en',
  fallbackLng: 'en',
  ns: [...namespaces],
  defaultNS: 'common',
  returnNull: false,
  interpolation: { escapeValue: false },
})

export default i18n
