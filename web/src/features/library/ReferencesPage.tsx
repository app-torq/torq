import { useSearchParams } from 'react-router'
import { useTranslation } from 'react-i18next'
import { PageHeader } from '../../components/ui'
import { ButtonGroup } from './ButtonGroup'
import { HexKeyTable, SocketTable } from './FastenerTables'
import { LibraryTabs } from './LibraryTabs'
import { TyreRotation } from './TyreRotation'
import { TyreSidewall } from './TyreSidewall'

const topics = {
  rotation: TyreRotation,
  sockets: SocketTable,
  hexkeys: HexKeyTable,
  sidewall: TyreSidewall,
}
type Topic = keyof typeof topics
const topicKeys = Object.keys(topics) as Topic[]

/** Workshop lookups (#255); the topic is in the URL (?topic=sockets). */
export function ReferencesPage() {
  const { t } = useTranslation('references')
  const [params, setParams] = useSearchParams()
  const topic = topicKeys.find((k) => k === params.get('topic')) ?? 'rotation'
  const Content = topics[topic]

  return (
    <div>
      <PageHeader title={t('lookup.title')} subtitle={t('lookup.intro')} />
      <LibraryTabs />
      <div className="max-w-xl space-y-4">
        <ButtonGroup
          label={t('lookup.topic')}
          value={topic}
          onChange={(v) => { setParams({ topic: v }, { replace: true }) }}
          options={topicKeys.map((k) => ({ value: k, label: t(`lookup.topics.${k}`) }))}
        />
        <Content />
      </div>
    </div>
  )
}
