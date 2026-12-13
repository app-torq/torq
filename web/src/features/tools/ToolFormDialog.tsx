import { useId, useState, type SubmitEvent } from 'react'
import { useMutation } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { api } from '../../lib/api'
import { fieldErrors, useErrorText } from '../../lib/errors'
import { parseNumber, toInputValue } from '../../lib/format'
import { parseToolSize, toolSizeInput, toolSizeUnitFor, toolSizeUnits, type ToolSizeUnit } from '../../lib/units'
import type { Tool, ToolInput, ToolPowerSource, ToolStandard, ToolStatus } from '../../lib/types'
import { useSession } from '../../app/session'
import { Button } from '../../components/Button'
import { DateField } from '../../components/DateField'
import { Dialog } from '../../components/Dialog'
import { FieldPair, SelectField, TextAreaField, TextField } from '../../components/Field'
import { NumberField } from '../../components/NumberField'
import { ErrorBanner } from '../../components/ui'
import { useInvalidateTools, useToolCategories, useToolStorage } from './hooks'

const powerSources: readonly ToolPowerSource[] = ['', 'manual', 'battery', 'corded', 'air', 'hydraulic']
const standards: readonly ToolStandard[] = ['', 'metric', 'sae']
const statuses: readonly ToolStatus[] = ['available', 'lent', 'borrowed', 'missing']

/** Where a new tool goes; ids of the levels, unset ones stay empty. */
export interface ToolPlaceChoice {
  locationId?: number | undefined
  unitId?: number | undefined
  compartmentId?: number | undefined
}

export interface ToolFormDialogProps {
  open: boolean
  onClose: () => void
  /** The tool to edit; a new one without. */
  tool?: Tool | undefined
  /** The place a new tool starts in. */
  place?: ToolPlaceChoice | undefined
  /** Called with the saved tool. */
  onSaved?: (tool: Tool) => void
}

/** Modal to add a tool or edit one: details, place and status. */
export function ToolFormDialog(props: ToolFormDialogProps) {
  return <ToolFormDialogInner key={`${String(props.open)}:${String(props.tool?.id ?? 'new')}`} {...props} />
}

const idText = (id: number | null | undefined) => (id === null || id === undefined ? '' : String(id))

function ToolFormDialogInner({ open, onClose, tool, place, onSaved }: ToolFormDialogProps) {
  const { t } = useTranslation(['tools', 'common'])
  const { user } = useSession()
  const nf = user.number_format
  const formId = useId()
  const listId = useId()
  const errorText = useErrorText()
  const refresh = useInvalidateTools()
  const storage = useToolStorage()
  const categories = useToolCategories()

  const [name, setName] = useState(tool?.name ?? '')
  const [category, setCategory] = useState(tool?.category ?? '')
  const [powerSource, setPowerSource] = useState<ToolPowerSource>(tool?.power_source ?? '')
  const [standard, setStandard] = useState<ToolStandard>(tool?.standard ?? '')
  // The stored values behind the converted texts, so untouched fields keep their exact value.
  const [initial] = useState(() => {
    const sizeMm = tool?.size_mm ?? null
    const unit = toolSizeUnitFor(sizeMm, tool?.standard ?? '')
    return {
      size: { text: toolSizeInput(sizeMm, unit, nf === 'comma' ? ',' : '.'), unit, value: sizeMm },
      voltage: { text: toInputValue(tool?.voltage_v ?? null, nf, 3), value: tool?.voltage_v ?? null },
    }
  })
  const [size, setSize] = useState(initial.size.text)
  const [sizeUnit, setSizeUnit] = useState<ToolSizeUnit>(initial.size.unit)
  const [brand, setBrand] = useState(tool?.brand ?? '')
  const [modelNumber, setModelNumber] = useState(tool?.model_number ?? '')
  const [voltage, setVoltage] = useState(initial.voltage.text)
  const [material, setMaterial] = useState(tool?.material ?? '')
  const [notes, setNotes] = useState(tool?.notes ?? '')
  const [locationId, setLocationId] = useState(idText(tool ? tool.place.location?.id : place?.locationId))
  const [unitId, setUnitId] = useState(idText(tool ? tool.place.unit?.id : place?.unitId))
  const [compartmentId, setCompartmentId] = useState(idText(tool ? tool.place.compartment?.id : place?.compartmentId))
  const [status, setStatus] = useState<ToolStatus>(tool?.status ?? 'available')
  const [person, setPerson] = useState(tool?.status_person ?? '')
  const [date, setDate] = useState(tool?.status_date ?? '')
  const [local, setLocal] = useState<Record<string, string>>({})

  const readSize = (): number | null | undefined =>
    size.trim() === initial.size.text.trim() && sizeUnit === initial.size.unit ? initial.size.value : parseToolSize(size, sizeUnit)
  const readVoltage = (): number | null | undefined => {
    if (voltage.trim() === initial.voltage.text.trim()) return initial.voltage.value
    if (voltage.trim() === '') return null
    return parseNumber(voltage, nf) ?? undefined
  }

  /** A new standard offers other units: the typed size moves to the new standard's first unit. */
  const changeStandard = (v: string) => {
    const next = v as ToolStandard
    setStandard(next)
    const units = toolSizeUnits(next)
    if (units.includes(sizeUnit)) return
    const nextUnit = units[0] ?? 'mm'
    const mm = readSize()
    if (typeof mm === 'number') setSize(toolSizeInput(mm, nextUnit, nf === 'comma' ? ',' : '.'))
    setSizeUnit(nextUnit)
  }

  const locations = storage.data?.locations ?? []
  const location = locations.find((l) => String(l.id) === locationId)
  const unit = location?.units.find((u) => String(u.id) === unitId)
  const lendable = status === 'lent' || status === 'borrowed'

  const save = useMutation({
    mutationFn: (body: ToolInput) =>
      (tool ? api.put<{ tool: Tool }>(`/tools/${String(tool.id)}`, body) : api.post<{ tool: Tool }>('/tools', body)).then((r) => r.tool),
    onSuccess: async (saved) => {
      await refresh()
      onSaved?.(saved)
      onClose()
    },
  })

  const server = fieldErrors(save.error)
  const fe = { ...server, ...local }
  const shown = ['name', 'category', 'power_source', 'size_mm', 'standard', 'brand', 'model_number', 'voltage_v', 'material', 'notes', 'unit_id', 'compartment_id', 'status', 'status_person', 'status_date']
  // Field errors show at their fields; anything else in a banner.
  const serverFields = Object.keys(server)
  const generalError = save.isError && (serverFields.length === 0 || !serverFields.every((f) => shown.includes(f))) ? errorText(save.error) : undefined

  const submit = (e: SubmitEvent) => {
    e.preventDefault()
    const errs: Record<string, string> = {}
    if (name.trim() === '') errs.name = 'validation.required'
    const sizeMm = readSize()
    if (sizeMm === undefined) errs.size_mm = 'validation.number'
    const voltageV = readVoltage()
    if (voltageV === undefined) errs.voltage_v = 'validation.number'
    if (locationId !== '' && unitId === '') errs.unit_id = 'validation.required'
    if (lendable && person.trim() === '') errs.status_person = 'validation.required'
    setLocal(errs)
    if (Object.keys(errs).length > 0 || sizeMm === undefined || voltageV === undefined) return

    save.mutate({
      name, category, power_source: powerSource, size_mm: sizeMm, standard, brand, model_number: modelNumber,
      voltage_v: voltageV, material, notes,
      // A compartment carries its unit; the API takes one of the two.
      unit_id: unitId !== '' && compartmentId === '' ? Number(unitId) : null,
      compartment_id: compartmentId !== '' ? Number(compartmentId) : null,
      status,
      status_person: lendable ? person.trim() : '',
      status_date: lendable && date !== '' ? date : null,
    })
  }

  return (
    <Dialog
      open={open}
      onClose={onClose}
      wide
      title={tool ? t('actions.editTool') : t('actions.addTool')}
      footer={
        <>
          <Button onClick={onClose}>{t('common:actions.cancel')}</Button>
          <Button type="submit" form={formId} variant="primary" disabled={save.isPending}>
            {save.isPending ? t('common:actions.saving') : t('common:actions.save')}
          </Button>
        </>
      }
    >
      <form id={formId} onSubmit={submit} className="space-y-4" noValidate>
        {generalError && <ErrorBanner message={generalError} />}
        <div className="form-grid grid grid-cols-1 gap-4 sm:grid-cols-2">
          <TextField label={t('fields.name')} value={name} onChange={setName} error={fe.name} maxLength={200} />
          <TextField label={t('fields.category')} value={category} onChange={setCategory} error={fe.category} maxLength={100} list={listId} autoComplete="off" optional />
          <SelectField
            label={t('fields.powerSource')}
            value={powerSource}
            onChange={(v) => { setPowerSource(v as ToolPowerSource) }}
            options={powerSources.map((p) => ({ value: p, label: t(`powerSources.${p || 'none'}`) }))}
            error={fe.power_source}
          />
          <SelectField
            label={t('fields.standard')}
            value={standard}
            onChange={changeStandard}
            options={standards.map((s) => ({ value: s, label: t(`standards.${s || 'none'}`) }))}
            error={fe.standard}
          />
          <FieldPair>
            <TextField
              className="flex-1"
              label={t('fields.size')}
              value={size}
              onChange={setSize}
              error={fe.size_mm}
              hint={sizeUnit === 'in' ? t('fields.sizeHint') : undefined}
              inputMode={sizeUnit === 'in' ? 'text' : 'decimal'}
              autoComplete="off"
              optional
            />
            <SelectField
              className="w-28"
              label={t('fields.sizeUnit')}
              value={sizeUnit}
              onChange={(v) => { setSizeUnit(v as ToolSizeUnit) }}
              options={toolSizeUnits(standard).map((u) => ({ value: u, label: t(`common:units.${u}`) }))}
            />
          </FieldPair>
          <NumberField label={t('fields.voltage')} unit={t('units.volt')} value={voltage} onChange={setVoltage} error={fe.voltage_v} optional />
          <TextField label={t('fields.brand')} value={brand} onChange={setBrand} error={fe.brand} maxLength={200} optional />
          <TextField label={t('fields.modelNumber')} value={modelNumber} onChange={setModelNumber} error={fe.model_number} maxLength={200} optional />
          <TextField label={t('fields.material')} value={material} onChange={setMaterial} error={fe.material} maxLength={200} optional />
        </div>
        <datalist id={listId}>
          {(categories.data ?? []).map((c) => <option key={c} value={c} />)}
        </datalist>

        <fieldset className="space-y-3">
          <legend className="mb-2 text-sm font-semibold text-zinc-200">{t('fields.place')}</legend>
          <div className="form-grid grid grid-cols-1 gap-4 sm:grid-cols-3">
            <SelectField
              label={t('fields.location')}
              value={locationId}
              onChange={(v) => { setLocationId(v); setUnitId(''); setCompartmentId('') }}
              options={[{ value: '', label: t('fields.notStored') }, ...locations.map((l) => ({ value: String(l.id), label: l.name }))]}
            />
            {location && (
              <SelectField
                label={t('fields.unit')}
                value={unitId}
                onChange={(v) => { setUnitId(v); setCompartmentId('') }}
                options={[{ value: '', label: t('fields.chooseUnit'), disabled: true }, ...location.units.map((u) => ({ value: String(u.id), label: u.name }))]}
                error={fe.unit_id}
              />
            )}
            {unit && (
              <SelectField
                label={t('fields.compartment')}
                value={compartmentId}
                onChange={setCompartmentId}
                options={[{ value: '', label: t('fields.onUnit') }, ...unit.compartments.map((c) => ({ value: String(c.id), label: c.name }))]}
                error={fe.compartment_id}
              />
            )}
          </div>
        </fieldset>

        <div className="form-grid grid grid-cols-1 gap-4 sm:grid-cols-3">
          <SelectField
            label={t('fields.status')}
            value={status}
            onChange={(v) => { setStatus(v as ToolStatus) }}
            options={statuses.map((s) => ({ value: s, label: t(`statuses.${s}`) }))}
            error={fe.status}
          />
          {lendable && (
            <>
              <TextField label={t('fields.statusPerson')} value={person} onChange={setPerson} error={fe.status_person} maxLength={200} />
              <DateField label={t('fields.statusDate')} value={date} onChange={setDate} error={fe.status_date} optional />
            </>
          )}
        </div>

        <TextAreaField label={t('fields.notes')} value={notes} onChange={setNotes} error={fe.notes} rows={3} optional />
      </form>
    </Dialog>
  )
}
