import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { api } from './api'
import type { InstanceInfo } from './types'

export type OidcPurpose = 'sign_in' | 'link' | 'invitation'

/**
 * Starts a sign-in, link or invitation acceptance through the single sign-on
 * provider (#46): the server answers where to send the browser, which comes
 * back to the page the flow started from.
 */
export async function startOidc(purpose: OidcPurpose, extra: Record<string, string> = {}): Promise<void> {
  const { redirect_url } = await api.post<{ redirect_url: string }>('/auth/oidc/start', { purpose, ...extra })
  window.location.assign(redirect_url)
}

/** The provider's name for buttons and messages. */
export function useOidcLabel(instance: Pick<InstanceInfo, 'oidc'> | undefined): string {
  const { t } = useTranslation('auth')
  return instance?.oidc?.label ?? t('oidc.defaultLabel')
}

/**
 * Reads what the provider's callback put in the address (?error=, and the
 * given extra keys) once, and removes it so a reload doesn't show it again.
 */
export function useCallbackParams<K extends string>(...keys: K[]): { error: string } & Record<K, string> {
  const [params] = useState(() => {
    const q = new URLSearchParams(window.location.search)
    const out: Record<string, string> = { error: q.get('error') ?? '' }
    for (const k of keys) out[k] = q.get(k) ?? ''
    if ([...q.keys()].some((k) => k === 'error' || (keys as string[]).includes(k))) {
      window.history.replaceState(null, '', window.location.pathname + window.location.hash)
    }
    return out as { error: string } & Record<K, string>
  })
  return params
}

/** Translates an error code from the callback's address. */
export function useCallbackErrorText(): (code: string) => string {
  const { t } = useTranslation('errors')
  // A throttle from the address has no retry time to show.
  return (code: string) => t(code === 'auth.throttled' ? 'auth.throttled_later' : code, { defaultValue: t('auth.oidc_failed') })
}
