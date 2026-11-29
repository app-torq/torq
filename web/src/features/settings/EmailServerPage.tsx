import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Send } from 'lucide-react'
import { api } from '../../lib/api'
import { queryKeys } from '../../lib/queryKeys'
import { fieldErrors, useErrorText } from '../../lib/errors'
import { useFormat } from '../../lib/useFormat'
import type { EmailDelivery, EmailResult, EmailSecurity, EmailSettings, EmailSettingsInput, ListResponse } from '../../lib/types'
import { useSession } from '../../app/session'
import { Button } from '../../components/Button'
import { Checkbox, SelectField, TextField } from '../../components/Field'
import { Badge, Card, ErrorBanner, Loading, Notice, PageHeader, Table } from '../../components/ui'

const defaultPort: Record<EmailSecurity, number> = { tls: 465, starttls: 587, none: 25 }

/** The mail server notification mail goes through (#55). */
export function EmailServerPage() {
  const { t } = useTranslation('email')
  const errorText = useErrorText()
  const settings = useQuery({
    queryKey: queryKeys.emailSettings,
    queryFn: () => api.get<{ settings: EmailSettings }>('/settings/email').then((r) => r.settings),
  })
  return (
    <div className="space-y-6">
      <PageHeader title={t('server.title')} subtitle={t('server.intro')} />
      {settings.isPending && <Loading />}
      {settings.isError && <ErrorBanner message={errorText(settings.error)} onRetry={() => void settings.refetch()} />}
      {settings.data && (
        <>
          <ServerForm settings={settings.data} />
          <TestCard settings={settings.data} />
          <Card title={t('log.title')}>
            <EmailLog />
          </Card>
        </>
      )}
    </div>
  )
}

type PasswordMode = 'keep' | 'change' | 'remove'

function ServerForm({ settings }: { settings: EmailSettings }) {
  const { t } = useTranslation('email')
  const qc = useQueryClient()
  const errorText = useErrorText()
  const { instance } = useSession()
  const fromEnv = settings.source === 'environment'
  const [v, setV] = useState({
    enabled: settings.enabled, host: settings.host, port: String(settings.port), security: settings.security,
    username: settings.username, from_address: settings.from_address, from_name: settings.from_name,
    password_reset_enabled: settings.password_reset_enabled,
  })
  const [password, setPassword] = useState('')
  const [pwMode, setPwMode] = useState<PasswordMode>(settings.password_set ? 'keep' : 'change')
  const patch = (p: Partial<typeof v>) => { setV((prev) => ({ ...prev, ...p })) }
  const save = useMutation({
    mutationFn: () => {
      const body: EmailSettingsInput = { ...v, port: Number(v.port) || 0 }
      if (!fromEnv) {
        if (pwMode === 'remove') body.password = ''
        else if (pwMode === 'change' && password !== '') body.password = password
      }
      return api.put<{ settings: EmailSettings }>('/settings/email', body).then((r) => r.settings)
    },
    onSuccess: (data) => {
      setPassword('')
      setPwMode(data.password_set ? 'keep' : 'change')
      qc.setQueryData(queryKeys.emailSettings, data)
      // The users' page reads email_available from the session.
      void qc.invalidateQueries({ queryKey: queryKeys.me })
    },
  })
  const fe = fieldErrors(save.error)
  const locked = instance.demo_mode
  const server = locked || fromEnv
  const changeSecurity = (security: string) => {
    const s = security as EmailSecurity
    // Follow the usual port unless one was typed.
    const port = Object.values(defaultPort).map(String).includes(v.port) || v.port === '' ? String(defaultPort[s]) : v.port
    patch({ security: s, port })
  }
  return (
    <Card title={t('server.settings')}>
      <div className="space-y-4">
        {locked && <Notice tone="amber">{t('errors:demo.email_locked')}</Notice>}
        {fromEnv && <Notice>{t('server.fromEnv')}</Notice>}
        {save.isSuccess && <Notice tone="emerald">{t('common:state.saved')}</Notice>}
        {save.isError && Object.keys(fe).length === 0 && <ErrorBanner message={errorText(save.error)} />}
        <Checkbox label={t('server.enabled')} checked={v.enabled} disabled={locked} onChange={(on) => { patch({ enabled: on }) }} />
        <p className="text-xs text-zinc-400">{t('server.enabledHint')}</p>
        <div className="form-grid grid grid-cols-1 gap-4 sm:grid-cols-[3fr_1fr]">
          <TextField label={t('server.host')} value={v.host} onChange={(x) => { patch({ host: x }) }} placeholder="smtp.example.com" maxLength={253} autoComplete="off" error={fe.host} disabled={server} />
          <TextField label={t('server.port')} value={v.port} onChange={(x) => { patch({ port: x.replace(/\D/g, '') }) }} inputMode="numeric" placeholder={String(defaultPort[v.security])} error={fe.port} disabled={server} />
        </div>
        <SelectField
          label={t('server.security')}
          value={v.security}
          onChange={changeSecurity}
          options={(['starttls', 'tls', 'none'] as const).map((s) => ({ value: s, label: t(`security.${s}`) }))}
          hint={t(`securityHint.${v.security}`)}
          error={fe.security}
          disabled={server}
        />
        <div className="form-grid grid grid-cols-1 gap-4 sm:grid-cols-2">
          <TextField label={t('server.username')} value={v.username} onChange={(x) => { patch({ username: x }) }} optional maxLength={255} autoComplete="off" error={fe.username} disabled={server} />
          {pwMode === 'keep' || (fromEnv && settings.password_set) ? (
            <div>
              <div className="mb-1 text-sm text-zinc-300">{t('server.password')}</div>
              <div className="flex flex-wrap items-center gap-2">
                <Badge tone="emerald">{t('server.passwordSet')}</Badge>
                {!server && (
                  <>
                    <Button size="sm" variant="ghost" onClick={() => { setPwMode('change') }}>{t('server.passwordChange')}</Button>
                    <Button size="sm" variant="ghost" onClick={() => { setPwMode('remove') }}>{t('server.passwordRemove')}</Button>
                  </>
                )}
              </div>
            </div>
          ) : pwMode === 'remove' ? (
            <div>
              <div className="mb-1 text-sm text-zinc-300">{t('server.password')}</div>
              <div className="flex flex-wrap items-center gap-2">
                <span className="text-sm text-zinc-400">{t('server.passwordWillRemove')}</span>
                <Button size="sm" variant="ghost" onClick={() => { setPwMode('keep') }}>{t('common:actions.cancel')}</Button>
              </div>
            </div>
          ) : (
            <TextField label={t('server.password')} type="password" value={password} onChange={setPassword} optional maxLength={255} autoComplete="new-password" error={fe.password} disabled={server} />
          )}
        </div>
        <div className="form-grid grid grid-cols-1 gap-4 sm:grid-cols-2">
          <TextField label={t('server.fromAddress')} type="email" value={v.from_address} onChange={(x) => { patch({ from_address: x }) }} placeholder="torq@example.com" maxLength={254} error={fe.from_address} disabled={server} />
          <TextField label={t('server.fromName')} value={v.from_name} onChange={(x) => { patch({ from_name: x }) }} optional maxLength={120} placeholder={instance.branding.name || 'torq'} hint={t('server.fromNameHint')} error={fe.from_name} disabled={server} />
        </div>
        <div>
          <Checkbox label={t('server.reset')} checked={v.password_reset_enabled} disabled={locked} onChange={(on) => { patch({ password_reset_enabled: on }) }} />
          <p className="mt-1 text-xs text-zinc-400">{t('server.resetHint')}</p>
          {v.password_reset_enabled && !settings.base_url_configured && <p className="mt-1 text-xs text-amber-300">{t('server.resetNeedsBaseUrl')}</p>}
          {v.password_reset_enabled && settings.base_url_configured && !(settings.enabled && v.enabled) && (
            <p className="mt-1 text-xs text-amber-300">{t('server.resetNeedsEmail')}</p>
          )}
        </div>
        <Status settings={settings} />
        <div>
          <Button variant="primary" onClick={() => { save.mutate() }} disabled={locked || save.isPending}>{t('common:actions.save')}</Button>
        </div>
      </div>
    </Card>
  )
}

function Status({ settings }: { settings: EmailSettings }) {
  const { t } = useTranslation('email')
  const fmt = useFormat()
  const time = (iso: string) => `${fmt.date(iso.slice(0, 10))} ${new Date(iso).toLocaleTimeString(undefined, { hour: '2-digit', minute: '2-digit' })}`
  const { last_success_at: ok, last_error: err, last_error_at: errAt } = settings.status
  if (!ok && !err) return null
  const failedLast = err && errAt && (!ok || errAt > ok)
  return (
    <div className="space-y-1 text-sm" data-testid="email-status">
      {ok && <p className="text-zinc-400">{t('server.lastSuccess', { time: time(ok) })}</p>}
      {failedLast && <p className="text-red-300">{t('server.lastError', { time: time(errAt), error: errorLabel(t, err) })}</p>}
    </div>
  )
}

/** "email.auth_failed: 535 …" → translated reason plus the server's reply. */
function errorLabel(t: (k: string) => string, raw: string): string {
  const [code = '', ...rest] = raw.split(': ')
  const detail = rest.join(': ')
  const label = code.startsWith('email.') ? t(`errors:${code}`) : raw
  return detail && label !== raw ? `${label} (${detail})` : label
}

function TestCard({ settings }: { settings: EmailSettings }) {
  const { t } = useTranslation('email')
  const qc = useQueryClient()
  const errorText = useErrorText()
  const { user, instance } = useSession()
  const [to, setTo] = useState(user.email)
  const send = useMutation({
    mutationFn: () => api.post<{ result: EmailResult }>('/settings/email/test', { to }).then((r) => r.result),
    onSettled: () => {
      void qc.invalidateQueries({ queryKey: queryKeys.emailSettings })
      void qc.invalidateQueries({ queryKey: ['email', 'deliveries'] })
    },
  })
  const fe = fieldErrors(send.error)
  const r = send.data
  return (
    <Card title={t('test.title')}>
      <div className="space-y-3">
        <p className="text-sm text-zinc-400">{settings.enabled ? t('test.intro') : t('test.introOff')}</p>
        <div className="flex flex-wrap items-end gap-2">
          <TextField className="min-w-0 flex-1" label={t('test.to')} type="email" value={to} onChange={setTo} maxLength={254} error={fe.to} disabled={instance.demo_mode} />
          <Button onClick={() => { send.mutate() }} disabled={instance.demo_mode || send.isPending || to.trim() === ''}>
            <Send size={14} />
            {send.isPending ? t('test.sending') : t('test.send')}
          </Button>
        </div>
        {send.isError && Object.keys(fe).length === 0 && <ErrorBanner message={errorText(send.error)} />}
        {r && <TestResult result={r} />}
      </div>
    </Card>
  )
}

export function TestResult({ result }: { result: EmailResult }) {
  const { t } = useTranslation('email')
  if (result.ok) return <Notice tone="emerald">{t('test.ok')}</Notice>
  return (
    <div role="alert" className="rounded-md border border-red-500/30 bg-red-500/10 px-3 py-2 text-sm text-red-200">
      <p>{t(`errors:${result.error ?? 'email.failed'}`)}</p>
      {result.detail && <p className="mt-1 break-all font-mono text-xs text-red-300/80">{result.detail}</p>}
    </div>
  )
}

const PAGE = 20
const tone = { pending: 'amber', succeeded: 'emerald', failed: 'red' } as const

function EmailLog() {
  const { t } = useTranslation('email')
  const fmt = useFormat()
  const errorText = useErrorText()
  const [page, setPage] = useState(0)
  const log = useQuery({
    queryKey: queryKeys.emailDeliveries(page),
    queryFn: () => api.get<ListResponse<EmailDelivery>>('/settings/email/deliveries', { limit: PAGE, offset: page * PAGE }),
  })
  const time = (iso: string) => `${fmt.date(iso.slice(0, 10))} ${new Date(iso).toLocaleTimeString(undefined, { hour: '2-digit', minute: '2-digit' })}`
  if (log.isPending) return <Loading />
  if (log.isError) return <ErrorBanner message={errorText(log.error)} />
  if (log.data.items.length === 0) return <p className="text-sm text-zinc-400">{t('log.empty')}</p>
  const pages = Math.ceil(log.data.total / PAGE)
  return (
    <div className="space-y-2">
      <Table>
          <thead>
            <tr>
              <th>{t('log.time')}</th>
              <th>{t('log.recipient')}</th>
              <th>{t('log.kind')}</th>
              <th>{t('log.result')}</th>
              <th className="text-right">{t('log.attempts')}</th>
            </tr>
          </thead>
          <tbody>
            {log.data.items.map((d) => (
              <tr key={d.id}>
                <td className="whitespace-nowrap tabular-nums text-zinc-400">{time(d.created_at)}</td>
                <td className="break-all">{d.address}</td>
                <td>{t(`kinds.${d.kind}`)}</td>
                <td>
                  <Badge tone={tone[d.status]}>{t(`status.${d.status}`)}</Badge>
                  {d.last_error && (
                    <div className="mt-1 text-xs text-zinc-400">
                      {t(`errors:${d.last_error}`)}
                      {d.last_detail && <span className="block break-all font-mono">{d.last_detail}</span>}
                    </div>
                  )}
                </td>
                <td className="text-right tabular-nums">{d.attempt_count}</td>
              </tr>
            ))}
          </tbody>
        </Table>
      {pages > 1 && (
        <div className="flex items-center justify-end gap-2">
          <Button size="sm" disabled={page === 0} onClick={() => { setPage(page - 1) }}>{t('common:actions.back')}</Button>
          <span className="text-xs text-zinc-400">{page + 1} / {pages}</span>
          <Button size="sm" disabled={page + 1 >= pages} onClick={() => { setPage(page + 1) }}>{t('common:actions.loadMore')}</Button>
        </div>
      )}
    </div>
  )
}
