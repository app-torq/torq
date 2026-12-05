import { useQuery } from '@tanstack/react-query'
import { api } from '../../lib/api'
import { queryKeys } from '../../lib/queryKeys'
import type { SearchKind, SearchResponse } from '../../lib/types'

export interface UseGarageSearchOptions {
  vehicleId?: number | undefined
  kinds?: SearchKind[] | undefined
  limit?: number | undefined
  enabled?: boolean | undefined
}

/** Searches across vehicles, service logs, repair projects, accessories and specs. */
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
