import { useQuery } from '@tanstack/react-query'
import { api } from '../../lib/api'
import { queryKeys } from '../../lib/queryKeys'
import { userCan } from '../../lib/permissions'
import type { SearchKind, SearchResponse, User } from '../../lib/types'

/** The kinds the server searches when a request names none; library hits must be asked for. */
export const DEFAULT_SEARCH_KINDS: readonly SearchKind[] = ['vehicle', 'service', 'project', 'accessory', 'spec']

/**
 * The kinds to request when the user picked none: the server's default plus
 * library for users who may see the library, undefined (the server's default) otherwise.
 */
export function unfilteredSearchKinds(user: Pick<User, 'role' | 'permissions'>): SearchKind[] | undefined {
  return userCan(user, 'library.view') ? [...DEFAULT_SEARCH_KINDS, 'library'] : undefined
}

export interface UseGarageSearchOptions {
  vehicleId?: number | undefined
  kinds?: SearchKind[] | undefined
  limit?: number | undefined
  enabled?: boolean | undefined
}

/** Searches across vehicles, service logs, repair projects, accessories, specs and (when asked) the library. */
export function useGarageSearch(q: string, opts?: UseGarageSearchOptions) {
  const trimmed = q.trim()
  const kindsParam = opts?.kinds && opts.kinds.length > 0 ? opts.kinds.join(',') : undefined
  const enabled = (opts?.enabled ?? true) && trimmed.length >= 2

  return useQuery({
    queryKey: queryKeys.search({
      q: trimmed,
      vehicle_id: opts?.vehicleId,
      kinds: kindsParam,
      limit: opts?.limit,
    }),
    queryFn: () =>
      api.get<SearchResponse>('/search', {
        q: trimmed,
        vehicle_id: opts?.vehicleId,
        kinds: kindsParam,
        limit: opts?.limit,
      }),
    enabled,
    placeholderData: (prev) => (enabled ? prev : undefined),
  })
}
