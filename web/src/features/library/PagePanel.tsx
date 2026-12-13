import { useId, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Bookmark, BookmarkMinus, BookmarkPlus, ChevronRight, Pencil, Trash2 } from 'lucide-react'
import { Button, IconButton } from '../../components/Button'
import { inputClass } from '../../components/Field'
import { ErrorBanner } from '../../components/ui'
import { useErrorText } from '../../lib/errors'
import type { LibraryBookmark, LibraryDocument, LibraryPage } from '../../lib/types'
import { useAddBookmark, useDeleteBookmarks, useSaveCaption, useUpdateBookmark } from './hooks'

/** Longest caption and bookmark label the server accepts. */
export const maxCaption = 500
export const maxBookmarkLabel = 200

interface PagePanelProps {
  doc: LibraryDocument
  page: number
  /** The current page from the pages query; undefined before indexing. */
  pageInfo: LibraryPage | undefined
  bookmarks: LibraryBookmark[]
  bookmarksError: string | null
  /** Whether the user may change captions and bookmarks (can_edit, not the demo). */
  canWrite: boolean
  onJump: (page: number) => void
}

/** The current page's caption and the document's bookmarks. */
export function PagePanel({ doc, page, pageInfo, bookmarks, bookmarksError, canWrite, onJump }: PagePanelProps) {
  const { t } = useTranslation('library')
  return (
    <aside aria-label={t('panel.label')}>
      <details className="group rounded-lg border border-zinc-800 bg-zinc-900">
        <summary className="focus-ring flex cursor-pointer list-none items-center justify-between gap-2 rounded-lg px-3 py-2 text-sm font-medium text-zinc-200 hover:bg-zinc-800 [&::-webkit-details-marker]:hidden">
          {t('panel.label')}
          <ChevronRight size={16} aria-hidden className="shrink-0 text-zinc-400 group-open:rotate-90" />
        </summary>
        <div className="grid divide-y divide-zinc-800 border-t border-zinc-800 lg:grid-cols-2 lg:divide-x lg:divide-y-0">
          <CaptionSection
            key={`${String(page)}:${pageInfo?.caption ?? ''}`}
            documentId={doc.id}
            page={page}
            pageInfo={pageInfo}
            canWrite={canWrite}
          />
          <BookmarkSection
            documentId={doc.id}
            page={page}
            bookmarks={bookmarks}
            error={bookmarksError}
            canWrite={canWrite}
            onJump={onJump}
          />
        </div>
      </details>
    </aside>
  )
}

const sectionClass = 'min-w-0 space-y-2 p-3'

function CaptionSection({ documentId, page, pageInfo, canWrite }: { documentId: number; page: number; pageInfo: LibraryPage | undefined; canWrite: boolean }) {
  const { t } = useTranslation(['library', 'common'])
  const errorText = useErrorText()
  const saved = pageInfo?.caption ?? ''
  const [draft, setDraft] = useState(saved)
  const save = useSaveCaption(documentId)
  const hintId = useId()
  const countId = useId()

  return (
    <section className={sectionClass}>
      <div className="text-sm">
        <h2 className="inline font-semibold text-zinc-100">{t('caption.title', { page })}</h2>
        {canWrite && pageInfo && (
          <span id={hintId} className="text-xs text-zinc-400"> ({t('caption.hint')})</span>
        )}
      </div>
      {!canWrite && <p className="whitespace-pre-line text-sm text-zinc-300 [overflow-wrap:anywhere]">{saved || <span className="text-zinc-400">{t('caption.none')}</span>}</p>}
      {canWrite && !pageInfo && <p className="text-sm text-zinc-400">{t('caption.notIndexed')}</p>}
      {canWrite && pageInfo && (
        <form
          className="space-y-2"
          onSubmit={(e) => {
            e.preventDefault()
            save.mutate({ page, caption: draft.trim() })
          }}
        >
          <div className="rounded-md border border-zinc-700 bg-zinc-950 has-focus-visible:outline-2 has-focus-visible:outline-offset-2 has-focus-visible:outline-sky-400">
            <textarea
              aria-label={t('caption.label', { page })}
              aria-describedby={`${hintId} ${countId}`}
              rows={1}
              maxLength={maxCaption}
              value={draft}
              placeholder={t('caption.placeholder')}
              onChange={(e) => { setDraft(e.target.value) }}
              className="block min-h-8 w-full resize-y bg-transparent px-3 py-1.5 text-sm text-zinc-100 outline-none placeholder:text-zinc-400"
            />
            <div id={countId} className="px-3 pb-1 text-right text-xs tabular-nums text-zinc-400">
              {t('caption.count', { count: draft.length, max: maxCaption })}
            </div>
          </div>
          <div className="flex gap-2">
            {saved !== '' && (
              <Button size="sm" variant="ghost" disabled={save.isPending} onClick={() => { save.mutate({ page, caption: '' }) }}>
                {t('common:actions.clear')}
              </Button>
            )}
            <Button size="sm" type="submit" variant="primary" disabled={save.isPending || draft.trim() === saved}>
              {t('common:actions.save')}
            </Button>
          </div>
        </form>
      )}
      {save.isError && <ErrorBanner message={errorText(save.error)} />}
    </section>
  )
}

interface BookmarkSectionProps {
  documentId: number
  page: number
  bookmarks: LibraryBookmark[]
  error: string | null
  canWrite: boolean
  onJump: (page: number) => void
}

function BookmarkSection({ documentId, page, bookmarks, error, canWrite, onJump }: BookmarkSectionProps) {
  const { t } = useTranslation(['library', 'common'])
  const errorText = useErrorText()
  const add = useAddBookmark(documentId)
  const update = useUpdateBookmark()
  const remove = useDeleteBookmarks()
  const [adding, setAdding] = useState<{ page: number; label: string } | null>(null)
  const [editing, setEditing] = useState<{ id: number; label: string } | null>(null)

  const onPage = bookmarks.filter((b) => b.page === page)
  const addingHere = adding !== null && adding.page === page
  const mutationError = [add.error, update.error, remove.error].find((e) => e !== null)

  return (
    <section className={sectionClass}>
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h2 className="text-sm font-semibold text-zinc-100">{t('bookmarks.title')}</h2>
        {canWrite && (onPage.length > 0 ? (
          <Button size="sm" disabled={remove.isPending} onClick={() => { remove.mutate(onPage.map((b) => b.id)) }}>
            <BookmarkMinus size={14} aria-hidden />
            {t('bookmarks.remove')}
          </Button>
        ) : !addingHere && (
          <Button size="sm" onClick={() => { add.reset(); setAdding({ page, label: '' }) }}>
            <BookmarkPlus size={14} aria-hidden />
            {t('bookmarks.add')}
          </Button>
        ))}
      </div>

      {canWrite && addingHere && (
        <form
          className="flex flex-wrap gap-2"
          onSubmit={(e) => {
            e.preventDefault()
            add.mutate({ page, label: adding.label.trim() }, { onSuccess: () => { setAdding(null) } })
          }}
        >
          <input
            aria-label={t('bookmarks.label')}
            placeholder={t('bookmarks.labelPlaceholder')}
            maxLength={maxBookmarkLabel}
            autoFocus
            value={adding.label}
            onChange={(e) => { setAdding({ page, label: e.target.value }) }}
            className={`${inputClass} min-w-0 flex-1`}
          />
          <Button size="sm" type="submit" variant="primary" disabled={add.isPending}>{t('bookmarks.save')}</Button>
          <Button size="sm" variant="ghost" onClick={() => { setAdding(null) }}>{t('common:actions.cancel')}</Button>
        </form>
      )}

      {error && <ErrorBanner message={error} />}
      {mutationError && <ErrorBanner message={errorText(mutationError)} />}

      {bookmarks.length === 0 && !error && <p className="text-sm text-zinc-400">{t('bookmarks.empty')}</p>}
      {bookmarks.length > 0 && (
        <ul className="max-h-32 divide-y divide-zinc-800 overflow-y-auto" aria-label={t('bookmarks.title')}>
          {bookmarks.map((b) => (
            <li key={b.id} className="flex items-center gap-1 py-1" data-testid="library-bookmark">
              {editing?.id === b.id ? (
                <form
                  className="flex min-w-0 flex-1 flex-wrap gap-2"
                  onSubmit={(e) => {
                    e.preventDefault()
                    update.mutate({ id: b.id, label: editing.label.trim() }, { onSuccess: () => { setEditing(null) } })
                  }}
                >
                  <input
                    aria-label={t('bookmarks.labelFor', { page: b.page })}
                    maxLength={maxBookmarkLabel}
                    autoFocus
                    value={editing.label}
                    onChange={(e) => { setEditing({ id: b.id, label: e.target.value }) }}
                    className={`${inputClass} min-w-0 flex-1`}
                  />
                  <Button size="sm" type="submit" variant="primary" disabled={update.isPending}>{t('common:actions.save')}</Button>
                  <Button size="sm" variant="ghost" onClick={() => { setEditing(null) }}>{t('common:actions.cancel')}</Button>
                </form>
              ) : (
                <>
                  <button
                    type="button"
                    onClick={() => { onJump(b.page) }}
                    aria-current={b.page === page ? 'page' : undefined}
                    className={`focus-ring flex min-w-0 flex-1 items-center gap-2 rounded px-2 py-1 text-left text-sm ${b.page === page ? 'text-sky-200' : 'text-zinc-300 hover:bg-zinc-800'}`}
                  >
                    <Bookmark size={14} className="shrink-0 text-sky-400" aria-hidden />
                    <span className="shrink-0 tabular-nums">{t('viewer.pageLabel', { page: b.page })}</span>
                    {b.label && <span className="truncate text-zinc-400">{b.label}</span>}
                  </button>
                  {canWrite && (
                    <>
                      <IconButton
                        aria-label={t('bookmarks.edit', { page: b.page })}
                        title={t('bookmarks.edit', { page: b.page })}
                        onClick={() => { update.reset(); setEditing({ id: b.id, label: b.label }) }}
                      >
                        <Pencil size={14} />
                      </IconButton>
                      <IconButton
                        aria-label={t('bookmarks.delete', { page: b.page })}
                        title={t('bookmarks.delete', { page: b.page })}
                        disabled={remove.isPending}
                        onClick={() => { remove.mutate([b.id]) }}
                      >
                        <Trash2 size={14} />
                      </IconButton>
                    </>
                  )}
                </>
              )}
            </li>
          ))}
        </ul>
      )}
    </section>
  )
}
