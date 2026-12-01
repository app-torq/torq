import { useEffect, useState, type SubmitEvent } from 'react'
import { useMutation, useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { api, isApiError } from '../../lib/api'
import { fieldErrors, useErrorText } from '../../lib/errors'
import { useServerInfo } from '../../app/branding'
import { startOidc, useCallbackErrorText, useCallbackParams, useOidcLabel } from '../../lib/oidc'
import { Button } from '../../components/Button'
import { TextField } from '../../components/Field'
import { ErrorBanner, Loading } from '../../components/ui'
import { AuthCard } from './AuthCard'
import { useLinkToken } from './linkToken'

interface InvitationInfo {
  email: string
  display_name: string
  expires_at: string
}

const usernameRe = /^[a-zA-Z0-9._-]{3,32}$/

/**
 * The page an invitation link opens (#61). Opening it doesn't use the link;
 * submitting sets up the account and leads to the sign-in page, which never
 * signs anyone in on its own.
 */
export function AcceptInvitationPage() {
  const { t, i18n } = useTranslation('auth')
  const errorText = useErrorText()
  const token = useLinkToken()
  const info = useServerInfo()
  // Single sign-on (#46): the person may link the provider instead of
  // choosing a password, and must when local sign-in is off.
  const oidc = Boolean(info.data?.oidc)
  const passwordAllowed = !oidc || info.data?.local_sign_in !== false
  const oidcLabel = useOidcLabel(info.data)
  const callback = useCallbackParams()
  const callbackError = useCallbackErrorText()
  const invitation = useQuery({
    queryKey: ['invitation', token],
    queryFn: () => api.post<InvitationInfo>('/auth/invitation', { token }),
    enabled: token !== '',
    retry: false,
    staleTime: Infinity,
  })
  const [username, setUsername] = useState('')
  const [displayName, setDisplayName] = useState<string | null>(null)
  const [password, setPassword] = useState('')
  const [repeat, setRepeat] = useState('')
  const [mismatch, setMismatch] = useState(false)
  const free = useUsernameCheck(token, username)
  const name = displayName ?? invitation.data?.display_name ?? ''

  const accept = useMutation({
    mutationFn: () => api.post<{ username: string }>('/auth/invitation/accept', { token, username: username.trim(), display_name: name, password }),
    onSuccess: ({ username: u }) => { window.location.assign(`/?username=${encodeURIComponent(u)}`) },
  })
  const viaProvider = useMutation({
    mutationFn: () => startOidc('invitation', { invitation: token, username: username.trim(), display_name: name, locale: i18n.language }),
  })
  const fe = { ...fieldErrors(viaProvider.error), ...fieldErrors(accept.error) }
  const invalid = !token || [invitation.error, accept.error, viaProvider.error].some((e) => isApiError(e, 'auth.link_invalid'))

  const submit = (e: SubmitEvent) => {
    e.preventDefault()
    if (password !== repeat) {
      setMismatch(true)
      return
    }
    setMismatch(false)
    accept.mutate()
  }
  const noop = (e: SubmitEvent) => { e.preventDefault() }

  if (invalid) {
    return (
      <AuthCard title={t('invitation.title')} onSubmit={noop}>
        <ErrorBanner message={t('invitation.invalid')} />
        <a href="/" className="focus-ring text-sm text-sky-300 hover:underline">{t('invitation.toApp')}</a>
      </AuthCard>
    )
  }
  if (invitation.isPending) {
    return <AuthCard title={t('invitation.title')} onSubmit={noop}><Loading /></AuthCard>
  }
  if (invitation.isError) {
    return (
      <AuthCard title={t('invitation.title')} onSubmit={noop}>
        <ErrorBanner message={errorText(invitation.error)} onRetry={() => void invitation.refetch()} />
      </AuthCard>
    )
  }

  const taken = [accept.error, viaProvider.error].some((e) => isApiError(e, 'user.username_taken')) || callback.error === 'user.username_taken'
  const usernameError = fe.username ?? (taken || free === false ? t('invitation.usernameTaken') : undefined)
  const otherError = [accept.error, viaProvider.error].find((e) => e && Object.keys(fieldErrors(e)).length === 0 && !isApiError(e, 'user.username_taken'))
  const instance = info.data?.branding.name || 'torq'
  return (
    <AuthCard title={t('invitation.title')} intro={t('invitation.intro', { instance, email: invitation.data.email })} onSubmit={submit}>
      {otherError ? <ErrorBanner message={errorText(otherError)} /> : callback.error && callback.error !== 'user.username_taken' && <ErrorBanner message={callbackError(callback.error)} />}
      <TextField
        label={t('fields.username')}
        value={username}
        onChange={setUsername}
        error={usernameError}
        hint={free === true ? t('invitation.usernameFree') : t('invitation.usernameHint')}
        autoComplete="username"
        maxLength={32}
        autoFocus
        required
      />
      <TextField label={t('fields.displayName')} value={name} onChange={setDisplayName} error={fe.display_name} maxLength={64} autoComplete="name" required />
      {passwordAllowed && (
        <>
          <TextField label={t('fields.password')} type="password" value={password} onChange={setPassword} error={fe.password} hint={t('fields.passwordHint')} autoComplete="new-password" required />
          <TextField
            label={t('fields.confirmPassword')}
            type="password"
            value={repeat}
            onChange={setRepeat}
            error={mismatch ? t('password.mismatch') : undefined}
            autoComplete="new-password"
            required
          />
          <Button type="submit" variant="primary" className="w-full" disabled={accept.isPending || !username.trim() || !name.trim() || !password || !repeat}>
            {t('invitation.submit')}
          </Button>
        </>
      )}
      {oidc && (
        <>
          {passwordAllowed && <p className="text-center text-sm text-zinc-400">{t('oidc.or')}</p>}
          <Button
            variant={passwordAllowed ? 'secondary' : 'primary'}
            className="w-full"
            disabled={viaProvider.isPending || !username.trim() || !name.trim()}
            onClick={() => { viaProvider.mutate() }}
          >
            {t('oidc.acceptWith', { name: oidcLabel })}
          </Button>
        </>
      )}
    </AuthCard>
  )
}

/** Asks the server whether a well-formed username is free, after typing pauses. */
function useUsernameCheck(token: string, username: string): boolean | undefined {
  const [result, setResult] = useState<{ name: string; free: boolean } | null>(null)
  const name = username.trim()
  useEffect(() => {
    if (!token || !usernameRe.test(name)) return
    let cancelled = false
    const timer = window.setTimeout(() => {
      api.post<{ available: boolean }>('/auth/invitation/username', { token, username: name })
        .then((r) => { if (!cancelled) setResult({ name, free: r.available }) })
        .catch(() => { /* the form still reports a taken name on submit */ })
    }, 400)
    return () => { cancelled = true; window.clearTimeout(timer) }
  }, [token, name])
  return result?.name === name ? result.free : undefined
}
