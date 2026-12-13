import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { api } from '../../lib/api'
import { queryKeys } from '../../lib/queryKeys'
import type { LibraryBookmark, LibraryDocument, LibraryPage, LibrarySearchResponse, LibraryStatus, WebdavCredentials, WebdavListing } from '../../lib/types'

/** Statuses during which the server is still working on a document. */
export const busyStatuses: readonly LibraryStatus[] = ['queued', 'indexing', 'ocr']

export function isBusy(doc: Pick<LibraryDocument, 'status'>): boolean {
  return busyStatuses.includes(doc.status)
}

/** How often lists and documents refresh while indexing runs. */
const pollMs = 3000

/**
 * The list filter: 'all', 'general' or a vehicle ID as a string, the same
 * value the filter select and the URL use.
 */
export type LibraryFilter = string

export function useLibraryDocuments(filter: LibraryFilter) {
  const query: Record<string, string | number | boolean> =
    filter === 'general' ? { general: true } : filter === 'all' ? {} : { vehicle_id: Number(filter) }
  return useQuery({
    queryKey: queryKeys.libraryDocuments(filter),
    queryFn: () => api.get<{ items: LibraryDocument[] }>('/library/documents', query),
    refetchInterval: (q) => (q.state.data?.items.some(isBusy) ? pollMs : false),
  })
}

export function useLibraryDocument(id: number) {
  return useQuery({
    queryKey: queryKeys.libraryDocument(id),
    queryFn: () => api.get<{ document: LibraryDocument }>(`/library/documents/${String(id)}`).then((r) => r.document),
    refetchInterval: (q) => (q.state.data && isBusy(q.state.data) ? pollMs : false),
  })
}

export function useLibraryPages(id: number, status: LibraryStatus | undefined) {
  return useQuery({
    // Refetched when indexing finishes, since the status is part of the key.
    queryKey: [...queryKeys.libraryPages(id), status],
    queryFn: () => api.get<{ items: LibraryPage[] }>(`/library/documents/${String(id)}/pages`).then((r) => r.items),
    enabled: status !== undefined,
  })
}

/**
 * Searches page text and captions. documentIds limits the search to those
 * documents (empty: all); generalOnly to documents without a vehicle.
 */
export function useLibrarySearch(q: string, vehicleId: number | undefined, documentIds: readonly number[] = [], generalOnly = false) {
  const params = {
    q,
    vehicle_id: vehicleId,
    document_id: documentIds.length > 0 ? documentIds : undefined,
    general: generalOnly ? true : undefined,
  }
  return useQuery({
    queryKey: queryKeys.librarySearch(params),
    queryFn: () => api.get<LibrarySearchResponse>('/library/search', params),
    enabled: q.length >= 2,
  })
}

export function useLibraryBookmarks(id: number) {
  return useQuery({
    queryKey: queryKeys.libraryBookmarks(id),
    queryFn: () => api.get<{ items: LibraryBookmark[] }>(`/library/documents/${String(id)}/bookmarks`).then((r) => r.items),
  })
}

/**
 * Refreshes what a caption or bookmark change touches: the document
 * (bookmark_count), its pages and bookmarks, and both searches.
 */
function useRefreshLibraryNotes() {
  const qc = useQueryClient()
  return () => Promise.all([
    qc.invalidateQueries({ queryKey: queryKeys.library }),
    qc.invalidateQueries({ queryKey: queryKeys.searchAll }),
  ])
}

/** Sets a page's caption; an empty caption clears it. */
export function useSaveCaption(documentId: number) {
  const qc = useQueryClient()
  const refresh = useRefreshLibraryNotes()
  return useMutation({
    mutationFn: ({ page, caption }: { page: number; caption: string }) =>
      api.put<{ page: LibraryPage }>(`/library/documents/${String(documentId)}/pages/${String(page)}/caption`, { caption }).then((r) => r.page),
    onSuccess: (saved) => {
      qc.setQueriesData<LibraryPage[]>({ queryKey: queryKeys.libraryPages(documentId) }, (old) =>
        old?.map((p) => (p.page === saved.page ? saved : p)))
      return refresh()
    },
  })
}

export function useAddBookmark(documentId: number) {
  const refresh = useRefreshLibraryNotes()
  return useMutation({
    mutationFn: (input: { page: number; label: string }) =>
      api.post<{ bookmark: LibraryBookmark }>(`/library/documents/${String(documentId)}/bookmarks`, input).then((r) => r.bookmark),
    onSuccess: refresh,
  })
}

export function useUpdateBookmark() {
  const refresh = useRefreshLibraryNotes()
  return useMutation({
    mutationFn: ({ id, label }: { id: number; label: string }) =>
      api.patch<{ bookmark: LibraryBookmark }>(`/library/bookmarks/${String(id)}`, { label }).then((r) => r.bookmark),
    onSuccess: refresh,
  })
}

/** Deletes bookmarks; several at once when a page has more than one. */
export function useDeleteBookmarks() {
  const refresh = useRefreshLibraryNotes()
  return useMutation({
    mutationFn: (ids: number[]) => Promise.all(ids.map((id) => api.del(`/library/bookmarks/${String(id)}`))),
    onSuccess: refresh,
  })
}

/** Starts indexing a document again (failed documents, or OCR that became available). */
export function useReindex() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (id: number) => api.post<{ document: LibraryDocument }>(`/library/documents/${String(id)}/reindex`),
    onSuccess: () => qc.invalidateQueries({ queryKey: queryKeys.library }),
  })
}

/** The caller's WebDAV credentials (configured or not); only asked while instance.webdav is set. */
export function useWebdavCredentials(enabled = true) {
  return useQuery({
    queryKey: queryKeys.webdavCredentials,
    queryFn: () => api.get<WebdavCredentials>('/me/webdav'),
    enabled,
  })
}

/** One folder on the WebDAV server; path '' is the account's root. */
export function useWebdavFiles(path: string, enabled: boolean) {
  return useQuery({
    queryKey: queryKeys.webdavFiles(path),
    queryFn: () => api.get<WebdavListing>('/library/webdav/files', path ? { path } : undefined),
    enabled,
  })
}

/** Imports one PDF from the WebDAV server; vehicleId null makes a general document. */
export function importWebdavFile(path: string, vehicleId: number | null) {
  return api.post<{ document: LibraryDocument }>('/library/webdav/import', { path, vehicle_id: vehicleId })
}
