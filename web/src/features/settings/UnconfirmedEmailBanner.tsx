import { useMutation, useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { api } from '../../lib/api'
import { queryKeys } from '../../lib/queryKeys'
import { useErrorText } from '../../lib/errors'
import type { MyEmail } from '../../lib/types'
import { useSession } from '../../app/session'
import { Button } from '../../components/Button'
import { Notice } from '../../components/ui'

/** Warns users who chose reminder emails that their address isn't confirmed, so the emails don't reach them. */
export function UnconfirmedEmailBanner() {
  const { t } = useTranslation('email')
  const errorText = useErrorText()
  const { instance } = useSession()
  const show = !instance.demo_mode && instance.email_available
  const mine = useQuery({ queryKey: queryKeys.myEmail, queryFn: () => api.get<MyEmail>('/me/email'), enabled: show })
  const resend = useMutation({ mutationFn: () => api.post('/me/email/confirmation') })
  const d = mine.data
  if (!show || !d || d.email === '' || d.confirmed !== false || !(d.due_soon || d.overdue || d.weekly || d.monthly)) return null
  return (
    <div className="mb-4">
      <Notice tone="amber">
        <p>{t(instance.email_confirmation ? 'mine.unconfirmedBanner' : 'mine.askAdmin', { email: d.email })}</p>
        <div className="mt-2 flex flex-wrap items-center gap-x-3 gap-y-2">
          {instance.email_confirmation && (
            <Button size="sm" onClick={() => { resend.mutate() }} disabled={resend.isPending || resend.isSuccess}>{t('mine.resend')}</Button>
          )}
          <Link to="/settings/notifications" className="text-sky-300 hover:underline">{t('mine.settingsLink')}</Link>
        </div>
        {resend.isSuccess && <p className="mt-2 text-emerald-200">{t('mine.resent')}</p>}
        {resend.isError && <p className="mt-2 text-red-300">{errorText(resend.error)}</p>}
      </Notice>
    </div>
  )
}
