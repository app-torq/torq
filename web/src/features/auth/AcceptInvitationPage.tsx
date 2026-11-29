import { useEffect, useState, type SubmitEvent } from 'react'
import { useMutation, useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { api, isApiError } from '../../lib/api'
import { fieldErrors, useErrorText } from '../../lib/errors'
import { useServerInfo } from '../../app/branding'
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
  const { t } = useTranslation('auth')
  const errorText = useErrorText()
  const token = useLinkToken()
  const info = useServerInfo()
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
  const fe = fieldErrors(accept.error)
  const invalid = !token || isApiError(invitation.error, 'auth.link_invalid') || isApiError(accept.error, 'auth.link_invalid')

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

  const usernameError = fe.username ?? (isApiError(accept.error, 'user.username_taken') || free === false ? t('invitation.usernameTaken') : undefined)
  const instance = info.data?.branding.name || 'torq'
  return (
    <AuthCard title={t('invitation.title')} intro={t('invitation.intro', { instance, email: invitation.data.email })} onSubmit={submit}>
      {accept.isError && Object.keys(fe).length === 0 && !isApiError(accept.error, 'user.username_taken') && <ErrorBanner message={errorText(accept.error)} />}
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
