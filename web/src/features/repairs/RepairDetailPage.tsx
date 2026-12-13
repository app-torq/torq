import { useState } from 'react'
import { Link, useNavigate, useParams } from 'react-router'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Pencil, Plus, Trash2, Wrench } from 'lucide-react'
import { api } from '../../lib/api'
import { distanceField, hoursToInput, metricField, parseHours, readDistance, readMetricField, type MetricField } from '../../lib/format'
import { TORQUE, type DistanceUnit } from '../../lib/units'
import { useFormat } from '../../lib/useFormat'
import { fieldErrors, useErrorText } from '../../lib/errors'
import { vehicleName, type Repair, type RepairOrigin, type TorqueSpec } from '../../lib/types'
import { useSession } from '../../app/session'
import { Button, IconButton } from '../../components/Button'
import { TextAreaField, TextField } from '../../components/Field'
import { DateField } from '../../components/DateField'
import { NumberField } from '../../components/NumberField'
import { ConfirmDialog, Dialog } from '../../components/Dialog'
import { AttachmentGallery } from '../../components/AttachmentGallery'
import { FileDrop } from '../../components/FileDrop'
import { Badge, Card, DefinitionList, ErrorBanner, Loading, Notice, PageHeader, Table } from '../../components/ui'
import { invalidateOdometerDependents, useOdometerUnit, useVehicle } from '../vehicles/hooks'
import { ProjectPriority } from './priorities'
import { PrioritySelect, priorityBody } from './PrioritySelect'
import { invalidateRepairs, statusTone, useRepair } from './hooks'
import { StatusMenu } from './RepairBoardPage'
import { CompleteRepairDialog } from './CompleteRepairDialog'
import { FaultCodeInput } from './FaultCodeInput'
import { TagInput } from './TagInput'
import { TagList } from './tags'
import { PartsTable } from './PartsTable'
import { WorkLogSection } from './WorkLogSection'
import { InventoryTools } from './InventoryTools'
import { BackLink } from '../../components/BackLink'
import { canOn, useCan } from '../../lib/permissions'
import { entryReading } from '../vehicles/readings'
import { RichText, useMarkdownHint } from '../../components/RichText'

export function RepairDetailPage() {
  const { id } = useParams()
  const repairId = Number(id)
  const { t } = useTranslation('repairs')
  const fmt = useFormat()
  const odometerUnit = useOdometerUnit()
  const qc = useQueryClient()
  const navigate = useNavigate()
  const errorText = useErrorText()
  const repair = useRepair(repairId)
  const vehicle = useVehicle(repair.data?.vehicle_id ?? 0)
  const [editing, setEditing] = useState(false)
  const [completing, setCompleting] = useState(false)
  const [deleting, setDeleting] = useState(false)
  const seesCosts = useCan('costs.view')
  const seesNotes = useCan('notes.view')
  const seesAttachments = useCan('attachments.view')
  const remove = useMutation({
    mutationFn: () => api.del(`/repairs/${repairId}`),
    onSuccess: async () => {
      qc.removeQueries({ queryKey: ['repairs', 'detail', repairId] })
      await Promise.all([invalidateRepairs(qc), invalidateOdometerDependents(qc)])
      void navigate('/repairs')
    },
  })

  if (repair.isPending) return <Loading />
  if (repair.isError) return <ErrorBanner message={errorText(repair.error)} />
  const r = repair.data
  const tools = r.special_tools.split('\n').map((s) => s.trim()).filter(Boolean)
  const none = t('common:state.none')
  const refresh = () => void invalidateRepairs(qc, r.id)
  const canEdit = canOn(vehicle.data, 'repairs.write')

  return (
    <div className="space-y-6">
      <BackLink fallback="/repairs" />
      <PageHeader
        title={r.title}
        subtitle={vehicle.data || r.origin ? (
          <span className="flex flex-col gap-0.5">
            {vehicle.data && <Link className="text-sky-300 hover:underline" to={`/vehicles/${vehicle.data.id}/repairs`}>{vehicleName(vehicle.data)}</Link>}
            {r.origin && <RepairOriginLine origin={r.origin} vehicleId={r.vehicle_id} />}
          </span>
        ) : undefined}
        actions={
          <>
            {canEdit && (
              <Button onClick={() => { setEditing(true) }}>
                <Pencil size={15} />
                {t('common:actions.edit')}
              </Button>
            )}
            {canOn(vehicle.data, 'repairs.delete') && (
              <Button variant="danger" onClick={() => { setDeleting(true) }}>
                <Trash2 size={15} />
                {t('common:actions.delete')}
              </Button>
            )}
          </>
        }
      />
      <Card>
        <div className="flex flex-wrap items-start gap-6">
          <div className="space-y-2">
            <div className="flex flex-wrap items-center gap-2">
              <Badge tone={statusTone[r.status]}>{t(`statuses.${r.status}`)}</Badge>
              <ProjectPriority id={r.priority_id} />
            </div>
            <TagList tags={r.tags} />
            {canEdit && <div className="w-48"><StatusMenu repair={r} onComplete={() => { setCompleting(true) }} /></div>}
          </div>
          <div className="min-w-0 flex-1">
            <DefinitionList
              items={[
                { label: t('fields.startedOn'), value: r.started_on ? fmt.date(r.started_on) : none },
                { label: t('fields.completedOn'), value: r.status === 'completed' && r.completed_on ? fmt.date(r.completed_on) : none },
                { label: r.status === 'completed' && !r.completion_odometer_recorded ? t('fields.completionReading') : t('fields.completionOdometer'), value: r.status === 'completed' && r.completion_odometer_km !== null ? entryReading(fmt, odometerUnit(r.vehicle_id), r.completion_odometer_km, r.completion_odometer_recorded, r.completion_meter_readings) : none },
                ...(seesCosts ? [{ label: t('parts.total'), value: <span className="tabular-nums">{fmt.money(r.parts_total_cents)}</span> }] : []),
                { label: t('workLog.totalTime'), value: <span className="tabular-nums">{r.total_minutes > 0 ? fmt.duration(r.total_minutes) : none}</span> },
              ]}
            />
          </div>
        </div>
        {r.status !== 'completed' && r.completed_on && <div className="mt-3"><Notice tone="amber">{t('reopenHint')}</Notice></div>}
      </Card>

      <div className="grid grid-cols-1 gap-6 lg:grid-cols-2">
        <Card title={t('sections.diagnostics')}>
          <div className="space-y-3 text-sm">
            <Section label={t('fields.symptom')} text={r.symptom} />
            <div>
              <div className="text-xs uppercase tracking-wide text-zinc-400">{t('fields.faultCodes')}</div>
              <div className="mt-1 flex flex-wrap gap-1">
                {r.fault_codes.length === 0 && <span className="text-zinc-400">{none}</span>}
                {r.fault_codes.map((c) => <span key={c} className="rounded bg-amber-500/15 px-1.5 py-0.5 font-mono text-xs text-amber-200">{c}</span>)}
              </div>
            </div>
            <Section label={t('fields.rootCause')} text={r.root_cause} />
          </div>
        </Card>
        <Card title={t('sections.reference')}>
          <div className="space-y-4 text-sm">
            {r.torque_specs.length > 0 ? (
              <Table>
                <thead>
                  <tr>
                    <th>{t('fields.torqueLabel')}</th>
                    <th className="text-right">{t('fields.torqueValue')}</th>
                    <th>{t('fields.torqueNote')}</th>
                  </tr>
                </thead>
                <tbody>
                  {r.torque_specs.map((ts, i) => (
                    <tr key={i}>
                      <td className="text-zinc-100">{ts.label}</td>
                      <td className="text-right tabular-nums text-sky-200">{fmt.torque(ts.value_nm)}</td>
                      <td className="text-zinc-400">{ts.note}</td>
                    </tr>
                  ))}
                </tbody>
              </Table>
            ) : (
              <p className="text-zinc-400">{t('fields.torqueSpecs')}: {none}</p>
            )}
            <div>
              <div className="text-xs uppercase tracking-wide text-zinc-400">{t('fields.specialTools')}</div>
              <div className="mt-1 flex flex-wrap gap-1">
                {tools.length === 0 && <span className="text-zinc-400">{none}</span>}
                {tools.map((tool) => (
                  <span key={tool} className="inline-flex items-center gap-1 rounded border border-zinc-700 px-1.5 py-0.5 text-xs text-zinc-200">
                    <Wrench size={11} />
                    {tool}
                  </span>
                ))}
              </div>
            </div>
            <InventoryTools repair={r} canEdit={canEdit} />
          </div>
        </Card>
      </div>

      {seesNotes && <Card title={t('sections.procedure')}>
        {r.procedure_notes ? <RichText text={r.procedure_notes} className="text-sm text-zinc-200" /> : <p className="text-sm text-zinc-400">{none}</p>}
      </Card>}

      <WorkLogSection repair={r} canEdit={canEdit} />

      <PartsTable repair={r} canEdit={canEdit} />

      {seesAttachments && <Card title={t('sections.attachments')}>
        <div className="space-y-4">
          <AttachmentGallery items={r.attachments} onChanged={refresh} readOnly={!canEdit} />
          {canEdit && <FileDrop path={`/repairs/${r.id}/attachments`} onUploaded={refresh} />}
        </div>
      </Card>}

      {editing && <EditRepairDialog repair={r} unit={odometerUnit(r.vehicle_id)} onClose={() => { setEditing(false) }} />}
      {completing && <CompleteRepairDialog repair={r} onClose={() => { setCompleting(false) }} />}
      <ConfirmDialog
        open={deleting}
        title={t('deleteTitle')}
        body={t('deleteBody', { title: r.title })}
        confirmLabel={t('common:actions.delete')}
        danger
        busy={remove.isPending}
        error={remove.isError ? errorText(remove.error) : undefined}
        onConfirm={() => { remove.mutate() }}
        onClose={() => { setDeleting(false); remove.reset() }}
      />
    </div>
  )
}

/** Where a project came from: a condition report finding or an inspection defect, linked to it. */
export function RepairOriginLine({ origin, vehicleId }: { origin: RepairOrigin; vehicleId: number }) {
  const { t } = useTranslation('repairs')
  const fmt = useFormat()
  const link = 'text-sky-300 hover:underline'
  switch (origin.kind) {
    case 'condition_finding':
      return (
        <Link className={link} to={`/vehicles/${String(vehicleId)}/condition/${String(origin.condition_report_id)}`}>
          {t('origin.conditionFinding', { date: fmt.date(origin.report_date), area: t(`condition:areas.${origin.area}`) })}
        </Link>
      )
    case 'inspection_defect':
      return (
        <Link className={link} to={`/vehicles/${String(vehicleId)}/inspections`}>
          {t('origin.inspectionDefect', { type: origin.inspection_type_name, date: fmt.date(origin.inspection_date) })}
        </Link>
      )
    default:
      return null
  }
}

function Section({ label, text }: { label: string; text: string }) {
  const { t } = useTranslation()
  return (
    <div>
      <div className="text-xs uppercase tracking-wide text-zinc-400">{label}</div>
      {text ? <RichText text={text} className="mt-1 text-zinc-200" /> : <p className="mt-1 text-zinc-400">{t('state.none')}</p>}
    </div>
  )
}

interface TorqueDraft { key: number; label: string; value: string; note: string; initial: MetricField }
let torqueKey = 1

function EditRepairDialog({ repair, unit, onClose }: { repair: Repair; unit: DistanceUnit; onClose: () => void }) {
  const { t } = useTranslation('repairs')
  const markdownHint = useMarkdownHint()
  const seesNotes = useCan('notes.view')
  const { user } = useSession()
  const nf = user.number_format
  const qc = useQueryClient()
  const errorText = useErrorText()
  const [title, setTitle] = useState(repair.title)
  const [priority, setPriority] = useState(repair.priority_id === null ? '' : String(repair.priority_id))
  const [startedOn, setStartedOn] = useState(repair.started_on ?? '')
  const [symptom, setSymptom] = useState(repair.symptom)
  const [codes, setCodes] = useState(repair.fault_codes)
  const [tags, setTags] = useState(repair.tags)
  const [rootCause, setRootCause] = useState(repair.root_cause)
  const [procedure, setProcedure] = useState(repair.procedure_notes)
  const [tools, setTools] = useState(repair.special_tools)
  const [completedOn, setCompletedOn] = useState(repair.completed_on ?? '')
  const torqueSpec = TORQUE[user.torque_unit]
  const [initialKm] = useState(() => distanceField(repair.completion_odometer_km, unit, nf))
  const [completionKm, setCompletionKm] = useState(initialKm.text)
  // The hours at completion, for the vehicle's meter.
  const meter = useVehicle(repair.vehicle_id).data?.hour_meters[0]
  const [completionHours, setCompletionHours] = useState(() => hoursToInput(repair.completion_meter_readings[0]?.hours, nf))
  const [torques, setTorques] = useState<TorqueDraft[]>(() =>
    repair.torque_specs.map((ts) => {
      const initial = metricField(ts.value_nm, torqueSpec, nf)
      return { key: torqueKey++, label: ts.label, value: initial.text, note: ts.note, initial }
    }),
  )
  const [local, setLocal] = useState<Record<string, string>>({})
  const save = useMutation({
    mutationFn: (body: Record<string, unknown>) => api.patch(`/repairs/${repair.id}`, body),
    onSuccess: async () => {
      await Promise.all([invalidateRepairs(qc, repair.id), invalidateOdometerDependents(qc)])
      onClose()
    },
  })
  const fe = { ...fieldErrors(save.error), ...local }
  const submit = () => {
    const errs: Record<string, string> = {}
    const specs: TorqueSpec[] = []
    for (const d of torques) {
      if (!d.label.trim() && !d.value.trim()) continue
      const v = readMetricField(d.value, d.initial, torqueSpec, nf, false)
      if (!d.label.trim() || v === null || v === undefined || v <= 0) {
        errs.torque_specs = 'repair.torque_spec_invalid'
        continue
      }
      specs.push({ label: d.label, value_nm: v, note: d.note })
    }
    const body: Record<string, unknown> = {
      title, started_on: startedOn || null, symptom, fault_codes: codes, tags, root_cause: rootCause,
      procedure_notes: procedure, special_tools: tools, torque_specs: specs, ...priorityBody(priority),
    }
    if (repair.status === 'completed') {
      body.completed_on = completedOn
      if (repair.completion_odometer_recorded) {
        const km = readDistance(completionKm, initialKm, unit, nf)
        if (km === null) errs.completion_odometer_km = 'validation.number'
        body.completion_odometer_km = km
      }
      if (meter) {
        const h = parseHours(completionHours, nf)
        if (h === undefined || (!repair.completion_odometer_recorded && h === null)) errs.completion_meter_readings = 'validation.number'
        body.completion_meter_readings = h == null ? [] : [{ hour_meter_id: meter.id, hours: h }]
      }
    }
    setLocal(errs)
    if (Object.keys(errs).length === 0) save.mutate(body)
  }
  const updateTorque = (key: number, patch: Partial<TorqueDraft>) => {
    setTorques((prev) => prev.map((d) => (d.key === key ? { ...d, ...patch } : d)))
  }
  return (
    <Dialog
      open
      wide
      onClose={onClose}
      title={t('common:actions.edit')}
      footer={
        <>
          <Button onClick={onClose}>{t('common:actions.cancel')}</Button>
          <Button variant="primary" onClick={submit} disabled={save.isPending}>{t('common:actions.save')}</Button>
        </>
      }
    >
      <div className="space-y-4">
        {save.isError && Object.keys(fieldErrors(save.error)).length === 0 && <ErrorBanner message={errorText(save.error)} />}
        <TextField label={t('fields.title')} value={title} onChange={setTitle} error={fe.title} maxLength={120} />
        <PrioritySelect value={priority} onChange={setPriority} error={fe.priority_id} />
        <TagInput value={tags} onChange={setTags} error={fe.tags} />
        <div className="form-grid grid grid-cols-1 gap-4 sm:grid-cols-3">
          <DateField label={t('fields.startedOn')} value={startedOn} onChange={setStartedOn} error={fe.started_on} optional />
          {repair.status === 'completed' && (
            <>
              <DateField label={t('fields.completedOn')} value={completedOn} onChange={setCompletedOn} error={fe.completed_on} />
              {repair.completion_odometer_recorded && <NumberField label={t('fields.completionOdometer')} unit={t(`common:units.${unit}`)} decimal={false} value={completionKm} onChange={setCompletionKm} error={fe.completion_odometer_km} />}
              {meter && <NumberField label={meter.name} unit={t('common:units.h')} value={completionHours} onChange={setCompletionHours} error={fe.completion_meter_readings} optional={repair.completion_odometer_recorded} />}
            </>
          )}
        </div>
        <TextAreaField label={t('fields.symptom')} value={symptom} onChange={setSymptom} error={fe.symptom} hint={markdownHint} rows={3} optional />
        <FaultCodeInput value={codes} onChange={setCodes} />
        <TextAreaField label={t('fields.rootCause')} value={rootCause} onChange={setRootCause} error={fe.root_cause} hint={markdownHint} rows={2} optional />
        {seesNotes && <TextAreaField label={t('fields.procedure')} value={procedure} onChange={setProcedure} error={fe.procedure_notes} hint={markdownHint} rows={8} optional />}
        <TextAreaField label={t('fields.specialTools')} value={tools} onChange={setTools} hint={t('fields.specialToolsHint')} error={fe.special_tools} rows={3} optional />
        <fieldset className="space-y-2">
          <legend className="text-sm font-medium text-zinc-300">{t('fields.torqueSpecs')}</legend>
          {fe.torque_specs && <p className="text-xs text-red-400">{t(`errors:${fe.torque_specs}`)}</p>}
          {torques.map((d) => (
            <div key={d.key} className="grid grid-cols-[1fr_7rem_1fr_auto] items-end gap-2">
              <TextField label={t('fields.torqueLabel')} value={d.label} onChange={(v) => { updateTorque(d.key, { label: v }) }} />
              <NumberField label={t('fields.torqueValue')} unit={t(`common:units.${torqueSpec.label}`)} value={d.value} onChange={(v) => { updateTorque(d.key, { value: v }) }} />
              <TextField label={t('fields.torqueNote')} value={d.note} onChange={(v) => { updateTorque(d.key, { note: v }) }} placeholder="+ 90°" />
              <IconButton aria-label={t('common:actions.remove')} className="mb-1" onClick={() => { setTorques((prev) => prev.filter((x) => x.key !== d.key)) }}>
                <Trash2 size={15} />
              </IconButton>
            </div>
          ))}
          <Button size="sm" onClick={() => { setTorques((prev) => [...prev, { key: torqueKey++, label: '', value: '', note: '', initial: { text: '', value: null } }]) }}>
            <Plus size={15} />
            {t('fields.addTorque')}
          </Button>
        </fieldset>
      </div>
    </Dialog>
  )
}
