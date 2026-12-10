import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Send } from 'lucide-react'
import { api } from '../../lib/api'
import { queryKeys } from '../../lib/queryKeys'
import { fieldErrors, useErrorText } from '../../lib/errors'
import type { EmailResult, MyEmail } from '../../lib/types'
import { useSession } from '../../app/session'
import { Button } from '../../components/Button'
import { Checkbox, TextField } from '../../components/Field'
import { Badge, Card, ErrorBanner, Loading, Notice, PageHeader } from '../../components/ui'
import { TestResult } from './EmailServerPage'

const kinds = ['due_soon', 'overdue', 'weekly', 'monthly'] as const

/** Every user's address and the notification mails they want (#55). */
export function EmailNotificationsPage() {
  const { t } = useTranslation('email')
  const errorText = useErrorText()
  const mine = useQuery({ queryKey: queryKeys.myEmail, queryFn: () => api.get<MyEmail>('/me/email') })
  return (
    <div>
      <PageHeader title={t('mine.title')} subtitle={t('mine.intro')} />
      {mine.isPending && <Loading />}
      {mine.isError && <ErrorBanner message={errorText(mine.error)} onRetry={() => void mine.refetch()} />}
      {mine.data && <MyEmailForm value={mine.data} />}
    </div>
  )
}

function MyEmailForm({ value }: { value: MyEmail }) {
  const { t } = useTranslation('email')
  const qc = useQueryClient()
  const errorText = useErrorText()
  const { instance } = useSession()
  const [v, setV] = useState(value)
  const [base, setBase] = useState(value)
  const resend = useMutation({ mutationFn: () => api.post('/me/email/confirmation') })
  const save = useMutation({
    mutationFn: () => api.put<MyEmail>('/me/email', v),
    onSuccess: (data) => {
      setBase(data)
      setV(data)
      resend.reset()
      qc.setQueryData(queryKeys.myEmail, data)
      void qc.invalidateQueries({ queryKey: queryKeys.me })
    },
  })
  const test = useMutation({ mutationFn: () => api.post<{ result: EmailResult }>('/me/email/test').then((r) => r.result) })
  const fe = fieldErrors(save.error)
  const locked = instance.demo_mode
  const available = instance.email_available
  const dirty = JSON.stringify(v) !== JSON.stringify(base)
  return (
    <Card>
      <div className="space-y-4">
        {locked && <Notice tone="amber">{t('errors:demo.email_locked')}</Notice>}
        {!locked && !available && <Notice>{t('mine.unavailable')}</Notice>}
        {save.isSuccess && !dirty && <Notice tone="emerald">{t('common:state.saved')}</Notice>}
        {save.isError && Object.keys(fe).length === 0 && <ErrorBanner message={errorText(save.error)} />}
        <TextField
          label={t('mine.address')}
          type="email"
          value={v.email}
          onChange={(x) => { setV({ ...v, email: x }) }}
          optional
          maxLength={254}
          autoComplete="email"
          error={fe.email}
          disabled={locked}
        />
        {available && base.email !== '' && !dirty && (
          <div className="space-y-2">
            <div className="flex flex-wrap items-center gap-2">
              <Badge tone={base.confirmed ? 'emerald' : 'amber'}>{base.confirmed ? t('mine.confirmed') : t('mine.unconfirmed')}</Badge>
              {!base.confirmed && instance.email_confirmation && (
                <Button size="sm" onClick={() => { resend.mutate() }} disabled={resend.isPending || resend.isSuccess}>{t('mine.resend')}</Button>
              )}
            </div>
            {!base.confirmed && <p className="text-xs text-zinc-400">{instance.email_confirmation ? t('mine.confirmHint') : t('mine.askAdmin', { email: base.email })}</p>}
            {resend.isSuccess && <Notice tone="emerald">{t('mine.resent')}</Notice>}
            {resend.isError && <ErrorBanner message={errorText(resend.error)} />}
          </div>
        )}
        <fieldset className="space-y-2">
          <legend className="mb-1 text-sm font-medium text-zinc-300">{t('mine.send')}</legend>
          {kinds.map((k) => (
            <Checkbox key={k} label={t(`mine.kinds.${k}`)} checked={v[k]} disabled={locked || !available} onChange={(on) => { setV({ ...v, [k]: on }) }} />
          ))}
          <p className="text-xs text-zinc-400">{t('mine.visibility')}</p>
        </fieldset>
        <div className="flex flex-wrap gap-2">
          <Button variant="primary" onClick={() => { save.mutate() }} disabled={locked || save.isPending || !dirty}>{t('common:actions.save')}</Button>
          <Button onClick={() => { test.mutate() }} disabled={locked || !available || dirty || base.email === '' || test.isPending}>
            <Send size={14} />
            {test.isPending ? t('test.sending') : t('mine.test')}
          </Button>
        </div>
        {test.isError && <ErrorBanner message={errorText(test.error)} />}
        {test.data && <TestResult result={test.data} />}
      </div>
    </Card>
  )
}
