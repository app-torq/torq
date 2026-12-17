import { useState } from 'react'
import { useMutation, useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { api } from '../../lib/api'
import { queryKeys } from '../../lib/queryKeys'
import { fieldErrors, useErrorText } from '../../lib/errors'
import type { AccessLevel, ListResponse, Locale, Vehicle } from '../../lib/types'
import { useSession } from '../../app/session'
import { useRoles } from './RolesPage'
import { Button } from '../../components/Button'
import { SelectField, TextField } from '../../components/Field'
import { Dialog } from '../../components/Dialog'
import { ErrorBanner, Loading } from '../../components/ui'

type Choice = AccessLevel | 'none'

/**
 * Invites a user by email (#61): the administrator sets role, vehicles,
 * second factor and language; the invited person chooses the rest.
 */
export function InviteUserDialog({ onClose, onInvited }: { onClose: () => void; onInvited: () => void }) {
  const { t } = useTranslation(['settings', 'common'])
  const errorText = useErrorText()
  const { user: me } = useSession()
  const roles = useRoles()
  const member = roles.data?.items.find((r) => r.builtin_key === 'member')
  const [email, setEmail] = useState('')
  const [roleId, setRoleId] = useState('')
  const [mfaRequired, setMfaRequired] = useState(false)
  const [locale, setLocale] = useState<Locale>(me.locale)
  const [choices, setChoices] = useState<Record<number, Choice>>({})
  const role = roleId || String(member?.id ?? '')
  const selected = roles.data?.items.find((r) => String(r.id) === role)
  const assigned = selected !== undefined && !selected.all_vehicles && selected.builtin_key !== 'admin'
  const vehicles = useQuery({
    queryKey: [...queryKeys.vehicles, 'all'],
    queryFn: () => api.get<ListResponse<Vehicle>>('/vehicles', { archived: 'all' }),
    enabled: assigned,
  })

  const invite = useMutation({
    mutationFn: () => api.post('/users/invitations', {
      email: email.trim(),
      ...(role ? { role_id: Number(role) } : {}),
      mfa_required: mfaRequired,
      locale,
      vehicles: assigned
        ? Object.entries(choices).filter(([, c]) => c !== 'none').map(([id, level]) => ({ vehicle_id: Number(id), level }))
        : [],
    }),
    onSuccess: onInvited,
  })
  const fe = fieldErrors(invite.error)
  const levels: { value: Choice; label: string }[] = [
    { value: 'none', label: t('users.access.none') },
    { value: 'view', label: t('users.access.view') },
    { value: 'edit', label: t('users.access.edit') },
  ]

  return (
    <Dialog
      open
      onClose={onClose}
      title={t('users.invite.title')}
      footer={
        <>
          <Button onClick={onClose}>{t('common:actions.cancel')}</Button>
          <Button variant="primary" disabled={invite.isPending || !email.trim()} onClick={() => { invite.mutate() }}>
            {t('users.invite.send')}
          </Button>
        </>
      }
    >
      <div className="space-y-4">
        <p className="text-sm text-zinc-400">{t('users.invite.intro')}</p>
        {invite.isError && Object.keys(fe).length === 0 && <ErrorBanner message={errorText(invite.error)} />}
        <TextField label={t('users.email')} type="email" value={email} onChange={setEmail} error={fe.email} maxLength={254} autoComplete="off" autoFocus required />
        <SelectField
          label={t('users.role')}
          value={role}
          onChange={setRoleId}
          error={fe.role_id}
          options={(roles.data?.items ?? []).map((r) => ({ value: String(r.id), label: r.name }))}
        />
        {assigned && (
          <fieldset className="space-y-2">
            <legend className="mb-1 text-sm font-medium text-zinc-200">{t('users.invite.vehicles')}</legend>
            {vehicles.isPending && <Loading />}
            {vehicles.isError && <ErrorBanner message={errorText(vehicles.error)} />}
            {vehicles.data?.items.length === 0 && <p className="text-sm text-zinc-400">{t('users.invite.vehiclesNone')}</p>}
            {vehicles.data && vehicles.data.items.length > 0 && (
              <ul className="max-h-[35dvh] divide-y divide-zinc-800 overflow-y-auto rounded-md border border-zinc-800">
                {vehicles.data.items.map((v) => {
                  const name = `${v.make} ${v.model}`
                  return (
                    <li key={v.id} className="flex flex-wrap items-center justify-between gap-2 px-3 py-2 text-sm">
                      <span className="text-zinc-100">{name}{v.license_plate ? <span className="ml-2 text-zinc-400">{v.license_plate}</span> : null}</span>
                      <select
                        aria-label={name}
                        className="focus-ring rounded border border-zinc-700 bg-zinc-950 px-2 py-1 text-sm"
                        value={choices[v.id] ?? 'none'}
                        onChange={(e) => { setChoices({ ...choices, [v.id]: e.target.value as Choice }) }}
                      >
                        {levels.map((l) => <option key={l.value} value={l.value}>{l.label}</option>)}
                      </select>
                    </li>
                  )
                })}
              </ul>
            )}
          </fieldset>
        )}
        <label className="flex items-center gap-2 text-sm text-zinc-200">
          <input type="checkbox" className="focus-ring" checked={mfaRequired} onChange={(e) => { setMfaRequired(e.target.checked) }} />
          {t('users.invite.mfaRequired')}
        </label>
        <SelectField
          label={t('users.invite.language')}
          value={locale}
          onChange={(v) => { setLocale(v as Locale) }}
          error={fe.locale}
          options={[{ value: 'en', label: t('preferences.languages.en') }, { value: 'de', label: t('preferences.languages.de') }, { value: 'ca', label: t('preferences.languages.ca') }]}
        />
      </div>
    </Dialog>
  )
}
