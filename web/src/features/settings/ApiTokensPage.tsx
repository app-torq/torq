import { useEffect, useMemo, useRef, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Check, Copy, Plus } from 'lucide-react'
import { api, isApiError } from '../../lib/api'
import { queryKeys } from '../../lib/queryKeys'
import { fieldErrors, useErrorText } from '../../lib/errors'
import { useFormat } from '../../lib/useFormat'
import { vehicleName, type APIToken, type APITokenScope, type CreateAPITokenInput, type CreatedAPIToken, type ListResponse, type Vehicle } from '../../lib/types'
import { useSession } from '../../app/session'
import { Button } from '../../components/Button'
import { ConfirmDialog, Dialog } from '../../components/Dialog'
import { Checkbox, Field, SelectField, TextField, inputClass } from '../../components/Field'
import { Badge, EmptyState, ErrorBanner, Loading, Notice, PageHeader, Table } from '../../components/ui'

const SCOPES: readonly APITokenScope[] = ['readings:write', 'reminders:read', 'vehicles:read']

type ExpiryPreset = 'never' | '30d' | '90d' | '365d' | 'custom'

const EXPIRY_DAYS: Record<'30d' | '90d' | '365d', number> = {
  '30d': 30,
  '90d': 90,
  '365d': 365,
}

function scopeKey(sc: APITokenScope): string {
  return sc.replace(':', '_')
}

function tomorrowDateInput(): string {
  const d = new Date(Date.now() + 86400_000)
  const yyyy = String(d.getFullYear())
  const mm = String(d.getMonth() + 1).padStart(2, '0')
  const dd = String(d.getDate()).padStart(2, '0')
  return `${yyyy}-${mm}-${dd}`
}

/**
 * Settings → API tokens: lets the signed-in user issue, inspect once, and
 * revoke scoped automation tokens (#105). Unavailable in the demo.
 */
export function ApiTokensPage() {
  const { t } = useTranslation(['settings', 'common'])
  const { instance } = useSession()
  const qc = useQueryClient()
  const errorText = useErrorText()
  const fmt = useFormat()

  const tokens = useQuery({
    queryKey: queryKeys.apiTokens,
    queryFn: () => api.get<ListResponse<APIToken>>('/me/api-tokens'),
    enabled: !instance.demo_mode,
  })
  const locked = instance.demo_mode || isApiError(tokens.error, 'demo.accounts_locked')
  const hasVehicleScoped = (tokens.data?.items ?? []).some((tok) => !tok.all_vehicles && tok.vehicle_ids.length > 0)
  const vehicles = useQuery({
    queryKey: queryKeys.vehicleList('all'),
    queryFn: () => api.get<ListResponse<Vehicle>>('/vehicles', { archived: 'all' }),
    enabled: !locked && hasVehicleScoped,
  })
  const vehicleMap = useMemo(
    () => new Map((vehicles.data?.items ?? []).map((v) => [v.id, vehicleName(v)])),
    [vehicles.data],
  )

  const [creating, setCreating] = useState(false)
  const [created, setCreated] = useState<CreatedAPIToken | null>(null)
  const [revoking, setRevoking] = useState<APIToken | null>(null)

  const revoke = useMutation({
    mutationFn: (tok: APIToken) => api.del(`/me/api-tokens/${tok.id}`),
    onSuccess: (_, tok) => {
      setRevoking(null)
      if (created?.api_token.id === tok.id) setCreated(null)
      void qc.invalidateQueries({ queryKey: queryKeys.apiTokens })
    },
  })

  const formatVehicleScope = (tok: APIToken): string => {
    if (tok.all_vehicles) return t('apiTokens.allVehicles')
    if (tok.vehicle_ids.length === 0) return t('apiTokens.noVehicles')
    return tok.vehicle_ids.map((id) => vehicleMap.get(id) ?? `#${id}`).join(', ')
  }

  return (
    <div>
      <PageHeader
        title={t('apiTokens.title')}
        subtitle={t('apiTokens.intro')}
        actions={!locked && (
          <Button variant="primary" onClick={() => { setCreating(true) }}>
            <Plus size={16} />
            {t('apiTokens.create')}
          </Button>
        )}
      />
      {locked && <Notice>{t('apiTokens.demo')}</Notice>}
      {!locked && created && <TokenSecretBanner created={created} onDone={() => { setCreated(null) }} />}
      {!locked && tokens.isPending && <Loading />}
      {!locked && tokens.isError && <ErrorBanner message={errorText(tokens.error)} onRetry={() => void tokens.refetch()} />}
      {!locked && tokens.data && tokens.data.items.length === 0 && <EmptyState title={t('apiTokens.empty')} />}
      {!locked && tokens.data && tokens.data.items.length > 0 && (
        <Table>
          <thead>
            <tr>
              <th>{t('apiTokens.columns.name')}</th>
              <th>{t('apiTokens.columns.scopes')}</th>
              <th>{t('apiTokens.columns.vehicles')}</th>
              <th>{t('apiTokens.columns.lastUsed')}</th>
              <th>{t('apiTokens.columns.expires')}</th>
              <th />
            </tr>
          </thead>
          <tbody>
            {tokens.data.items.map((tok) => {
              const expired = tok.expires_at !== null && new Date(tok.expires_at) <= new Date()
              return (
                <tr key={tok.id}>
                  <td>
                    <div className="font-medium text-zinc-100">{tok.name}</div>
                    <code className="font-mono text-xs text-zinc-400">{`${tok.prefix}…`}</code>
                  </td>
                  <td>
                    <div className="flex flex-wrap gap-1">
                      {tok.scopes.map((sc) => (
                        <Badge key={sc}>{t(`apiTokens.scopes.${scopeKey(sc)}`, { defaultValue: sc })}</Badge>
                      ))}
                    </div>
                  </td>
                  <td className="text-zinc-300">{formatVehicleScope(tok)}</td>
                  <td className="text-zinc-400">
                    {tok.last_used_at ? (
                      <div>
                        <div>{fmt.dateTime(tok.last_used_at)}</div>
                        {tok.last_used_ip && <div className="font-mono text-xs text-zinc-500">{tok.last_used_ip}</div>}
                      </div>
                    ) : (
                      t('apiTokens.neverUsed')
                    )}
                  </td>
                  <td className="text-zinc-400">
                    {tok.expires_at === null ? (
                      t('apiTokens.neverExpires')
                    ) : (
                      <div className="flex flex-wrap items-center gap-2">
                        <span>{fmt.date(tok.expires_at)}</span>
                        {expired && <Badge tone="red">{t('apiTokens.expired')}</Badge>}
                      </div>
                    )}
                  </td>
                  <td>
                    <div className="flex justify-end">
                      <Button size="sm" variant="ghost" className="text-red-400" onClick={() => { setRevoking(tok) }}>
                        {t('apiTokens.revoke')}
                      </Button>
                    </div>
                  </td>
                </tr>
              )
            })}
          </tbody>
        </Table>
      )}

      {creating && (
        <CreateTokenDialog
          onClose={() => { setCreating(false) }}
          onCreated={(res) => {
            setCreating(false)
            setCreated(res)
            void qc.invalidateQueries({ queryKey: queryKeys.apiTokens })
          }}
        />
      )}

      <ConfirmDialog
        open={revoking !== null}
        title={t('apiTokens.revokeTitle')}
        body={t('apiTokens.revokeBody', { name: revoking?.name ?? '' })}
        confirmLabel={t('apiTokens.revoke')}
        danger
        busy={revoke.isPending}
        error={revoke.isError ? errorText(revoke.error) : undefined}
        onConfirm={() => { if (revoking) revoke.mutate(revoking) }}
        onClose={() => { setRevoking(null); revoke.reset() }}
      />
    </div>
  )
}

function TokenSecretBanner({ created, onDone }: { created: CreatedAPIToken; onDone: () => void }) {
  const { t } = useTranslation('settings')
  const [copied, setCopied] = useState(false)
  const timerRef = useRef<ReturnType<typeof setTimeout> | null>(null)

  useEffect(() => () => {
    if (timerRef.current !== null) clearTimeout(timerRef.current)
  }, [])

  const copy = async () => {
    try {
      await navigator.clipboard.writeText(created.token)
      setCopied(true)
      if (timerRef.current !== null) clearTimeout(timerRef.current)
      timerRef.current = setTimeout(() => { setCopied(false) }, 2000)
    } catch {
      // Clipboard unavailable (e.g. plain HTTP): token remains selectable on screen.
    }
  }

  return (
    <section aria-labelledby="new-api-token" className="mb-6 space-y-3 rounded-lg border border-amber-500/40 bg-amber-500/5 p-4">
      <h2 id="new-api-token" className="text-base font-semibold text-zinc-100">
        {t('apiTokens.secretTitle', { name: created.api_token.name })}
      </h2>
      <p className="text-sm text-amber-200">{t('apiTokens.secretOnce')}</p>
      <code className="block select-all break-all rounded-md border border-zinc-800 bg-zinc-950 px-3 py-2 font-mono text-sm text-zinc-100">
        {created.token}
      </code>
      <div className="flex flex-wrap gap-2">
        <Button size="sm" onClick={() => { void copy() }}>
          {copied ? <Check size={15} /> : <Copy size={15} />}
          {copied ? t('apiTokens.copied') : t('apiTokens.copy')}
        </Button>
        <Button size="sm" variant="primary" onClick={onDone}>
          {t('apiTokens.done')}
        </Button>
      </div>
    </section>
  )
}

function CreateTokenDialog({ onClose, onCreated }: { onClose: () => void; onCreated: (res: CreatedAPIToken) => void }) {
  const { t } = useTranslation(['settings', 'common', 'errors'])
  const errorText = useErrorText()

  const [name, setName] = useState('')
  const [scopes, setScopes] = useState<APITokenScope[]>([])
  const [allVehicles, setAllVehicles] = useState(true)
  const [vehicleIds, setVehicleIds] = useState<number[]>([])
  const [expiryPreset, setExpiryPreset] = useState<ExpiryPreset>('never')
  const [customDate, setCustomDate] = useState('')
  const [customDateError, setCustomDateError] = useState<string | undefined>(undefined)

  const vehicles = useQuery({
    queryKey: queryKeys.vehicleList('all'),
    queryFn: () => api.get<ListResponse<Vehicle>>('/vehicles', { archived: 'all' }),
    enabled: !allVehicles,
  })

  const create = useMutation({
    mutationFn: (body: CreateAPITokenInput) => api.post<CreatedAPIToken>('/me/api-tokens', body),
    onSuccess: onCreated,
  })

  const fe = fieldErrors(create.error)
  const errMsg = (code: string | undefined) => (code ? t(code, { ns: 'errors', defaultValue: code }) : undefined)

  const toggleScope = (sc: APITokenScope, on: boolean) => {
    setScopes((prev) => (on ? (prev.includes(sc) ? prev : [...prev, sc]) : prev.filter((x) => x !== sc)))
  }

  const toggleVehicle = (id: number, on: boolean) => {
    setVehicleIds((prev) => (on ? (prev.includes(id) ? prev : [...prev, id]) : prev.filter((x) => x !== id)))
  }

  const submit = () => {
    if (expiryPreset === 'custom' && !customDate) {
      setCustomDateError('validation.required')
      return
    }
    setCustomDateError(undefined)
    let expiresAt: string | undefined
    if (expiryPreset === 'custom') {
      expiresAt = `${customDate}T23:59:59Z`
    } else if (expiryPreset !== 'never') {
      expiresAt = new Date(Date.now() + EXPIRY_DAYS[expiryPreset] * 86400_000).toISOString()
    }
    create.mutate({
      name: name.trim(),
      scopes,
      all_vehicles: allVehicles,
      vehicle_ids: allVehicles ? [] : vehicleIds,
      ...(expiresAt ? { expires_at: expiresAt } : {}),
    })
  }

  return (
    <Dialog
      open
      wide
      onClose={onClose}
      title={t('apiTokens.create')}
      footer={
        <>
          <Button onClick={onClose}>{t('common:actions.cancel')}</Button>
          <Button variant="primary" disabled={create.isPending} onClick={submit}>
            {t('common:actions.create')}
          </Button>
        </>
      }
    >
      <div className="space-y-4">
        {create.isError && Object.keys(fe).length === 0 && <ErrorBanner message={errorText(create.error)} />}

        <TextField
          label={t('apiTokens.fields.name')}
          value={name}
          onChange={setName}
          error={fe.name}
          placeholder={t('apiTokens.fields.namePlaceholder')}
          maxLength={64}
          autoFocus
          required
        />

        <fieldset className="space-y-2">
          <legend className="mb-1 text-sm font-medium text-zinc-300">{t('apiTokens.fields.scopes')}</legend>
          {fe.scopes && <p className="text-xs text-red-400">{errMsg(fe.scopes)}</p>}
          {SCOPES.map((sc) => (
            <div key={sc}>
              <Checkbox
                label={
                  <span>
                    {t(`apiTokens.scopes.${scopeKey(sc)}`)}
                    <code className="ml-2 font-mono text-xs text-zinc-400">{sc}</code>
                  </span>
                }
                checked={scopes.includes(sc)}
                onChange={(on) => { toggleScope(sc, on) }}
              />
              <p className="ml-6 text-xs text-zinc-400">{t(`apiTokens.scopeDesc.${scopeKey(sc)}`)}</p>
            </div>
          ))}
        </fieldset>

        <fieldset className="space-y-2">
          <legend className="mb-1 text-sm font-medium text-zinc-300">{t('apiTokens.fields.vehicles')}</legend>
          <div className="flex flex-wrap gap-4">
            <label className="inline-flex cursor-pointer items-center gap-2 text-sm text-zinc-200">
              <input
                type="radio"
                name="api-token-vehicles"
                className="focus-ring h-4 w-4 accent-sky-500"
                checked={allVehicles}
                onChange={() => { setAllVehicles(true) }}
              />
              {t('apiTokens.fields.allVehicles')}
            </label>
            <label className="inline-flex cursor-pointer items-center gap-2 text-sm text-zinc-200">
              <input
                type="radio"
                name="api-token-vehicles"
                className="focus-ring h-4 w-4 accent-sky-500"
                checked={!allVehicles}
                onChange={() => { setAllVehicles(false) }}
              />
              {t('apiTokens.fields.selectedVehicles')}
            </label>
          </div>
          {fe.vehicle_ids && <p className="text-xs text-red-400">{errMsg(fe.vehicle_ids)}</p>}
          {!allVehicles && (
            <div className="pt-1">
              {vehicles.isPending && <Loading />}
              {vehicles.isError && <ErrorBanner message={errorText(vehicles.error)} />}
              {vehicles.data?.items.length === 0 && (
                <p className="text-sm text-zinc-400">{t('apiTokens.noVehiclesAvailable')}</p>
              )}
              {vehicles.data && vehicles.data.items.length > 0 && (
                <ul className="max-h-[30dvh] divide-y divide-zinc-800 overflow-y-auto rounded-md border border-zinc-800">
                  {vehicles.data.items.map((v) => (
                    <li key={v.id} className="flex flex-wrap items-center justify-between gap-2 px-3 py-2">
                      <Checkbox
                        label={vehicleName(v)}
                        checked={vehicleIds.includes(v.id)}
                        onChange={(on) => { toggleVehicle(v.id, on) }}
                      />
                      {v.archived && <Badge tone="amber">{t('apiTokens.archived')}</Badge>}
                    </li>
                  ))}
                </ul>
              )}
            </div>
          )}
        </fieldset>

        <SelectField
          label={t('apiTokens.fields.expires')}
          value={expiryPreset}
          onChange={(v) => {
            setExpiryPreset(v as ExpiryPreset)
            setCustomDateError(undefined)
          }}
          error={expiryPreset !== 'custom' ? fe.expires_at : undefined}
          options={[
            { value: 'never', label: t('apiTokens.expiry.never') },
            { value: '30d', label: t('apiTokens.expiry.30d') },
            { value: '90d', label: t('apiTokens.expiry.90d') },
            { value: '365d', label: t('apiTokens.expiry.365d') },
            { value: 'custom', label: t('apiTokens.expiry.custom') },
          ]}
        />

        {expiryPreset === 'custom' && (
          <Field label={t('apiTokens.fields.customDate')} error={customDateError ?? fe.expires_at}>
            {(a) => (
              <input
                {...a}
                type="date"
                min={tomorrowDateInput()}
                value={customDate}
                onChange={(e) => {
                  setCustomDate(e.target.value)
                  setCustomDateError(undefined)
                }}
                className={inputClass}
              />
            )}
          </Field>
        )}
      </div>
    </Dialog>
  )
}
