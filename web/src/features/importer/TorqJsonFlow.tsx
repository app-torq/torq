import { useState } from 'react'
import { Link } from 'react-router'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { CheckCircle2, RotateCcw } from 'lucide-react'
import { commitTorqImport, previewTorqImport } from '../../lib/api'
import { useErrorText } from '../../lib/errors'
import { queryKeys } from '../../lib/queryKeys'
import type { CategoryResolutionAction, ImportResult, TorqImportPreview } from '../../lib/types'
import { useFormat } from '../../lib/useFormat'
import { useSession } from '../../app/session'
import { Button } from '../../components/Button'
import { Badge, Card, DefinitionList, ErrorBanner, Loading, Notice, Table, type Tone } from '../../components/ui'
import { ImportFilePicker, MAX_IMPORT_BYTES, readFileText } from './ImportFilePicker'
import { isZip, readTorqJsonFromZip, ZipReadError } from './zip'

const resolutionTones: Record<CategoryResolutionAction, Tone> = {
  matched: 'emerald',
  will_create: 'sky',
  fallback_other: 'amber',
}

const resolutionKeys: Record<CategoryResolutionAction, string> = {
  matched: 'categories.matched',
  will_create: 'categories.willCreate',
  fallback_other: 'categories.fallbackOther',
}

export function TorqJsonFlow() {
  const { t } = useTranslation(['importer', 'errors', 'vehicles', 'common'])
  const { instance } = useSession()
  const fmt = useFormat()
  const qc = useQueryClient()
  const errorText = useErrorText()

  const [fileName, setFileName] = useState<string | null>(null)
  const [parseError, setParseError] = useState<string | null>(null)
  const [doc, setDoc] = useState<unknown>(null)
  const [preview, setPreview] = useState<TorqImportPreview | null>(null)
  const [result, setResult] = useState<ImportResult | null>(null)

  const previewMutation = useMutation({
    mutationFn: (payload: unknown) => previewTorqImport(payload),
    onSuccess: (data) => {
      setPreview(data)
    },
  })

  const commitMutation = useMutation({
    mutationFn: (payload: unknown) => commitTorqImport(payload),
    onSuccess: async (data) => {
      setResult(data)
      await Promise.all([
        qc.invalidateQueries({ queryKey: queryKeys.vehicles }),
        qc.invalidateQueries({ queryKey: queryKeys.categories }),
      ])
    },
  })

  const resetAll = () => {
    setFileName(null)
    setParseError(null)
    setDoc(null)
    setPreview(null)
    setResult(null)
    previewMutation.reset()
    commitMutation.reset()
  }

  const handleFile = async (file: File) => {
    setFileName(file.name)
    setParseError(null)
    setDoc(null)
    setPreview(null)
    setResult(null)
    previewMutation.reset()
    commitMutation.reset()

    let text: string
    try {
      if (await isZip(file)) {
        // A handover package: the size limit applies to the history JSON inside, not to the package.
        text = await readTorqJsonFromZip(file, MAX_IMPORT_BYTES)
      } else {
        if (file.size > MAX_IMPORT_BYTES) {
          setParseError(t('importer:upload.tooLarge'))
          return
        }
        text = await readFileText(file)
      }
    } catch (err) {
      if (!(err instanceof ZipReadError)) setParseError(t('importer:upload.invalidJson'))
      else if (err.reason === 'too_large') setParseError(t('importer:upload.tooLarge'))
      else if (err.reason === 'no_history') setParseError(t('importer:torq.zipNoHistory'))
      else setParseError(t('importer:torq.zipUnreadable'))
      return
    }

    let parsed: unknown
    try {
      parsed = JSON.parse(text) as unknown
    } catch {
      setParseError(t('importer:upload.invalidJson'))
      return
    }

    setDoc(parsed)
    previewMutation.mutate(parsed)
  }

  if (result) {
    return (
      <Card title={t('importer:result.title')}>
        <div className="space-y-4">
          <div className="flex items-center gap-2 text-emerald-300">
            <CheckCircle2 size={20} aria-hidden />
            <p className="text-sm font-medium">{t('importer:result.summary')}</p>
          </div>
          <DefinitionList
            items={[
              { label: t('importer:result.createdVehicle'), value: fmt.number(result.created.vehicle) },
              { label: t('importer:preview.counts.specEntries'), value: fmt.number(result.created.spec_entries) },
              { label: t('importer:preview.counts.servicePlan'), value: fmt.number(result.created.service_plan) },
              { label: t('importer:preview.counts.serviceLogs'), value: fmt.number(result.created.service_logs) },
              { label: t('importer:preview.counts.repairs'), value: fmt.number(result.created.repairs) },
              { label: t('importer:preview.counts.accessories'), value: fmt.number(result.created.accessories) },
              ...(result.created.fill_ups !== undefined
                ? [{ label: t('importer:preview.counts.fillUps'), value: fmt.number(result.created.fill_ups) }]
                : []),
            ]}
          />
          <div className="flex flex-wrap gap-2 pt-2">
            <Link
              to={`/vehicles/${result.vehicle_id}`}
              className="focus-ring inline-flex h-10 items-center rounded-md bg-sky-500 px-4 text-sm font-medium text-zinc-950 hover:bg-sky-400"
            >
              {t('importer:result.openVehicle')}
            </Link>
            <Button onClick={resetAll}>
              <RotateCcw size={15} aria-hidden />
              {t('importer:actions.startOver')}
            </Button>
          </div>
        </div>
      </Card>
    )
  }

  const none = t('common:state.none')
  const countItems = preview
    ? [
        { label: t('importer:preview.counts.specsPopulated'), value: fmt.number(preview.counts.specs_populated) },
        { label: t('importer:preview.counts.specEntries'), value: fmt.number(preview.counts.spec_entries) },
        { label: t('importer:preview.counts.servicePlan'), value: fmt.number(preview.counts.service_plan) },
        { label: t('importer:preview.counts.serviceLogs'), value: fmt.number(preview.counts.service_logs) },
        { label: t('importer:preview.counts.repairs'), value: fmt.number(preview.counts.repairs) },
        { label: t('importer:preview.counts.accessories'), value: fmt.number(preview.counts.accessories) },
        ...(preview.counts.fill_ups !== undefined
          ? [{ label: t('importer:preview.counts.fillUps'), value: fmt.number(preview.counts.fill_ups) }]
          : []),
        ...(preview.counts.attachments_skipped > 0
          ? [{ label: t('importer:preview.counts.attachmentsSkipped'), value: fmt.number(preview.counts.attachments_skipped) }]
          : []),
      ]
    : []

  return (
    <div className="space-y-4">
      <Notice tone="sky">{t('importer:targetVehicle.createsNewNote')}</Notice>

      <Card>
        <ImportFilePicker
          accept=".json,application/json,.zip,application/zip"
          hint={t('importer:torq.fileHint')}
          fileName={fileName}
          disabled={previewMutation.isPending || commitMutation.isPending}
          onFile={(file) => { void handleFile(file) }}
        />
        {parseError && (
          <div className="mt-4">
            <ErrorBanner message={parseError} />
          </div>
        )}
        {previewMutation.isPending && (
          <div className="mt-4">
            <Loading />
          </div>
        )}
        {previewMutation.isError && (
          <div className="mt-4">
            <ErrorBanner message={errorText(previewMutation.error)} />
          </div>
        )}
      </Card>

      {preview && (
        <div className="space-y-4">
          {preview.warnings.length > 0 && (
            <Notice tone="amber">
              <div className="space-y-1">
                <p className="font-medium">{t('importer:preview.warnings')}</p>
                <ul className="list-disc space-y-0.5 pl-5">
                  {preview.warnings.map((code) => (
                    <li key={code}>{t(`errors:${code}`, { defaultValue: code })}</li>
                  ))}
                </ul>
              </div>
            </Notice>
          )}

          <Card title={t('importer:preview.vehicleInfo')}>
            <DefinitionList
              items={[
                { label: t('vehicles:fields.make'), value: preview.vehicle.make || none },
                { label: t('vehicles:fields.model'), value: preview.vehicle.model || none },
                { label: t('vehicles:fields.chassisCode'), value: preview.vehicle.chassis_code || none },
                { label: t('vehicles:fields.modelYear'), value: preview.vehicle.model_year ?? none },
                {
                  label: t('vehicles:fields.odometer'),
                  value: preview.vehicle.has_odometer ? (
                    <span className="tabular-nums">
                      {fmt.distance(
                        preview.vehicle.current_odometer_km,
                        preview.vehicle.odometer_unit === 'mi' ? 'mi' : 'km',
                      )}
                    </span>
                  ) : (
                    none
                  ),
                },
              ]}
            />
          </Card>

          <Card title={t('importer:preview.title')}>
            <DefinitionList items={countItems} />
          </Card>

          {preview.categories.length > 0 && (
            <Card title={t('importer:categories.title')}>
              <Table>
                <thead>
                  <tr>
                    <th>{t('importer:categories.source')}</th>
                    <th>{t('importer:categories.resolvedTo')}</th>
                    <th>{t('importer:categories.status')}</th>
                  </tr>
                </thead>
                <tbody>
                  {preview.categories.map((cat, idx) => (
                    <tr key={`${cat.source_name}-${cat.action}-${idx}`}>
                      <td>{cat.source_name || none}</td>
                      <td>{cat.resolved_name}</td>
                      <td>
                        <Badge tone={resolutionTones[cat.action]}>
                          {t(`importer:${resolutionKeys[cat.action]}`)}
                        </Badge>
                      </td>
                    </tr>
                  ))}
                </tbody>
              </Table>
            </Card>
          )}

          {commitMutation.isError && (
            <ErrorBanner message={errorText(commitMutation.error)} />
          )}

          <div className="flex flex-wrap items-center gap-3">
            <Button
              variant="primary"
              disabled={instance.demo_mode || commitMutation.isPending || doc === null}
              onClick={() => {
                if (doc !== null) commitMutation.mutate(doc)
              }}
            >
              {commitMutation.isPending ? t('importer:actions.importing') : t('importer:actions.confirm')}
            </Button>
            <Button onClick={resetAll} disabled={commitMutation.isPending}>
              {t('importer:actions.startOver')}
            </Button>
          </div>
        </div>
      )}
    </div>
  )
}
