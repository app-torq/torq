import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Mail, Plus } from 'lucide-react'
import { api } from '../../lib/api'
import { queryKeys } from '../../lib/queryKeys'
import type { User } from '../../lib/types'
import { useRoles } from './RolesPage'
import { VehicleAccessDialog } from './VehicleAccessDialog'
import { InviteUserDialog } from './InviteUserDialog'
import { useFormat } from '../../lib/useFormat'
import { fieldErrors, useErrorText } from '../../lib/errors'
import { useOidcLabel } from '../../lib/oidc'
import { useSession } from '../../app/session'
import { Button } from '../../components/Button'
import { SelectField, TextField } from '../../components/Field'
import { ConfirmDialog, Dialog } from '../../components/Dialog'
import { Badge, ErrorBanner, Loading, Notice, PageHeader, Table } from '../../components/ui'

export function UsersPage() {
  const { t } = useTranslation(['settings', 'common'])
  const { user: me, instance } = useSession()
  const qc = useQueryClient()
  const errorText = useErrorText()
  const users = useQuery({ queryKey: queryKeys.users, queryFn: () => api.get<{ items: User[] }>('/users') })
  const roles = useRoles()
  const allVehicles = new Map((roles.data?.items ?? []).map((r) => [r.id, r.all_vehicles || r.builtin_key === 'admin']))
  const fmt = useFormat()
  const [creating, setCreating] = useState(false)
  const [inviting, setInviting] = useState(false)
  const [revoking, setRevoking] = useState<User | null>(null)
  const [notice, setNotice] = useState('')
  const [assigning, setAssigning] = useState<User | null>(null)
  const [resetting, setResetting] = useState<User | null>(null)
  const [deleting, setDeleting] = useState<User | null>(null)
  const [resettingMfa, setResettingMfa] = useState<User | null>(null)
  const [editingEmail, setEditingEmail] = useState<User | null>(null)
  const [unlinking, setUnlinking] = useState<User | null>(null)
  const oidcLabel = useOidcLabel(instance)
  const [actionError, setActionError] = useState<unknown>(null)

  const invalidate = () => qc.invalidateQueries({ queryKey: queryKeys.users })
  const update = useMutation({
    mutationFn: ({ id, body }: { id: number; body: Record<string, unknown> }) => api.patch(`/users/${id}`, body),
    onSuccess: () => {
      setActionError(null)
      void invalidate()
      void qc.invalidateQueries({ queryKey: queryKeys.roles })
    },
    onError: setActionError,
  })
  const resetMfa = useMutation({
    mutationFn: (id: number) => api.del(`/users/${id}/mfa`),
    onSuccess: () => { setResettingMfa(null); void invalidate() },
  })
  const remove = useMutation({
    mutationFn: (id: number) => api.del(`/users/${id}`),
    onSuccess: () => { setDeleting(null); void invalidate() },
  })
  const resend = useMutation({
    mutationFn: (u: User) => api.post(`/users/${u.id}/invitation`),
    onSuccess: (_, u) => { setActionError(null); setNotice(t('users.invite.resent', { email: u.email })); void invalidate() },
    onError: (err) => { setNotice(''); setActionError(err) },
  })
  const unlink = useMutation({
    mutationFn: (id: number) => api.del(`/users/${id}/oidc`),
    onSuccess: () => { setUnlinking(null); void invalidate() },
  })
  const revoke = useMutation({
    mutationFn: (id: number) => api.del(`/users/${id}/invitation`),
    onSuccess: () => { setRevoking(null); void invalidate() },
  })

  return (
    <div>
      <PageHeader
        title={t('users.title')}
        subtitle={t('users.intro')}
        actions={
          <div className="flex flex-wrap gap-2">
            {instance.invitations && (
              <Button onClick={() => { setInviting(true) }}>
                <Mail size={16} />
                {t('users.invite.action')}
              </Button>
            )}
            <Button variant="primary" onClick={() => { setCreating(true) }}>
              <Plus size={16} />
              {t('users.add')}
            </Button>
          </div>
        }
      />
      {!instance.invitations && !instance.demo_mode && <p className="-mt-2 mb-4 text-sm text-zinc-400">{t('users.invite.unavailable')}</p>}
      {notice && <div className="mb-4"><Notice tone="emerald">{notice}</Notice></div>}
      {actionError !== null && <div className="mb-4"><ErrorBanner message={errorText(actionError)} /></div>}
      {users.isPending && <Loading />}
      {users.isError && <ErrorBanner message={errorText(users.error)} onRetry={() => void users.refetch()} />}
      {users.data && (
        <Table>
          <thead>
            <tr>
              <th>{t('auth:fields.displayName')}</th>
              <th>{t('auth:fields.username')}</th>
              <th>{t('users.email')}</th>
              <th>{t('users.role')}</th>
              <th>{t('users.vehicles')}</th>
              <th>{t('users.mfa')}</th>
              <th>{t('users.status')}</th>
              <th />
            </tr>
          </thead>
          <tbody>
            {users.data.items.map((u) => (
              <tr key={u.id}>
                <td className="text-zinc-100">
                  {u.display_name}
                  {u.id === me.id && <span className="ml-2 text-xs text-zinc-400">({t('users.you')})</span>}
                </td>
                <td className="text-zinc-400">
                  {u.invitation ? '—' : u.username}
                  {u.oidc && (
                    <span className="ml-2" title={t('users.oidc.title', { name: oidcLabel, account: u.oidc.label })}>
                      <Badge tone="sky">{t('users.oidc.badge')}</Badge>
                    </span>
                  )}
                </td>
                <td className="text-sm">
                  <button
                    type="button"
                    className="focus-ring text-left text-sky-300 hover:underline"
                    aria-label={t('users.emailOf', { name: u.display_name })}
                    onClick={() => { setEditingEmail(u) }}
                  >
                    {u.email || t('users.emailNone')}
                  </button>
                  {instance.email_available && u.email && !u.email_confirmed && (
                    <span className="ml-2"><Badge tone="amber">{t('users.emailUnconfirmed')}</Badge></span>
                  )}
                </td>
                <td>
                  <select
                    aria-label={t('users.roleOf', { name: u.display_name })}
                    className="focus-ring rounded border border-zinc-700 bg-zinc-950 px-2 py-1 text-sm"
                    value={u.role_id}
                    onChange={(e) => { update.mutate({ id: u.id, body: { role_id: Number(e.target.value) } }) }}
                  >
                    {(roles.data?.items ?? [{ id: u.role_id, name: u.role_name }]).map((r) => (
                      <option key={r.id} value={r.id}>{r.name}</option>
                    ))}
                  </select>
                </td>
                <td className="text-sm">
                  {allVehicles.get(u.role_id) ?? true ? (
                    <span className="text-zinc-400">{t('users.allVehicles')}</span>
                  ) : (
                    <button type="button" className="focus-ring text-sky-300 hover:underline" onClick={() => { setAssigning(u) }}>
                      {t('users.vehicleCount', { count: u.vehicle_count ?? 0 })}
                    </button>
                  )}
                </td>
                <td>
                  <div className="flex flex-wrap items-center gap-1">
                    {u.mfa_enabled ? <Badge tone="emerald">{t('users.mfaOn')}</Badge> : <Badge>{t('users.mfaOff')}</Badge>}
                    {u.mfa_required && <Badge tone="sky">{t('users.mfaRequired')}</Badge>}
                  </div>
                </td>
                <td>
                  {u.invitation ? (
                    <div className="flex flex-col items-start gap-1">
                      <Badge tone="sky">{t('users.invite.badge')}</Badge>
                      <span className={`text-xs ${u.invitation.expired ? 'text-amber-300' : 'text-zinc-400'}`}>
                        {u.invitation.expired ? t('users.invite.expired') : t('users.invite.expires', { date: fmt.dateTime(u.invitation.expires_at) })}
                      </span>
                    </div>
                  ) : u.disabled ? <Badge tone="red">{t('users.disabled')}</Badge> : <Badge tone="emerald">{t('users.active')}</Badge>}
                </td>
                <td>
                  <div className="flex justify-end gap-1">
                    {u.invitation && (
                      <>
                        <Button size="sm" variant="ghost" disabled={resend.isPending} onClick={() => { resend.mutate(u) }}>
                          {t('users.invite.resend')}
                        </Button>
                        <Button size="sm" variant="ghost" className="text-red-400" onClick={() => { setRevoking(u) }}>
                          {t('users.invite.revoke')}
                        </Button>
                      </>
                    )}
                    {u.id !== me.id && !u.invitation && (
                      <Button size="sm" variant="ghost" onClick={() => { update.mutate({ id: u.id, body: { disabled: !u.disabled } }) }}>
                        {u.disabled ? t('users.enable') : t('users.disable')}
                      </Button>
                    )}
                    <Button size="sm" variant="ghost" onClick={() => { update.mutate({ id: u.id, body: { mfa_required: !u.mfa_required } }) }}>
                      {u.mfa_required ? t('users.mfaNotRequire') : t('users.mfaRequire')}
                    </Button>
                    {u.mfa_enabled && u.id !== me.id && (
                      <Button size="sm" variant="ghost" onClick={() => { setResettingMfa(u) }}>
                        {t('users.mfaReset')}
                      </Button>
                    )}
                    {u.oidc && !instance.demo_mode && (
                      <Button size="sm" variant="ghost" onClick={() => { setUnlinking(u) }}>
                        {t('users.oidc.remove')}
                      </Button>
                    )}
                    {!u.invitation && (
                      <Button size="sm" variant="ghost" onClick={() => { setResetting(u) }}>
                        {t('users.resetPassword')}
                      </Button>
                    )}
                    {u.id !== me.id && !u.invitation && (
                      <Button size="sm" variant="ghost" className="text-red-400" onClick={() => { setDeleting(u) }}>
                        {t('common:actions.delete')}
                      </Button>
                    )}
                  </div>
                </td>
              </tr>
            ))}
          </tbody>
        </Table>
      )}

      {inviting && <InviteUserDialog onClose={() => { setInviting(false) }} onInvited={() => { setInviting(false); setNotice(''); void invalidate() }} />}
      <ConfirmDialog
        open={revoking !== null}
        title={t('users.invite.revokeTitle')}
        body={t('users.invite.revokeBody', { email: revoking?.email ?? '' })}
        confirmLabel={t('users.invite.revoke')}
        danger
        busy={revoke.isPending}
        error={revoke.isError ? errorText(revoke.error) : undefined}
        onConfirm={() => { if (revoking) revoke.mutate(revoking.id) }}
        onClose={() => { setRevoking(null); revoke.reset() }}
      />
      <CreateUserDialog open={creating} onClose={() => { setCreating(false) }} onCreated={() => { setCreating(false); void invalidate() }} />
      <ResetPasswordDialog user={resetting} onClose={() => { setResetting(null) }} />
      {editingEmail && <EmailDialog user={editingEmail} onClose={() => { setEditingEmail(null) }} onSaved={() => { setEditingEmail(null); void invalidate() }} />}
      {assigning && <VehicleAccessDialog user={assigning} onClose={() => { setAssigning(null) }} />}
      <ConfirmDialog
        open={unlinking !== null}
        title={t('users.oidc.remove')}
        body={
          <>
            <p>{t('users.oidc.removeBody', { name: unlinking?.display_name ?? '', provider: oidcLabel, account: unlinking?.oidc?.label ?? '' })}</p>
            {unlinking && !unlinking.has_password && <p className="mt-2 text-amber-300">{t('users.oidc.removeLastMethod')}</p>}
          </>
        }
        confirmLabel={t('users.oidc.remove')}
        danger
        busy={unlink.isPending}
        error={unlink.isError ? errorText(unlink.error) : undefined}
        onConfirm={() => { if (unlinking) unlink.mutate(unlinking.id) }}
        onClose={() => { setUnlinking(null); unlink.reset() }}
      />
      <ConfirmDialog
        open={resettingMfa !== null}
        title={t('users.mfaReset')}
        body={t('users.mfaResetBody', { name: resettingMfa?.display_name ?? '' })}
        confirmLabel={t('users.mfaReset')}
        danger
        busy={resetMfa.isPending}
        error={resetMfa.isError ? errorText(resetMfa.error) : undefined}
        onConfirm={() => { if (resettingMfa) resetMfa.mutate(resettingMfa.id) }}
        onClose={() => { setResettingMfa(null); resetMfa.reset() }}
      />
      <ConfirmDialog
        open={deleting !== null}
        title={t('users.deleteTitle')}
        body={t('users.deleteBody', { name: deleting?.display_name ?? '' })}
        confirmLabel={t('common:actions.delete')}
        danger
        busy={remove.isPending}
        error={remove.isError ? errorText(remove.error) : undefined}
        onConfirm={() => { if (deleting) remove.mutate(deleting.id) }}
        onClose={() => { setDeleting(null); remove.reset() }}
      />
    </div>
  )
}

function CreateUserDialog({ open, onClose, onCreated }: { open: boolean; onClose: () => void; onCreated: () => void }) {
  const { t } = useTranslation(['settings', 'common'])
  const errorText = useErrorText()
  const [username, setUsername] = useState('')
  const [displayName, setDisplayName] = useState('')
  const [password, setPassword] = useState('')
  const [email, setEmail] = useState('')
  const roles = useRoles()
  const member = roles.data?.items.find((r) => r.builtin_key === 'member')
  const [roleId, setRoleId] = useState('')
  const role = roleId || String(member?.id ?? '')
  const create = useMutation({
    mutationFn: () => api.post('/users', { username, display_name: displayName, password, email: email.trim(), ...(role ? { role_id: Number(role) } : {}) }),
    onSuccess: () => {
      setUsername(''); setDisplayName(''); setPassword(''); setRoleId(''); setEmail('')
      onCreated()
    },
  })
  const fe = fieldErrors(create.error)
  return (
    <Dialog
      open={open}
      onClose={() => { create.reset(); onClose() }}
      title={t('users.add')}
      footer={
        <>
          <Button onClick={onClose}>{t('common:actions.cancel')}</Button>
          <Button variant="primary" disabled={create.isPending} onClick={() => { create.mutate() }}>
            {t('common:actions.create')}
          </Button>
        </>
      }
    >
      <div className="space-y-4">
        {create.isError && Object.keys(fe).length === 0 && <ErrorBanner message={errorText(create.error)} />}
        <TextField label={t('auth:fields.username')} value={username} onChange={setUsername} error={fe.username} autoComplete="off" />
        <TextField label={t('auth:fields.displayName')} value={displayName} onChange={setDisplayName} error={fe.display_name} />
        <TextField label={t('auth:fields.password')} type="password" value={password} onChange={setPassword} error={fe.password} hint={t('auth:fields.passwordHint')} autoComplete="new-password" />
        <TextField label={t('users.email')} type="email" value={email} onChange={setEmail} error={fe.email} optional maxLength={254} hint={t('users.emailHint')} autoComplete="off" />
        <SelectField
          label={t('users.role')}
          value={role}
          onChange={setRoleId}
          error={fe.role_id}
          options={(roles.data?.items ?? []).map((r) => ({ value: String(r.id), label: r.name }))}
        />
      </div>
    </Dialog>
  )
}

function ResetPasswordDialog({ user, onClose }: { user: User | null; onClose: () => void }) {
  const { t } = useTranslation(['settings', 'common'])
  const errorText = useErrorText()
  const [password, setPassword] = useState('')
  const reset = useMutation({
    mutationFn: (id: number) => api.post(`/users/${id}/password`, { new_password: password }),
    onSuccess: () => { setPassword('') },
  })
  const fe = fieldErrors(reset.error)
  const close = () => { reset.reset(); setPassword(''); onClose() }
  return (
    <Dialog
      open={user !== null}
      onClose={close}
      title={t('users.resetPassword')}
      footer={
        <>
          <Button onClick={close}>{t('common:actions.close')}</Button>
          <Button variant="primary" disabled={reset.isPending || reset.isSuccess} onClick={() => { if (user) reset.mutate(user.id) }}>
            {t('common:actions.save')}
          </Button>
        </>
      }
    >
      <div className="space-y-4">
        <p className="text-sm text-zinc-400">{t('users.resetPasswordIntro', { name: user?.display_name ?? '' })}</p>
        {reset.isSuccess && <Notice tone="emerald">{t('users.passwordReset')}</Notice>}
        {reset.isError && Object.keys(fe).length === 0 && <ErrorBanner message={errorText(reset.error)} />}
        <TextField label={t('auth:fields.newPassword')} type="password" value={password} onChange={setPassword} error={fe.new_password} hint={t('auth:fields.passwordHint')} autoComplete="new-password" />
      </div>
    </Dialog>
  )
}

/** Sets a user's address for notification mail (#55); the user picks the mails. */
function EmailDialog({ user, onClose, onSaved }: { user: User; onClose: () => void; onSaved: () => void }) {
  const { t } = useTranslation(['settings', 'common'])
  const errorText = useErrorText()
  const [email, setEmail] = useState(user.email)
  const save = useMutation({
    mutationFn: () => api.patch(`/users/${user.id}`, { email: email.trim() }),
    onSuccess: onSaved,
  })
  const fe = fieldErrors(save.error)
  return (
    <Dialog
      open
      onClose={onClose}
      title={t('users.emailOf', { name: user.display_name })}
      footer={
        <>
          <Button onClick={onClose}>{t('common:actions.cancel')}</Button>
          <Button variant="primary" disabled={save.isPending} onClick={() => { save.mutate() }}>
            {t('common:actions.save')}
          </Button>
        </>
      }
    >
      <div className="space-y-4">
        {save.isError && Object.keys(fe).length === 0 && <ErrorBanner message={errorText(save.error)} />}
        <TextField label={t('users.email')} type="email" value={email} onChange={setEmail} error={fe.email} optional maxLength={254} hint={t('users.emailHint')} autoComplete="off" />
      </div>
    </Dialog>
  )
}
