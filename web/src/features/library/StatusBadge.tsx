import { useTranslation } from 'react-i18next'
import { Loader2 } from 'lucide-react'
import { Badge, type Tone } from '../../components/ui'
import type { LibraryDocument, LibraryStatus } from '../../lib/types'
import { isBusy } from './hooks'

const tone: Record<LibraryStatus, Tone> = {
  queued: 'zinc',
  indexing: 'sky',
  ocr: 'sky',
  ready: 'emerald',
  failed: 'red',
}

/** The indexing state of a document; a failed one names the reason. */
export function StatusBadge({ doc }: { doc: Pick<LibraryDocument, 'status' | 'failure'> }) {
  const { t } = useTranslation(['library', 'errors'])
  return (
    <span className="inline-flex flex-wrap items-center gap-2">
      <Badge tone={tone[doc.status]}>
        {isBusy(doc) && <Loader2 size={12} className="animate-spin" aria-hidden />}
        {t(`status.${doc.status}`, { defaultValue: doc.status })}
      </Badge>
      {doc.status === 'failed' && doc.failure && <span className="text-xs text-red-300">{t(doc.failure, { ns: 'errors', defaultValue: t('errors:generic') })}</span>}
    </span>
  )
}
