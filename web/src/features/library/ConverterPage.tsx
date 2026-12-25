import { useId, useState } from 'react'
import { useSearchParams } from 'react-router'
import { useTranslation } from 'react-i18next'
import { ArrowLeftRight } from 'lucide-react'
import { useSession } from '../../app/session'
import { IconButton } from '../../components/Button'
import { SelectField } from '../../components/Field'
import { NumberField } from '../../components/NumberField'
import { Card, PageHeader } from '../../components/ui'
import type { UnitKey } from '../../lib/units'
import { useFormat } from '../../lib/useFormat'
import { ButtonGroup } from './ButtonGroup'
import { conversionTypes, conversionUnits, convert, defaultUnits, findUnit, readType, readValue, resultDecimals, type ConversionType, type ConversionUnit } from './converter'
import { LibraryTabs } from './LibraryTabs'

/** Converts between workshop units (#255); the type is in the URL (?type=pressure). */
export function ConverterPage() {
  const { t } = useTranslation('references')
  const [params, setParams] = useSearchParams()
  const type = readType(params.get('type'))

  return (
    <div>
      <PageHeader title={t('converter.title')} subtitle={t('converter.intro')} />
      <LibraryTabs />
      <div className="max-w-xl space-y-4">
        <ButtonGroup
          label={t('converter.type')}
          value={type}
          onChange={(v) => { setParams({ type: v }, { replace: true }) }}
          options={conversionTypes.map((c) => ({ value: c, label: t(`converter.types.${c}`) }))}
        />
        {/* The key starts every type with its own units and value. */}
        <Converter key={type} type={type} />
      </div>
    </div>
  )
}

function Converter({ type }: { type: ConversionType }) {
  const { t } = useTranslation(['references', 'common'])
  const { user } = useSession()
  const fmt = useFormat()
  const resultId = useId()
  const [raw, setRaw] = useState('1')
  const [units, setUnits] = useState(() => defaultUnits(type, user))

  const from = findUnit(type, units.from)
  const to = findUnit(type, units.to)
  const typed = readValue(raw, type, from, user.number_format)
  const value = typed && 'value' in typed ? typed.value : null
  const error = typed && 'error' in typed ? t(`converter.errors.${typed.error}`) : undefined

  const swap = () => { setUnits({ from: units.to, to: units.from }) }
  // Choosing the other side's unit swaps the two instead of converting a unit into itself.
  const choose = (side: 'from' | 'to', label: string) => {
    if (label === units[side === 'from' ? 'to' : 'from']) swap()
    else setUnits({ ...units, [side]: label as UnitKey })
  }

  const unitLabel = (unit: ConversionUnit) => t(`common:units.${unit.label}`)
  const inUnit = (v: number, unit: ConversionUnit) => {
    const result = convert(v, from, unit)
    return `${fmt.number(result, { maxDecimals: resultDecimals(result) })} ${unitLabel(unit)}`
  }
  const options = conversionUnits[type].map((u) => ({ value: u.label, label: unitLabel(u) }))

  return (
    <Card>
      <div className="space-y-4">
        <NumberField
          label={t('converter.value')}
          value={raw}
          onChange={setRaw}
          unit={unitLabel(from)}
          error={error}
          maxLength={20}
          signed={type === 'temperature'}
        />
        <div className="grid grid-cols-[minmax(0,1fr)_auto_minmax(0,1fr)] items-end gap-2">
          <SelectField label={t('converter.from')} value={units.from} onChange={(v) => { choose('from', v) }} options={options} />
          <IconButton aria-label={t('converter.swap')} title={t('converter.swap')} className="mb-1" onClick={swap}>
            <ArrowLeftRight size={16} />
          </IconButton>
          <SelectField label={t('converter.to')} value={units.to} onChange={(v) => { choose('to', v) }} options={options} />
        </div>
        {type === 'volume' && <p className="text-xs text-zinc-400">{t('converter.usUnits')}</p>}
        <div>
          <p id={resultId} className="text-sm font-medium text-zinc-300">{t('converter.result')}</p>
          <output aria-live="polite" aria-labelledby={resultId} className="mt-1 block min-h-9 text-3xl font-semibold tabular-nums text-zinc-100 [overflow-wrap:anywhere]">
            {value !== null && inUnit(value, to)}
          </output>
        </div>
        {/* With only two units the list would repeat the result. */}
        {value !== null && conversionUnits[type].length > 2 && (
          <section className="border-t border-zinc-800 pt-4">
            <h2 className="mb-2 text-sm font-medium text-zinc-300">{t('converter.allUnits')}</h2>
            <ul className="space-y-1 text-sm tabular-nums text-zinc-100">
              {conversionUnits[type].filter((u) => u.label !== units.from).map((u) => (
                <li key={u.label} className="[overflow-wrap:anywhere]">{inUnit(value, u)}</li>
              ))}
            </ul>
          </section>
        )}
      </div>
    </Card>
  )
}
