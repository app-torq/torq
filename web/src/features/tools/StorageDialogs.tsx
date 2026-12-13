import { useId, useState, type ReactNode, type SubmitEvent } from 'react'
import { useMutation } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { api, isApiError } from '../../lib/api'
import { fieldErrors, useErrorText } from '../../lib/errors'
import type { ToolCompartment, ToolCompartmentKind, ToolLocation, ToolUnit, ToolUnitKind } from '../../lib/types'
import { Button } from '../../components/Button'
import { ConfirmDialog, Dialog } from '../../components/Dialog'
import { SelectField, TextAreaField, TextField } from '../../components/Field'
import { NumberField } from '../../components/NumberField'
import { ErrorBanner } from '../../components/ui'
import { useInvalidateTools, useToolStorage } from './hooks'
import { unitKinds } from './parts'

export const compartmentKinds: readonly ToolCompartmentKind[] = ['drawer', 'shelf', 'bin', 'other']

/** A whole number typed in a grid field; undefined when it isn't one. */
function readWhole(raw: string): number | undefined {
  const s = raw.trim()
  return /^\d+$/.test(s) ? Number(s) : undefined
}

interface FormDialogProps {
  open: boolean
  onClose: () => void
  title: ReactNode
  formId: string
  pending: boolean
  onSubmit: (e: SubmitEvent) => void
  error?: string | undefined
  children: ReactNode
}

/** The frame the storage dialogs share: title, form, error banner and Cancel/Save. */
function FormDialog({ open, onClose, title, formId, pending, onSubmit, error, children }: FormDialogProps) {
  const { t } = useTranslation('common')
  return (
    <Dialog
      open={open}
      onClose={onClose}
      title={title}
      footer={
        <>
          <Button onClick={onClose}>{t('actions.cancel')}</Button>
          <Button type="submit" form={formId} variant="primary" disabled={pending}>
            {pending ? t('actions.saving') : t('actions.save')}
          </Button>
        </>
      }
    >
      <form id={formId} onSubmit={onSubmit} className="space-y-4" noValidate>
        {error && <ErrorBanner message={error} />}
        {children}
      </form>
    </Dialog>
  )
}

/** The general message for a failed save: none when the error is shown at a field. */
function useGeneralError() {
  const errorText = useErrorText()
  return (err: unknown, shownFields: readonly string[]): string | undefined => {
    if (!err) return undefined
    const fields = Object.keys(fieldErrors(err))
    if (fields.length > 0 && fields.every((f) => shownFields.includes(f))) return undefined
    return errorText(err)
  }
}

// --- Locations ---

export interface LocationDialogProps {
  open: boolean
  onClose: () => void
  /** The location to edit; a new one without. */
  location?: ToolLocation | undefined
}

export function LocationDialog(props: LocationDialogProps) {
  return <LocationDialogInner key={`${String(props.open)}:${String(props.location?.id ?? 'new')}`} {...props} />
}

function LocationDialogInner({ open, onClose, location }: LocationDialogProps) {
  const { t } = useTranslation('tools')
  const formId = useId()
  const refresh = useInvalidateTools()
  const generalError = useGeneralError()
  const [name, setName] = useState(location?.name ?? '')
  const [notes, setNotes] = useState(location?.notes ?? '')
  const save = useMutation({
    mutationFn: (body: { name: string; notes: string }) =>
      location ? api.patch(`/tool-locations/${String(location.id)}`, body) : api.post('/tool-locations', body),
    onSuccess: async () => { await refresh(); onClose() },
  })
  const fe = fieldErrors(save.error)
  return (
    <FormDialog
      open={open}
      onClose={onClose}
      title={location ? t('actions.editLocation') : t('actions.addLocation')}
      formId={formId}
      pending={save.isPending}
      onSubmit={(e) => { e.preventDefault(); save.mutate({ name, notes }) }}
      error={generalError(save.error, ['name', 'notes'])}
    >
      <TextField label={t('fields.name')} value={name} onChange={setName} error={fe.name} maxLength={200} autoFocus />
      <TextAreaField label={t('fields.notes')} value={notes} onChange={setNotes} error={fe.notes} rows={3} optional />
    </FormDialog>
  )
}

// --- Units ---

export interface UnitDialogProps {
  open: boolean
  onClose: () => void
  /** The unit to edit; a new one in locationId without. */
  unit?: ToolUnit | undefined
  locationId: number
}

export function UnitDialog(props: UnitDialogProps) {
  return <UnitDialogInner key={`${String(props.open)}:${String(props.unit?.id ?? 'new')}`} {...props} />
}

interface UnitBody {
  location_id: number
  kind: ToolUnitKind
  name: string
  notes: string
  columns: number
  rows: number
}

function UnitDialogInner({ open, onClose, unit, locationId }: UnitDialogProps) {
  const { t, i18n } = useTranslation(['tools', 'errors'])
  const formId = useId()
  const refresh = useInvalidateTools()
  const generalError = useGeneralError()
  const storage = useToolStorage()
  const [location, setLocation] = useState(String(unit?.location_id ?? locationId))
  const [kind, setKind] = useState<ToolUnitKind>(unit?.kind ?? 'toolbox')
  const [name, setName] = useState(unit?.name ?? '')
  const [notes, setNotes] = useState(unit?.notes ?? '')
  const [columns, setColumns] = useState(String(unit?.columns ?? 1))
  const [rows, setRows] = useState(String(unit?.rows ?? 1))
  const [local, setLocal] = useState<Record<string, string>>({})

  const save = useMutation({
    mutationFn: (body: UnitBody) => (unit ? api.patch(`/tool-units/${String(unit.id)}`, body) : api.post('/tool-units', body)),
    onSuccess: async () => { await refresh(); onClose() },
  })

  const fe = { ...fieldErrors(save.error), ...local }
  let error = generalError(save.error, ['location_id', 'kind', 'name', 'notes', 'columns', 'rows'])
  if (isApiError(save.error, 'tools.layout_too_small')) {
    const names = Array.isArray(save.error.params.compartments) ? save.error.params.compartments.map(String) : []
    error = t('errors:tools.layout_too_small', { compartments: new Intl.ListFormat(i18n.language, { type: 'conjunction' }).format(names) })
  }

  const submit = (e: SubmitEvent) => {
    e.preventDefault()
    const errs: Record<string, string> = {}
    const c = readWhole(columns)
    const r = readWhole(rows)
    if (c === undefined) errs.columns = 'validation.number'
    if (r === undefined) errs.rows = 'validation.number'
    setLocal(errs)
    if (c === undefined || r === undefined) return
    save.mutate({ location_id: Number(location), kind, name, notes, columns: c, rows: r })
  }

  const locations = storage.data?.locations ?? []
  return (
    <FormDialog
      open={open}
      onClose={onClose}
      title={unit ? t('actions.editUnit') : t('actions.addUnit')}
      formId={formId}
      pending={save.isPending}
      onSubmit={submit}
      error={error}
    >
      {unit && locations.length > 0 && (
        <SelectField
          label={t('fields.location')}
          value={location}
          onChange={setLocation}
          options={locations.map((l) => ({ value: String(l.id), label: l.name }))}
          error={fe.location_id}
        />
      )}
      <SelectField
        label={t('fields.kind')}
        value={kind}
        onChange={(v) => { setKind(v as ToolUnitKind) }}
        options={unitKinds.map((k) => ({ value: k, label: t(`unitKinds.${k}`) }))}
        error={fe.kind}
      />
      <TextField label={t('fields.name')} value={name} onChange={setName} error={fe.name} maxLength={200} />
      <div className="form-grid grid grid-cols-2 gap-4">
        <NumberField label={t('fields.columns')} decimal={false} value={columns} onChange={setColumns} error={fe.columns} />
        <NumberField label={t('fields.rows')} decimal={false} value={rows} onChange={setRows} error={fe.rows} />
      </div>
      <p className="-mt-2 text-xs text-zinc-400">{t('fields.layoutHint')}</p>
      <TextAreaField label={t('fields.notes')} value={notes} onChange={setNotes} error={fe.notes} rows={3} optional />
    </FormDialog>
  )
}

// --- Compartments ---

/** A cell in a unit's grid, 0-based as the API counts. */
export interface Cell {
  col: number
  row: number
}

export interface CompartmentDialogProps {
  open: boolean
  onClose: () => void
  /** The compartment to edit; a new one in unitId without. */
  compartment?: ToolCompartment | undefined
  unitId: number
  /** Where a new compartment starts (an empty cell that was clicked). */
  cell?: Cell | undefined
}

export function CompartmentDialog(props: CompartmentDialogProps) {
  const key = `${String(props.open)}:${String(props.compartment?.id ?? 'new')}:${String(props.cell?.col ?? '')}:${String(props.cell?.row ?? '')}`
  return <CompartmentDialogInner key={key} {...props} />
}

interface CompartmentBody {
  unit_id: number
  kind: ToolCompartmentKind
  name: string
  notes: string
  col: number
  row: number
  col_span: number
  row_span: number
}

function CompartmentDialogInner({ open, onClose, compartment, unitId, cell }: CompartmentDialogProps) {
  const { t } = useTranslation('tools')
  const formId = useId()
  const refresh = useInvalidateTools()
  const generalError = useGeneralError()
  const storage = useToolStorage()
  const [unit, setUnit] = useState(String(compartment?.unit_id ?? unitId))
  const [kind, setKind] = useState<ToolCompartmentKind>(compartment?.kind ?? 'drawer')
  const [name, setName] = useState(compartment?.name ?? '')
  const [notes, setNotes] = useState(compartment?.notes ?? '')
  // The UI counts cells from 1.
  const [col, setCol] = useState(String((compartment?.col ?? cell?.col ?? 0) + 1))
  const [row, setRow] = useState(String((compartment?.row ?? cell?.row ?? 0) + 1))
  const [colSpan, setColSpan] = useState(String(compartment?.col_span ?? 1))
  const [rowSpan, setRowSpan] = useState(String(compartment?.row_span ?? 1))
  const [local, setLocal] = useState<Record<string, string>>({})

  const save = useMutation({
    mutationFn: (body: CompartmentBody) =>
      compartment ? api.patch(`/tool-compartments/${String(compartment.id)}`, body) : api.post('/tool-compartments', body),
    onSuccess: async () => { await refresh(); onClose() },
  })

  const server = fieldErrors(save.error)
  const fe = { ...server, ...local }
  const error = generalError(save.error, ['unit_id', 'kind', 'name', 'notes', 'col', 'row', 'col_span', 'row_span'])

  const submit = (e: SubmitEvent) => {
    e.preventDefault()
    const values = { col: readWhole(col), row: readWhole(row), col_span: readWhole(colSpan), row_span: readWhole(rowSpan) }
    const errs: Record<string, string> = {}
    for (const [k, v] of Object.entries(values)) if (v === undefined || v < 1) errs[k] = 'validation.number'
    setLocal(errs)
    if (Object.keys(errs).length > 0 || values.col === undefined || values.row === undefined || values.col_span === undefined || values.row_span === undefined) return
    save.mutate({
      unit_id: Number(unit), kind, name, notes,
      col: values.col - 1, row: values.row - 1, col_span: values.col_span, row_span: values.row_span,
    })
  }

  const unitOptions = (storage.data?.locations ?? []).flatMap((l) => l.units.map((u) => ({ value: String(u.id), label: `${l.name} › ${u.name}` })))
  return (
    <FormDialog
      open={open}
      onClose={onClose}
      title={compartment ? t('actions.editCompartment') : t('actions.addCompartment')}
      formId={formId}
      pending={save.isPending}
      onSubmit={submit}
      error={error}
    >
      {compartment && unitOptions.length > 0 && (
        <SelectField label={t('fields.unit')} value={unit} onChange={setUnit} options={unitOptions} error={fe.unit_id} />
      )}
      <SelectField
        label={t('fields.kind')}
        value={kind}
        onChange={(v) => { setKind(v as ToolCompartmentKind) }}
        options={compartmentKinds.map((k) => ({ value: k, label: t(`compartmentKinds.${k}`) }))}
        error={fe.kind}
      />
      <TextField label={t('fields.name')} value={name} onChange={setName} error={fe.name} maxLength={200} />
      <div className="form-grid grid grid-cols-2 gap-4">
        <NumberField label={t('fields.column')} decimal={false} value={col} onChange={setCol} error={fe.col} />
        <NumberField label={t('fields.row')} decimal={false} value={row} onChange={setRow} error={fe.row} />
        <NumberField label={t('fields.width')} decimal={false} value={colSpan} onChange={setColSpan} error={fe.col_span} />
        <NumberField label={t('fields.height')} decimal={false} value={rowSpan} onChange={setRowSpan} error={fe.row_span} />
      </div>
      <p className="-mt-2 text-xs text-zinc-400">{t('fields.positionHint')}</p>
      <TextAreaField label={t('fields.notes')} value={notes} onChange={setNotes} error={fe.notes} rows={3} optional />
    </FormDialog>
  )
}

// --- Deleting ---

export interface DeleteStorageDialogProps {
  open: boolean
  onClose: () => void
  kind: 'location' | 'unit' | 'compartment'
  name: string
  toolCount: number
  /** The API path of the record, e.g. /tool-units/4. */
  path: string
  onDeleted: () => void
}

/** Confirms deleting a storage level, saying how many tools become "Not stored". */
export function DeleteStorageDialog({ open, onClose, kind, name, toolCount, path, onDeleted }: DeleteStorageDialogProps) {
  const { t } = useTranslation('tools')
  const errorText = useErrorText()
  const refresh = useInvalidateTools()
  const remove = useMutation({
    mutationFn: () => api.del(path),
    onSuccess: async () => {
      onDeleted()
      await refresh()
    },
  })
  return (
    <ConfirmDialog
      open={open}
      title={t(`delete.${kind}`)}
      body={
        <div className="space-y-2">
          <p>{t(`delete.${kind}Body`, { name })}</p>
          {toolCount > 0 && <p>{t('delete.keptTools', { count: toolCount })}</p>}
        </div>
      }
      confirmLabel={t('common:actions.delete')}
      danger
      busy={remove.isPending}
      error={remove.isError ? errorText(remove.error) : undefined}
      onConfirm={() => { remove.mutate() }}
      onClose={() => { remove.reset(); onClose() }}
    />
  )
}
