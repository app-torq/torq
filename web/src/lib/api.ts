// Thin fetch wrapper for the torq API (contracts/rest-api.md).

import type {
  BatchImportPreview,
  BatchImportRequest,
  ConditionFinding,
  ConditionFindingInput,
  ConditionReport,
  ConditionReportInput,
  ConditionReportSummary,
  ConditionAreaCode,
  ConditionFindingRef,
  DamageMark,
  DamageMarkInput,
  FillUp,
  FillUpInput,
  FillUpList,
  ImportResult,
  Inspection,
  InspectionInput,
  InspectionType,
  InspectionTypeInput,
  Repair,
  TorqImportPreview,
  Vehicle,
} from './types'

export interface ApiErrorBody {
  code: string
  fields?: Record<string, string>
  params?: Record<string, unknown>
}

export class ApiError extends Error {
  readonly status: number
  readonly code: string
  readonly fields: Record<string, string>
  readonly params: Record<string, unknown>

  constructor(status: number, body: ApiErrorBody) {
    super(body.code)
    this.status = status
    this.code = body.code
    this.fields = body.fields ?? {}
    this.params = body.params ?? {}
  }
}

export const API_BASE = '/api/v1'
export const UNAUTHENTICATED_EVENT = 'torq:unauthenticated'

type Query = Record<string, string | number | boolean | null | undefined | readonly (string | number)[]>

export function withQuery(path: string, query?: Query): string {
  if (!query) return path
  const params = new URLSearchParams()
  for (const [key, value] of Object.entries(query)) {
    if (value === undefined || value === null || value === '') continue
    if (Array.isArray(value)) {
      for (const v of value) params.append(key, String(v))
    } else {
      params.set(key, String(value))
    }
  }
  const qs = params.toString()
  return qs ? `${path}?${qs}` : path
}

// fallbackCode picks an error code from the HTTP status for responses without a torq
// error body, typically sent by a reverse proxy in front of torq (413 body limit, 502/504).
function fallbackCode(status: number): string {
  if (status === 413) return 'request.too_large'
  if (status >= 500) return 'internal'
  return 'request.failed'
}

async function parseError(res: Response): Promise<ApiError> {
  let body: ApiErrorBody = { code: fallbackCode(res.status) }
  try {
    const json = (await res.json()) as { error?: ApiErrorBody }
    if (json.error?.code) body = json.error
  } catch {
    // Non-JSON error body; keep the generic code.
  }
  if (res.status === 401) window.dispatchEvent(new Event(UNAUTHENTICATED_EVENT))
  return new ApiError(res.status, body)
}

async function request<T>(method: string, path: string, body?: unknown): Promise<T> {
  const headers: Record<string, string> = { Accept: 'application/json' }
  if (method !== 'GET') headers['X-Torq-Request'] = '1'
  const init: RequestInit = { method, headers, credentials: 'same-origin' }
  if (body !== undefined) {
    headers['Content-Type'] = 'application/json'
    init.body = JSON.stringify(body)
  }
  let res: Response
  try {
    res = await fetch(API_BASE + path, init)
  } catch {
    throw new ApiError(0, { code: 'network.unreachable' })
  }
  if (!res.ok) throw await parseError(res)
  if (res.status === 204) return undefined as T
  return (await res.json()) as T
}

/** Uploads a single file with progress reporting (XMLHttpRequest supports upload progress). */
function upload<T>(
  method: 'POST' | 'PUT',
  path: string,
  file: File,
  fields: Record<string, string> = {},
  onProgress?: (fraction: number) => void,
): Promise<T> {
  return new Promise((resolve, reject) => {
    const form = new FormData()
    // Text fields first: the server streams the file part and reads fields that precede it.
    for (const [k, v] of Object.entries(fields)) form.append(k, v)
    form.append('file', file)
    const xhr = new XMLHttpRequest()
    xhr.open(method, API_BASE + path)
    xhr.setRequestHeader('X-Torq-Request', '1')
    xhr.setRequestHeader('Accept', 'application/json')
    xhr.withCredentials = true
    xhr.upload.onprogress = (e) => {
      if (e.lengthComputable && onProgress) onProgress(e.loaded / e.total)
    }
    xhr.onerror = () => { reject(new ApiError(0, { code: 'network.unreachable' })) }
    xhr.onload = () => {
      let json: unknown
      try {
        json = xhr.responseText ? JSON.parse(xhr.responseText) : undefined
      } catch {
        json = undefined
      }
      if (xhr.status >= 200 && xhr.status < 300) {
        resolve(json as T)
        return
      }
      const torqError = (json as { error?: ApiErrorBody } | undefined)?.error
      const errBody = torqError?.code ? torqError : { code: fallbackCode(xhr.status) }
      if (xhr.status === 401) window.dispatchEvent(new Event(UNAUTHENTICATED_EVENT))
      reject(new ApiError(xhr.status, errBody))
    }
    xhr.send(form)
  })
}

export const api = {
  get: <T>(path: string, query?: Query) => request<T>('GET', withQuery(path, query)),
  post: <T>(path: string, body?: unknown) => request<T>('POST', path, body ?? {}),
  put: <T>(path: string, body?: unknown) => request<T>('PUT', path, body ?? {}),
  patch: <T>(path: string, body?: unknown) => request<T>('PATCH', path, body ?? {}),
  del: <T = void>(path: string, body?: unknown) => request<T>('DELETE', path, body),
  upload,
}

export function isApiError(err: unknown, code?: string): err is ApiError {
  return err instanceof ApiError && (code === undefined || err.code === code)
}

export function previewTorqImport(doc: unknown): Promise<TorqImportPreview> {
  return api.post<TorqImportPreview>('/import/torq/preview', doc)
}

export function commitTorqImport(doc: unknown): Promise<ImportResult> {
  return api.post<ImportResult>('/import/torq', doc)
}

export function previewVehicleImport(vehicleId: number, body: BatchImportRequest): Promise<BatchImportPreview> {
  return api.post<BatchImportPreview>(`/vehicles/${vehicleId}/import/preview`, body)
}

export function commitVehicleImport(vehicleId: number, body: BatchImportRequest): Promise<ImportResult> {
  return api.post<ImportResult>(`/vehicles/${vehicleId}/import`, body)
}

/** The URL of a library document's PDF; download asks the browser to save it instead of showing it. */
export function libraryFileUrl(id: number, download = false): string {
  return `${API_BASE}/library/documents/${String(id)}/file${download ? '?download=1' : ''}`
}

/** A vehicle's fill-ups, newest first, with their totals (API level 35). */
export function listFillUps(vehicleId: number): Promise<FillUpList> {
  return api.get<FillUpList>(`/vehicles/${String(vehicleId)}/fill-ups`)
}

export function getFillUp(id: number): Promise<FillUp> {
  return api.get<{ fill_up: FillUp }>(`/fill-ups/${String(id)}`).then((r) => r.fill_up)
}

/** Price, total and notes may be left out: the server keeps what the caller doesn't see. */
export function createFillUp(vehicleId: number, body: FillUpInput): Promise<FillUp> {
  return api.post<{ fill_up: FillUp }>(`/vehicles/${String(vehicleId)}/fill-ups`, body).then((r) => r.fill_up)
}

export function updateFillUp(id: number, body: FillUpInput): Promise<FillUp> {
  return api.put<{ fill_up: FillUp }>(`/fill-ups/${String(id)}`, body).then((r) => r.fill_up)
}

export function deleteFillUp(id: number): Promise<void> {
  return api.del(`/fill-ups/${String(id)}`)
}

/** Switches fuel logging for a vehicle; needs fuel_logging.manage. */
export function setFuelLogging(vehicleId: number, enabled: boolean): Promise<{ fuel_logging: boolean }> {
  return api.put<{ fuel_logging: boolean }>(`/vehicles/${String(vehicleId)}/fuel-logging`, { enabled })
}

/** A vehicle's condition reports, newest first (API level 37). */
export function listConditionReports(vehicleId: number): Promise<ConditionReportSummary[]> {
  return api.get<{ condition_reports: ConditionReportSummary[] }>(`/vehicles/${String(vehicleId)}/condition-reports`).then((r) => r.condition_reports)
}

export function getConditionReport(id: number): Promise<ConditionReport> {
  return api.get<{ condition_report: ConditionReport }>(`/condition-reports/${String(id)}`).then((r) => r.condition_report)
}

/** Areas left out start as not checked. */
export function createConditionReport(vehicleId: number, body: ConditionReportInput): Promise<ConditionReport> {
  return api.post<{ condition_report: ConditionReport }>(`/vehicles/${String(vehicleId)}/condition-reports`, body).then((r) => r.condition_report)
}

/** Replaces header, area ratings and notes, and the measurements; findings stay. */
export function updateConditionReport(id: number, body: ConditionReportInput): Promise<ConditionReport> {
  return api.put<{ condition_report: ConditionReport }>(`/condition-reports/${String(id)}`, body).then((r) => r.condition_report)
}

export function deleteConditionReport(id: number): Promise<void> {
  return api.del(`/condition-reports/${String(id)}`)
}

/** Upload path of an area's photos (images only). */
export function conditionAreaPhotosPath(reportId: number, area: ConditionAreaCode): string {
  return `/condition-reports/${String(reportId)}/areas/${area}/attachments`
}

export function createConditionFinding(reportId: number, area: ConditionAreaCode, body: ConditionFindingInput): Promise<ConditionFinding> {
  return api.post<{ finding: ConditionFinding }>(`/condition-reports/${String(reportId)}/areas/${area}/findings`, body).then((r) => r.finding)
}

/** fixed left out keeps the stored state. */
export function updateConditionFinding(id: number, body: ConditionFindingInput): Promise<ConditionFinding> {
  return api.put<{ finding: ConditionFinding }>(`/condition-findings/${String(id)}`, body).then((r) => r.finding)
}

export function deleteConditionFinding(id: number): Promise<void> {
  return api.del(`/condition-findings/${String(id)}`)
}

/** Upload path of a finding's photos (images only, optional form field phase). */
export function conditionFindingPhotosPath(findingId: number): string {
  return `/condition-findings/${String(findingId)}/attachments`
}

/** Makes a planned repair project from a finding; needs repairs.write on the vehicle too. */
export function createRepairFromFinding(findingId: number): Promise<{ repair: Repair; finding: ConditionFinding }> {
  return api.post<{ repair: Repair; finding: ConditionFinding }>(`/condition-findings/${String(findingId)}/repair`, {})
}

/** A vehicle's damage marks, newest first (API level 38). */
export function listDamageMarks(vehicleId: number): Promise<DamageMark[]> {
  return api.get<{ items: DamageMark[] }>(`/vehicles/${String(vehicleId)}/damage-marks`).then((r) => r.items)
}

export function getDamageMark(id: number): Promise<DamageMark> {
  return api.get<{ damage_mark: DamageMark }>(`/damage-marks/${String(id)}`).then((r) => r.damage_mark)
}

export function createDamageMark(vehicleId: number, body: DamageMarkInput): Promise<DamageMark> {
  return api.post<{ damage_mark: DamageMark }>(`/vehicles/${String(vehicleId)}/damage-marks`, body).then((r) => r.damage_mark)
}

/** Replaces all fields of a mark; photos stay. */
export function updateDamageMark(id: number, body: DamageMarkInput): Promise<DamageMark> {
  return api.put<{ damage_mark: DamageMark }>(`/damage-marks/${String(id)}`, body).then((r) => r.damage_mark)
}

export function deleteDamageMark(id: number): Promise<void> {
  return api.del(`/damage-marks/${String(id)}`)
}

/** Upload path of a mark's photos (images only). */
export function damageMarkPhotosPath(markId: number): string {
  return `/damage-marks/${String(markId)}/attachments`
}

/** The findings of all of a vehicle's condition reports, newest report first. */
export function listConditionFindings(vehicleId: number): Promise<ConditionFindingRef[]> {
  return api.get<{ items: ConditionFindingRef[] }>(`/vehicles/${String(vehicleId)}/condition-findings`).then((r) => r.items)
}

/** Switches inspections for a vehicle; needs inspection_tracking.manage (API level 37). */
export function setInspectionTracking(vehicleId: number, enabled: boolean): Promise<{ vehicle: Vehicle }> {
  return api.put<{ vehicle: Vehicle }>(`/vehicles/${String(vehicleId)}/inspection-tracking`, { enabled })
}

/** A vehicle's inspection types by name, each with its latest next due date. */
export function listInspectionTypes(vehicleId: number): Promise<InspectionType[]> {
  return api.get<{ inspection_types: InspectionType[] }>(`/vehicles/${String(vehicleId)}/inspection-types`).then((r) => r.inspection_types)
}

export function createInspectionType(vehicleId: number, body: InspectionTypeInput): Promise<InspectionType> {
  return api.post<{ inspection_type: InspectionType }>(`/vehicles/${String(vehicleId)}/inspection-types`, body).then((r) => r.inspection_type)
}

export function updateInspectionType(id: number, body: InspectionTypeInput): Promise<InspectionType> {
  return api.put<{ inspection_type: InspectionType }>(`/inspection-types/${String(id)}`, body).then((r) => r.inspection_type)
}

/** Deletes the type with its inspections, their files and its reminder. */
export function deleteInspectionType(id: number): Promise<void> {
  return api.del(`/inspection-types/${String(id)}`)
}

/** A vehicle's inspections of all types, newest first. */
export function listInspections(vehicleId: number): Promise<Inspection[]> {
  return api.get<{ inspections: Inspection[] }>(`/vehicles/${String(vehicleId)}/inspections`).then((r) => r.inspections)
}

export function getInspection(id: number): Promise<Inspection> {
  return api.get<{ inspection: Inspection }>(`/inspections/${String(id)}`).then((r) => r.inspection)
}

export function createInspection(vehicleId: number, body: InspectionInput): Promise<Inspection> {
  return api.post<{ inspection: Inspection }>(`/vehicles/${String(vehicleId)}/inspections`, body).then((r) => r.inspection)
}

/** Replaces every field; next_due_date null clears it. */
export function updateInspection(id: number, body: InspectionInput): Promise<Inspection> {
  return api.put<{ inspection: Inspection }>(`/inspections/${String(id)}`, body).then((r) => r.inspection)
}

export function deleteInspection(id: number): Promise<void> {
  return api.del(`/inspections/${String(id)}`)
}

/** Upload path of an inspection's files (PDFs and images). */
export function inspectionFilesPath(id: number): string {
  return `/inspections/${String(id)}/attachments`
}

/** Makes a planned repair project from a defect; needs repairs.write on the vehicle too. */
export function createRepairFromDefect(defectId: number): Promise<{ repair: Repair; inspection: Inspection }> {
  return api.post<{ repair: Repair; inspection: Inspection }>(`/inspection-defects/${String(defectId)}/repair`, {})
}
