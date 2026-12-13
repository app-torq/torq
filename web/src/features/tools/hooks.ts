import { useCallback } from 'react'
import { useQuery, useQueryClient, type QueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { api, isApiError } from '../../lib/api'
import { queryKeys } from '../../lib/queryKeys'
import { formatToolSize } from '../../lib/units'
import { useFormat } from '../../lib/useFormat'
import type {
  ToolCompartmentDetail,
  ToolDetail,
  ToolLocationDetail,
  ToolStatus,
  ToolStorage,
  Tool,
  ToolUnitDetail,
} from '../../lib/types'

/** The whole storage tree: locations, their units and compartments. */
export function useToolStorage() {
  return useQuery({
    queryKey: queryKeys.toolStorage,
    queryFn: () => api.get<ToolStorage>('/tool-storage'),
  })
}

export function useToolLocation(id: number) {
  return useQuery({
    queryKey: queryKeys.toolLocation(id),
    queryFn: () => api.get<ToolLocationDetail>(`/tool-locations/${String(id)}`),
  })
}

export function useToolUnit(id: number) {
  return useQuery({
    queryKey: queryKeys.toolUnit(id),
    queryFn: () => api.get<ToolUnitDetail>(`/tool-units/${String(id)}`),
  })
}

export function useToolCompartment(id: number) {
  return useQuery({
    queryKey: queryKeys.toolCompartment(id),
    queryFn: () => api.get<ToolCompartmentDetail>(`/tool-compartments/${String(id)}`),
  })
}

export function useTool(id: number) {
  return useQuery({
    queryKey: queryKeys.tool(id),
    queryFn: () => api.get<ToolDetail>(`/tools/${String(id)}`),
  })
}

/** A tool search: q matches text and sizes; status narrows to one status; stored 'false' lists tools without a place. */
export interface ToolSearch {
  q?: string | undefined
  status?: Exclude<ToolStatus, 'available'> | undefined
  stored?: 'false' | undefined
}

export function useToolSearch(params: ToolSearch, enabled: boolean) {
  return useQuery({
    queryKey: queryKeys.toolList(params),
    queryFn: () => api.get<{ tools: Tool[] }>('/tools', { ...params }).then((r) => r.tools),
    enabled,
  })
}

/** Categories already used, for suggestions. */
export function useToolCategories() {
  return useQuery({
    queryKey: queryKeys.toolCategories,
    queryFn: () => api.get<{ categories: string[] }>('/tool-categories').then((r) => r.categories),
  })
}

/**
 * Refreshes after an inventory write: every inventory query (counts and
 * places run through all levels) and repair projects, which show their
 * tools' names and places.
 */
export function invalidateTools(qc: QueryClient): Promise<unknown> {
  return Promise.all([
    qc.invalidateQueries({ queryKey: queryKeys.tools }),
    qc.invalidateQueries({ queryKey: queryKeys.repairs }),
  ])
}

export function useInvalidateTools(): () => Promise<unknown> {
  const qc = useQueryClient()
  return useCallback(() => invalidateTools(qc), [qc])
}

/** A tool's size as shown in its standard, e.g. "3/8″" or "10 mm". */
export function useToolSize(): (sizeMm: number, standard: string) => string {
  const fmt = useFormat()
  const { t } = useTranslation('common')
  return useCallback(
    (sizeMm: number, standard: string) => formatToolSize(sizeMm, standard, { number: fmt.number, unit: (u) => t(`units.${u}`) }),
    [fmt, t],
  )
}

/** Whether a storage or tool page's record is gone. */
export function isGone(err: unknown): boolean {
  return isApiError(err) && err.status === 404
}
