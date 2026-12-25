import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { TextField } from '../../components/Field'
import { Card, DefinitionList } from '../../components/ui'
import { fromMetric, LENGTH, type UnitKey } from '../../lib/units'
import { useFormat } from '../../lib/useFormat'
import { DotAgeDisplay } from '../tyres/TyreShared'
import { loadKg, parseDotCode, parseTyreSize, tyreDimensions, type TyreSize } from './sidewall'

const SIZE_EXAMPLE = '205/55 R16 91V'
const DOT_EXAMPLE = '2319'
const KG_PER_LB = 0.45359237

/** Explains the size marking and the DOT date code on a tyre as they are typed. */
export function TyreSidewall() {
  const { t } = useTranslation('references')
  const [rawSize, setRawSize] = useState('')
  const [rawDot, setRawDot] = useState('')
  const size = parseTyreSize(rawSize)
  const dot = parseDotCode(rawDot)
  const field = { autoComplete: 'off', autoCapitalize: 'characters', spellCheck: false, maxLength: 60 }

  return (
    <div className="space-y-4">
      <Card>
        <div className="space-y-4">
          <TextField {...field} label={t('sidewall.size')} value={rawSize} onChange={setRawSize} placeholder={SIZE_EXAMPLE} hint={t('sidewall.sizeHint')} />
          {/* Not a field error: every size is unfinished while it is being typed. */}
          <p aria-live="polite" className="text-sm text-zinc-300 empty:hidden">
            {rawSize.trim() !== '' && !size && t('sidewall.sizeUnknown', { example: SIZE_EXAMPLE })}
          </p>
          {size && <SizeParts size={size} />}
        </div>
      </Card>
      <Card>
        <div className="space-y-4">
          <TextField {...field} label={t('sidewall.dot')} value={rawDot} onChange={setRawDot} placeholder={DOT_EXAMPLE} hint={t('sidewall.dotHint')} />
          <div aria-live="polite" className="text-sm text-zinc-100 empty:hidden">
            {dot && (
              <>
                <p>{t('sidewall.produced', { week: dot.week, year: dot.year })}</p>
                <DotAgeDisplay dot={dot.code} />
              </>
            )}
            {rawDot.trim() !== '' && !dot && <p className="text-zinc-300">{t('sidewall.dotUnknown', { example: DOT_EXAMPLE })}</p>}
          </div>
        </div>
      </Card>
    </div>
  )
}

function SizeParts({ size }: { size: TyreSize }) {
  const { t } = useTranslation(['references', 'common'])
  const fmt = useFormat()

  const withUnit = (n: number, unit: UnitKey, maxDecimals = 0) => `${fmt.number(n, { maxDecimals })} ${t(`common:units.${unit}`)}`
  const length = (mm: number) => `${withUnit(mm, 'mm')} (${withUnit(fromMetric(mm, LENGTH.sag.in), 'in', 1)})`
  const speed = (kmh: number) => `${fmt.speed(kmh, 'km')} (${fmt.speed(kmh, 'mi')})`
  const load = (index: number) => {
    const kg = loadKg(index)
    return kg === null ? t('sidewall.loadUnknown', { index }) : `${withUnit(kg, 'kg')} (${withUnit(kg / KG_PER_LB, 'lb')})`
  }

  const parts: { code: string; label: string; value: string }[] = []
  const add = (code: string, part: string, value: string) => { parts.push({ code, label: t(`sidewall.parts.${part}`), value }) }

  if (size.prefix) add(size.prefix, 'type', t(`sidewall.prefixes.${size.prefix}`))
  add(String(size.widthMm), 'width', length(size.widthMm))
  if (size.aspect !== null) add(String(size.aspect), 'aspect', t('sidewall.aspect', { percent: fmt.number(size.aspect) }))
  add(size.constructionCode, 'construction', [
    t(`sidewall.constructions.${size.construction}`),
    ...(size.runFlat ? [t('sidewall.runFlat')] : []),
    ...(size.highSpeed ? [t('sidewall.above', { speed: speed(240) })] : []),
  ].join(', '))
  add(fmt.number(size.rimIn, { maxDecimals: 1 }), 'rim', withUnit(size.rimIn, 'in', 1))
  if (size.motorcycle) add('M/C', 'type', t('sidewall.motorcycle'))
  if (size.commercial) add('C', 'type', t('sidewall.commercial'))
  const [single, twin] = size.loadIndexes
  if (single !== undefined) {
    add(size.loadIndexes.join('/'), 'load', twin === undefined ? load(single) : t('sidewall.loadDual', { single: load(single), twin: load(twin) }))
  }
  if (size.speed) add(size.speed.code, 'speed', size.speed.above ? t('sidewall.above', { speed: speed(size.speed.kmh) }) : speed(size.speed.kmh))
  if (size.extraLoad) add(size.extraLoad, 'extra', t('sidewall.extraLoad'))
  if (size.mudSnow) add(size.mudSnow, 'extra', t('sidewall.mudSnow'))
  if (size.tube) add(size.tube, 'extra', t(`sidewall.tubes.${size.tube}`))

  const dimensions = tyreDimensions(size)
  return (
    <>
      <dl className="divide-y divide-zinc-800 border-y border-zinc-800">
        {parts.map((p) => (
          <div key={`${p.label}-${p.code}`} className="grid grid-cols-[5rem_minmax(0,1fr)] gap-x-3 py-2">
            <dt className="font-mono text-sm font-semibold text-sky-300 [overflow-wrap:anywhere]">{p.code}</dt>
            <dd className="text-sm text-zinc-100">
              <span className="block text-xs text-zinc-400">{p.label}</span>
              {p.value}
            </dd>
          </div>
        ))}
      </dl>
      {dimensions && (
        <DefinitionList
          items={[
            { label: t('sidewall.height'), value: length(dimensions.sidewallMm) },
            { label: t('sidewall.diameter'), value: length(dimensions.diameterMm) },
          ]}
        />
      )}
    </>
  )
}
