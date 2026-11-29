import { useState, type SubmitEvent } from 'react'
import { useMutation } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { api, isApiError } from '../../lib/api'
import { fieldErrors, useErrorText } from '../../lib/errors'
import { Button } from '../../components/Button'
import { TextField } from '../../components/Field'
import { ErrorBanner, Notice } from '../../components/ui'
import { AuthCard } from './AuthCard'

/** Public pages for password reset and address confirmation (#60). */
export const accountLinkPaths = ['/forgot-password', '/reset-password', '/confirm-email'] as const

export function isAccountLinkPath(path: string): boolean {
  return (accountLinkPaths as readonly string[]).includes(path)
}

export function AccountLinkPage({ path }: { path: string }) {
  if (path === '/reset-password') return <ResetPasswordPage />
  if (path === '/confirm-email') return <ConfirmEmailPage />
  return <ForgotPasswordPage />
}

/**
 * The token is in the link's fragment, so it never reaches server logs. It is
 * read once and removed from the address bar.
 */
function useLinkToken(): string {
  const [token] = useState(() => {
    const raw = window.location.hash.slice(1)
    if (raw) window.history.replaceState(null, '', window.location.pathname)
    return raw
  })
  return token
}

const linkClass = 'focus-ring text-sm text-sky-300 hover:underline'

export function ForgotPasswordPage() {
  const { t } = useTranslation('auth')
  const errorText = useErrorText()
  const [login, setLogin] = useState('')
  const request = useMutation({ mutationFn: () => api.post('/auth/password-reset', { login: login.trim() }) })
  const submit = (e: SubmitEvent) => {
    e.preventDefault()
    request.mutate()
  }
  return (
    <AuthCard title={t('forgot.title')} intro={request.isSuccess ? undefined : t('forgot.intro')} onSubmit={submit}>
      {request.isSuccess ? (
        <>
          <Notice tone="emerald">{t('forgot.sent')}</Notice>
          <p className="text-sm text-zinc-400">{t('forgot.noAddress')}</p>
        </>
      ) : (
        <>
          {request.isError && <ErrorBanner message={errorText(request.error)} />}
          <TextField label={t('forgot.login')} value={login} onChange={setLogin} autoComplete="username" maxLength={254} autoFocus required />
          <Button type="submit" variant="primary" className="w-full" disabled={request.isPending || !login.trim()}>
            {t('forgot.submit')}
          </Button>
        </>
      )}
      <a href="/" className={linkClass}>{t('forgot.back')}</a>
    </AuthCard>
  )
}

export function ResetPasswordPage() {
  const { t } = useTranslation('auth')
  const errorText = useErrorText()
  const token = useLinkToken()
  const [next, setNext] = useState('')
  const [repeat, setRepeat] = useState('')
  const [mismatch, setMismatch] = useState(false)
  const reset = useMutation({ mutationFn: () => api.post('/auth/password-reset/complete', { token, new_password: next }) })
  const fe = fieldErrors(reset.error)
  const invalid = !token || isApiError(reset.error, 'auth.link_invalid')

  const submit = (e: SubmitEvent) => {
    e.preventDefault()
    if (next !== repeat) {
      setMismatch(true)
      return
    }
    setMismatch(false)
    reset.mutate()
  }

  if (reset.isSuccess) {
    return (
      <AuthCard title={t('reset.title')} onSubmit={(e) => { e.preventDefault() }}>
        <Notice tone="emerald">{t('reset.done')}</Notice>
        <a href="/" className={linkClass}>{t('reset.signIn')}</a>
      </AuthCard>
    )
  }
  if (invalid) {
    return (
      <AuthCard title={t('reset.title')} onSubmit={(e) => { e.preventDefault() }}>
        <ErrorBanner message={t('reset.invalid')} />
        <a href="/forgot-password" className={linkClass}>{t('reset.requestNew')}</a>
      </AuthCard>
    )
  }
  return (
    <AuthCard title={t('reset.title')} intro={t('reset.intro')} onSubmit={submit}>
      {reset.isError && Object.keys(fe).length === 0 && <ErrorBanner message={errorText(reset.error)} />}
      <TextField label={t('fields.newPassword')} type="password" value={next} onChange={setNext} error={fe.new_password} hint={t('fields.passwordHint')} autoComplete="new-password" autoFocus required />
      <TextField
        label={t('fields.confirmPassword')}
        type="password"
        value={repeat}
        onChange={setRepeat}
        error={mismatch ? t('password.mismatch') : undefined}
        autoComplete="new-password"
        required
      />
      <Button type="submit" variant="primary" className="w-full" disabled={reset.isPending || !next || !repeat}>
        {t('reset.submit')}
      </Button>
    </AuthCard>
  )
}

/** Confirming needs a click, so mail scanners that open links don't use it up. */
export function ConfirmEmailPage() {
  const { t } = useTranslation('auth')
  const errorText = useErrorText()
  const token = useLinkToken()
  const confirm = useMutation({ mutationFn: () => api.post('/auth/email/confirm', { token }) })
  const invalid = !token || isApiError(confirm.error, 'auth.link_invalid')
  const submit = (e: SubmitEvent) => {
    e.preventDefault()
    confirm.mutate()
  }
  return (
    <AuthCard title={t('confirm.title')} intro={confirm.isSuccess || invalid ? undefined : t('confirm.intro')} onSubmit={submit}>
      {confirm.isSuccess ? (
        <Notice tone="emerald">{t('confirm.done')}</Notice>
      ) : invalid ? (
        <ErrorBanner message={t('confirm.invalid')} />
      ) : (
        <>
          {confirm.isError && <ErrorBanner message={errorText(confirm.error)} />}
          <Button type="submit" variant="primary" className="w-full" disabled={confirm.isPending}>
            {t('confirm.submit')}
          </Button>
        </>
      )}
      <a href="/" className={linkClass}>{t('confirm.toApp')}</a>
    </AuthCard>
  )
}
