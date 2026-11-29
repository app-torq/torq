import { useContext } from 'react'
import { useTranslation } from 'react-i18next'
import { SessionContext } from '../app/session'
import { useServerInfo } from '../app/branding'
import type { LegalLinks as Legal } from '../lib/types'

/** The legal links to show: from the session when signed in, else from GET /instance (#59). */
export function useLegal(): Legal | null {
  const session = useContext(SessionContext)
  const info = useServerInfo(!session)
  return (session ? session.instance.legal : info.data?.legal) ?? null
}

/**
 * The legal notice, privacy policy and extra links an administrator turned
 * on, or nothing. They point to the operator's own pages, so they open in a
 * new tab without a referrer.
 */
export function LegalLinks({ className = '' }: { className?: string }) {
  const { t } = useTranslation('common')
  const legal = useLegal()
  if (!legal) return null
  const links = [
    ...(legal.legal_notice_url ? [{ label: t('legal.notice'), url: legal.legal_notice_url }] : []),
    ...(legal.privacy_policy_url ? [{ label: t('legal.privacy'), url: legal.privacy_policy_url }] : []),
    ...legal.links,
  ]
  if (links.length === 0) return null
  return (
    <nav aria-label={t('legal.nav')} className={`flex flex-wrap justify-center gap-x-4 gap-y-1 text-xs text-zinc-400 ${className}`}>
      {links.map((l, i) => (
        <a key={i} href={l.url} target="_blank" rel="noopener noreferrer" className="focus-ring rounded hover:text-zinc-200 hover:underline">
          {l.label}
        </a>
      ))}
    </nav>
  )
}
