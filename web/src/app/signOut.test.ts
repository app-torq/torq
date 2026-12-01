import { expect, it } from 'vitest'
import { QueryClient, QueryObserver } from '@tanstack/react-query'
import { queryKeys } from '../lib/queryKeys'
import { signedOut } from './signOut'

it('tells the watching auth gate at once and forgets the user data', async () => {
  const qc = new QueryClient()
  qc.setQueryData(queryKeys.me, { user: { username: 'marek' } })
  qc.setQueryData(queryKeys.vehicles, [{ id: 1 }])
  qc.setQueryData(queryKeys.mfa, { totp: true })
  const gate = new QueryObserver(qc, { queryKey: queryKeys.me, queryFn: () => null, staleTime: Infinity })
  const seen: unknown[] = []
  const unsubscribe = gate.subscribe((r) => seen.push(r.data))

  signedOut(qc)
  await new Promise((r) => setTimeout(r, 0))

  expect(gate.getCurrentResult().data).toBeNull()
  expect(seen).toEqual([null])
  expect(qc.getQueryData(queryKeys.vehicles)).toBeUndefined()
  expect(qc.getQueryData(queryKeys.mfa)).toBeUndefined()
  expect(qc.getQueryData(queryKeys.setupStatus)).toEqual({ setup_required: false })
  unsubscribe()
})
