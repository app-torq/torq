import type { QueryClient } from '@tanstack/react-query'
import { queryKeys } from '../lib/queryKeys'

/**
 * Forgets the signed-in user after POST /auth/logout. The auth gate watches
 * the me query, so it is set to null in place: clearing the cache first
 * would detach the gate from it and leave the app on screen until a reload.
 * Everything else cached belonged to the user and goes.
 */
export function signedOut(qc: QueryClient) {
  qc.setQueryData(queryKeys.setupStatus, { setup_required: false })
  qc.setQueryData(queryKeys.me, null)
  const keep = new Set([JSON.stringify(queryKeys.me), JSON.stringify(queryKeys.setupStatus)])
  qc.removeQueries({ predicate: (q) => !keep.has(JSON.stringify(q.queryKey)) })
  qc.getMutationCache().clear()
}
