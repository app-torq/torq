import { useState } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { api } from '../../lib/api'
import { fieldErrors, useErrorText } from '../../lib/errors'
import { queryKeys } from '../../lib/queryKeys'
import { useFormat } from '../../lib/useFormat'
import type { WebdavCredentials } from '../../lib/types'
import { Button } from '../../components/Button'
import { TextField } from '../../components/Field'
import { ConfirmDialog } from '../../components/Dialog'
import { Badge, Card, ErrorBanner, Loading, Notice } from '../../components/ui'
import { useWebdavCredentials } from '../library/hooks'

/**
 * The account on the WebDAV server the library imports from (#170). The
 * password is only ever sent, never shown again: the server doesn't return it.
 */
export function WebdavCard({ label }: { label: string }) {
  const { t } = useTranslation(['settings', 'common'])
  const errorText = useErrorText()
  const fmt = useFormat()
  const qc = useQueryClient()
  const creds = useWebdavCredentials()
  const [replacing, setReplacing] = useState(false)
  const [removing, setRemoving] = useState(false)
  const [saved, setSaved] = useState(false)
  const [username, setUsername] = useState('')
  const [password, setPassword] = useState('')

  const store = (c: WebdavCredentials) => {
    qc.setQueryData(queryKeys.webdavCredentials, c)
    // Listings made with the old account are stale now.
    void qc.invalidateQueries({ queryKey: queryKeys.webdav, predicate: (q) => q.queryKey[1] === 'files' })
  }

  const save = useMutation({
    mutationFn: () => api.put<WebdavCredentials>('/me/webdav', { username: username.trim(), password }),
    onSuccess: (c) => {
      store(c)
      setPassword('')
      setReplacing(false)
      setSaved(true)
    },
    onError: () => { setPassword('') },
  })
  const remove = useMutation({
    mutationFn: () => api.del('/me/webdav'),
    onSuccess: () => {
      store({ configured: false })
      setRemoving(false)
      setSaved(false)
      setUsername('')
    },
  })
  const fe = fieldErrors(save.error)
  const configured = creds.data?.configured ?? false

  const startReplace = () => {
    setUsername(creds.data?.username ?? '')
    setPassword('')
    setSaved(false)
    save.reset()
    setReplacing(true)
  }

  return (
    <Card title={label} actions={configured ? <Badge tone="emerald">{t('security.webdav.connected')}</Badge> : undefined}>
      <p className="mb-4 text-sm text-zinc-400">{t('security.webdav.intro', { name: label })}</p>
      {creds.isPending && <Loading />}
      {creds.isError && <ErrorBanner message={errorText(creds.error)} onRetry={() => void creds.refetch()} />}
      {saved && configured && !replacing && <div className="mb-4"><Notice tone="emerald">{t('security.webdav.saved')}</Notice></div>}
      {creds.data && configured && !replacing && (
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="min-w-0">
            <div className="text-sm text-zinc-100">{t('security.webdav.signedInAs', { account: creds.data.username ?? '' })}</div>
            {creds.data.verified_at && (
              <div className="text-xs text-zinc-400">{t('security.webdav.verified', { date: fmt.dateTime(creds.data.verified_at) })}</div>
            )}
          </div>
          <div className="flex gap-2">
            <Button size="sm" onClick={startReplace}>{t('security.webdav.replace')}</Button>
            <Button size="sm" variant="ghost" onClick={() => { remove.reset(); setRemoving(true) }}>{t('common:actions.remove')}</Button>
          </div>
        </div>
      )}
      {creds.data && (!configured || replacing) && (
        <form
          className="space-y-4"
          onSubmit={(e) => { e.preventDefault(); save.mutate() }}
          noValidate
        >
          <p className="text-sm text-zinc-300">{t('security.webdav.appPasswordHint')}</p>
          {save.isError && Object.keys(fe).length === 0 && <ErrorBanner message={errorText(save.error)} />}
          <TextField
            label={t('security.webdav.username')}
            value={username}
            onChange={setUsername}
            error={fe.username}
            autoComplete="off"
            autoCapitalize="none"
            spellCheck={false}
            maxLength={200}
          />
          <TextField
            label={t('security.webdav.password')}
            type="password"
            value={password}
            onChange={setPassword}
            error={fe.password}
            autoComplete="new-password"
            maxLength={1000}
          />
          <div className="flex gap-2">
            <Button type="submit" variant="primary" disabled={save.isPending || !username.trim() || !password}>
              {save.isPending ? t('security.webdav.checking') : t('security.webdav.save')}
            </Button>
            {replacing && <Button onClick={() => { setReplacing(false); save.reset() }}>{t('common:actions.cancel')}</Button>}
          </div>
        </form>
      )}
      <ConfirmDialog
        open={removing}
        title={t('security.webdav.removeTitle', { name: label })}
        body={t('security.webdav.removeBody')}
        confirmLabel={t('common:actions.remove')}
        danger
        busy={remove.isPending}
        error={remove.isError ? errorText(remove.error) : undefined}
        onConfirm={() => { remove.mutate() }}
        onClose={() => { setRemoving(false); remove.reset() }}
      />
    </Card>
  )
}
