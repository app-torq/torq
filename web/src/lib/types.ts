// API types mirroring contracts/rest-api.md.

/** A language code: one of `languages` in `i18n/index.ts`. */
export type Locale = string
import type { DisplacementUnit, DistanceUnit, FuelEconomyUnit, LengthUnit, PowerUnit, PressureUnit, QuantityUnit, TorqueUnit, VolumeUnit } from './units'

export type { DisplacementUnit, DistanceUnit, FuelEconomyUnit, LengthUnit, PowerUnit, PressureUnit, QuantityUnit, TorqueUnit, VolumeUnit }
export type DateFormat = 'DD.MM.YYYY' | 'YYYY-MM-DD' | 'MM/DD/YYYY'
export type NumberFormat = 'point' | 'comma'
export type TimeFormat = '24h' | '12h'
/** How project priorities are shown. */
export type PriorityDisplay = 'both' | 'color' | 'name'
/** admin for the Administrator role, member for every other (older clients). */
export type LegacyRole = 'admin' | 'member'

/**
 * A permission key. Per-vehicle keys apply to vehicles the user may edit,
 * garage keys everywhere; the list can grow, so unknown keys are possible.
 */
export type Permission =
  | 'vehicles.edit' | 'vehicles.delete' | 'specs.edit' | 'service_logs.write' | 'service_logs.delete'
  | 'reminders.write' | 'repairs.write' | 'repairs.delete' | 'accessories.write' | 'accessories.delete'
  | 'tyres.write' | 'tyres.delete' | 'fuel.write' | 'fuel.delete' | 'fuel_logging.manage' | 'library.write' | 'library.delete'
  | 'condition_reports.write' | 'condition_reports.delete' | 'inspections.write' | 'inspections.delete' | 'inspection_tracking.manage'
  | 'shares.manage' | 'vehicle_access.share' | 'history.export'
  | 'vehicles.create' | 'categories.manage' | 'repair_lists.manage' | 'library.manage' | 'tools.write' | 'tools.delete' | 'catalog.update'
  | 'costs.view' | 'service_logs.view' | 'repairs.view' | 'accessories.view' | 'tyres.view' | 'fuel.view' | 'reminders.view' | 'reports.view'
  | 'condition_reports.view' | 'inspections.view'
  | 'attachments.view' | 'library.view' | 'tools.view' | 'notes.view' | 'vehicle_ids.view'

export type RoleBuiltinKey = 'admin' | 'member' | 'viewer'

/** A role: a named set of permissions and the vehicles its users see. */
export interface Role {
  id: number
  /** custom_name, or the built-in name in the caller's language. */
  name: string
  custom_name: string | null
  builtin_key: RoleBuiltinKey | null
  description: string
  /** True: every vehicle; false: only vehicles assigned to the user. */
  all_vehicles: boolean
  permissions: Permission[]
  user_count: number
  /** The role's users must have a second factor. */
  require_mfa: boolean
}

export interface Passkey {
  id: number
  name: string
  /** Verifies its user, so it can sign in without a password. */
  user_verified: boolean
  created_at: string
  last_used_at: string | null
}

/** The signed-in user's second factors (GET /me/mfa). */
export interface MfaStatus {
  totp: boolean
  recovery_codes_left: number
  passkeys: Passkey[]
  required: boolean
  passkeys_available: boolean
}

export type MfaMethod = 'totp' | 'recovery_code' | 'passkey'

export interface PermissionInfo {
  key: Permission
  /** view: what the user sees on every visible vehicle (API level 12). */
  scope: 'vehicle' | 'garage' | 'view'
}

export type AccessLevel = 'view' | 'edit'

/** How an assignment came about (API level 13). */
export type AssignmentOrigin = 'admin' | 'created' | 'shared'

export interface UserRef {
  user_id: number
  username: string
  display_name: string
}

export interface VehicleAssignment {
  vehicle_id: number
  level: AccessLevel
  /** Read only; the server ignores it on save. */
  origin?: AssignmentOrigin
  /** Who shared the vehicle, for origin shared. */
  granted_by?: UserRef | null
}

/** A user the signed-in user shared a vehicle with. */
export interface SharedWith {
  user_id: number
  username: string
  display_name: string
  level: AccessLevel
  created_at: string
}

/** A user who can see a vehicle, and how (admin overview). */
export interface VehicleUser {
  user_id: number
  username: string
  display_name: string
  role_id: number
  role_name: string
  via: 'role' | 'assignment'
  level: AccessLevel
  /** null via role (API level 13). */
  origin?: AssignmentOrigin | null
  granted_by?: UserRef | null
}

/** Format and unit preferences; also the instance defaults for new users. */
export interface Formats {
  date_format: DateFormat
  number_format: NumberFormat
  time_format: TimeFormat
  currency_code: string
  power_unit: PowerUnit
  /** For new vehicles and distances not tied to a vehicle. */
  distance_unit: DistanceUnit
  volume_unit: VolumeUnit
  torque_unit: TorqueUnit
  pressure_unit: PressureUnit
  displacement_unit: DisplacementUnit
  /** Valve clearance, spark plug gap and sag; always sent in mm (API level 22). */
  length_unit: LengthUnit
  /**
   * How fuel economy is shown; computed from km and mL (API level 35).
   * Absent from older servers, which means l_per_100km. In the instance
   * settings this is the default for new users.
   */
  fuel_economy_unit?: FuelEconomyUnit
}

export interface User extends Formats {
  id: number
  username: string
  display_name: string
  role: LegacyRole
  role_id: number
  role_name: string
  role_builtin_key: RoleBuiltinKey | null
  /** Assigned vehicles (admin user list only). */
  vehicle_count?: number
  /** The signed-in user's granted permissions (me, login, setup only). */
  permissions?: Permission[]
  /** Whether the signed-in user sees every vehicle (me, login, setup only). */
  all_vehicles?: boolean
  /** The user has a second factor. */
  mfa_enabled: boolean
  /** An administrator requires a second factor for this user. */
  mfa_required: boolean
  /** The signed-in user must set up a second factor before anything else (me, login, setup only). */
  mfa_setup_required?: boolean
  locale: Locale
  currency_symbol: string | null
  priority_display: PriorityDisplay
  /** Tags a project card shows before "+ n more"; 0 shows all. */
  card_tag_limit: number
  disabled: boolean
  /** Address for notification mail, empty when unset (#55, API level 16). */
  email: string
  /** The address may be used for password reset (#60, API level 17). */
  email_confirmed: boolean
  /** Set while an invitation isn't accepted yet; username is empty until then (#61, API level 18). */
  invitation?: Invitation
  /** The single sign-on link, null without one (#46, API level 20). */
  oidc: OidcLink | null
  /** The account has a password; accounts created through single sign-on have none (API level 20). */
  has_password: boolean
}

/** An account's link to the single sign-on provider (#46). */
export interface OidcLink {
  /** The provider's email address or username for the identity. */
  label: string
  linked_at: string
  last_login_at: string | null
}

/** A pending invitation by email (#61). */
export interface Invitation {
  sent_at: string
  expires_at: string
  expired: boolean
  invited_by: { user_id: number; username: string; display_name: string } | null
}

export interface InstanceInfo {
  /** API level; raised with every release that adds to the API. */
  api_version: number
  max_upload_mb: number
  version: string
  demo_mode: boolean
  /** Sign-in can return a bearer token for apps. */
  token_auth: boolean
  /** The web spec lookup is configured (GEMINI_API_KEY). */
  spec_autofill: boolean
  branding: Branding
  /** Vehicles can be shared by public link on this server. */
  public_links: boolean
  /** Passkeys work on this server (it needs TORQ_BASE_URL). */
  passkeys: boolean
  /** Legal links to show on every page; null when off (#59, API level 14). */
  legal: LegalLinks | null
  /** Users can get notification mail: a mail server is set up and switched on (#55, API level 16). */
  email_available: boolean
  /** "Forgot password?" works: email on, TORQ_BASE_URL set, allowed (#60, API level 17). */
  password_reset: boolean
  /** Administrators can invite by email: email on and TORQ_BASE_URL set (#61, API level 18). */
  invitations: boolean
  /** Users can confirm their own address by link: email on and TORQ_BASE_URL set; reminder mail needs a confirmed address (API level 33). */
  email_confirmation: boolean
  /** The single sign-on provider, null when none is configured (#46, API level 20); label null means the default text. */
  oidc: { label: string | null } | null
  /** False when only administrators may sign in with a password or passkey (API level 20). */
  local_sign_in: boolean
  /** Notes and long text fields render basic Markdown (TORQ_MARKDOWN, #147); they are stored raw either way. */
  markdown: boolean
  /** Upload limit per reference library PDF in MB; 0 when library uploads are off (#170, API level 34). */
  library_max_upload_mb: number
  /** Pages without text in library documents get text recognition (OCR) on this server (API level 34). */
  ocr: boolean
  /** The library's WebDAV import, null when off; label names the service (API level 34). */
  webdav: { label: string } | null
}

/** One extra footer link, label as entered. */
export interface LegalLink {
  label: string
  url: string
}

/** The legal notice and privacy links every visitor sees. */
export interface LegalLinks {
  legal_notice_url: string | null
  privacy_policy_url: string | null
  links: LegalLink[]
}

/** The legal links as the administrator entered them; '' when unset. */
export interface LegalSettings {
  enabled: boolean
  legal_notice_url: string
  privacy_policy_url: string
  links: LegalLink[]
}

/** A vehicle's public read-only link (#38). */
export interface Share {
  token: string
  /** "/s/<token>"; the app prefixes its own address. */
  path: string
  include_costs: boolean
  include_license_plate: boolean
  include_vin: boolean
  /** Accessories are shown on the link, without costs (#56). */
  include_accessories: boolean
  /** Tyre sets and swap history are shown on the link (#104). */
  include_tyres: boolean
  /** Completed repair projects are shown on the link, without notes or steps (#152). */
  include_repairs: boolean
  /** Repair projects show their symptom and root cause; only while include_repairs is on (#152). */
  include_repair_diagnosis: boolean
  /** The vehicle photo is shown on the link (#153). */
  include_photo: boolean
  created_at: string
  last_opened_at: string | null
}

/** One active link in the administrators' list (no token). */
export interface ShareListItem {
  vehicle_id: number
  vehicle_name: string
  archived: boolean
  created_at: string
  created_by_name: string | null
  last_opened_at: string | null
}

/** What a share link shows to anyone who has it. */
export interface PublicVehicleRecord {
  /** Only for signed-in visitors. */
  vehicle_id?: number
  vehicle: {
    vehicle_type: VehicleType
    make: string
    model: string
    chassis_code: string
    model_year: number | null
    engine_code: string
    hsn: string | null
    tsn: string | null
    displacement_cc: number | null
    power_kw: number | null
    power_w: number | null
    fuel_type: FuelType | null
    has_odometer: boolean
    current_odometer_km: number
    odometer_unit: DistanceUnit
    displacement_unit: DisplacementUnit | null
    power_unit: PowerUnit | null
    hour_meters: HourMeter[]
    license_plate: string | null
    vin: string | null
    /** Same-origin address of the shared photo (JPEG); null when not shared or there is none (#153). */
    photo_url: string | null
  }
  /** Empty unless the owner included accessories. */
  accessories: {
    name: string
    manufacturer: string
    model: string
    part_number: string
    installed_on: string
    removed_on: string | null
    warranty_until: string | null
    installed_odometer_km: number | null
    installed_hours: MeterReading | null
  }[]
  /** Empty unless the owner included tyres. */
  tyre_sets?: PublicTyreSet[]
  /** Empty unless the owner included tyres. */
  tyre_swaps?: PublicTyreSwap[]
  /** Null when none is recorded or the owner left tyres out; older servers leave it out (API level 38). */
  spare_wheel?: PublicSpareWheel | null
  service_logs: {
    service_date: string
    odometer_km: number
    odometer_recorded: boolean
    meter_readings: MeterReading[]
    items: {
      category: string
      /** Tells items of one category apart; empty when none (API level 39). */
      name: string
      brand: string
      specification: string
      quantity_ml: number | null
      quantity_unit: QuantityUnit | null
      oem_part_number: string
      aftermarket_part_number: string
      cost_cents: number | null
      axle?: ServiceItemAxle | null
    }[]
    extra_cost_cents: number | null
    extra_cost_label: string
    total_cents: number | null
  }[]
  /** Completed repair projects; empty unless the owner included them (#152). */
  repairs: PublicRepair[]
  reminders: {
    name: string
    state: 'upcoming' | 'due_soon' | 'overdue'
    trigger: string | null
    next_due_date: string | null
    next_due_km: number | null
    next_due_hours: number | null
    remaining_days: number | null
    remaining_km: number | null
    remaining_hours: number | null
    hour_meter: string | null
  }[]
  specs: Record<string, string | number | null>
  spec_entries: { label: string; value: string }[]
  formats: Formats
  branding: { name: string; logo_url: string | null }
}

/** Contact details for the printed history; empty strings when not set. */
export interface Contact {
  address: string
  phone: string
  email: string
  website: string
}

/** Instance name and logo set by an admin. */
export interface Branding {
  /** Empty when not set. */
  name: string
  /** Versioned logo URL, null without a logo. */
  logo_url: string | null
  /** Only for signed-in users. */
  contact?: Contact
}

/** GET /instance, which needs no sign-in. */
export interface ServerInfo extends InstanceInfo {
  setup_required: boolean
}

/** One of the signed-in user's sessions in the Devices list. */
export interface Session {
  id: number
  /** Set by apps at sign-in; empty for browsers. */
  device_name: string
  /** Product names parsed from the user agent, empty when unknown. */
  browser: string
  os: string
  created_at: string
  last_seen_at: string
  ip: string
  current: boolean
  /** oidc for sign-ins through the single sign-on provider (API level 20). */
  sign_in_method: 'local' | 'oidc'
}

/** POST /me/device-link: a pairing code for the mobile app (API level 30). */
export interface DeviceLink {
  code: string
  expires_at: string
  /** The server address the app connects to. */
  server: string
  /** The QR code payload: torq://pair?server=…&code=…. */
  url: string
}

export type APITokenScope = 'readings:write' | 'reminders:read' | 'vehicles:read'

/** A user's scoped automation token without its secret (#105). */
export interface APIToken {
  id: number
  name: string
  prefix: string
  scopes: APITokenScope[]
  all_vehicles: boolean
  vehicle_ids: number[]
  expires_at: string | null
  created_at: string
  last_used_at: string | null
  last_used_ip: string
}

export interface CreateAPITokenInput {
  name: string
  scopes: APITokenScope[]
  all_vehicles: boolean
  vehicle_ids: number[]
  expires_at?: string
}

export interface CreatedAPIToken {
  api_token: APIToken
  token: string
}

export interface MeResponse {
  user: User
  instance: InstanceInfo
}

export interface ReminderCounts {
  due_soon: number
  overdue: number
}

export const FUEL_TYPES = ['diesel', 'petrol', 'hybrid', 'electric', 'lpg', 'cng', 'other'] as const
export type FuelType = (typeof FUEL_TYPES)[number]

/** Vehicle types; the API may add more, which the app treats like a car. */
export type VehicleType = 'car' | 'van' | 'motorcycle'
export const VEHICLE_TYPES: readonly VehicleType[] = ['car', 'van', 'motorcycle']

/** The type to show for a vehicle: a type this app doesn't know yet counts as a car. */
export function knownVehicleType(type: string | undefined): VehicleType {
  return VEHICLE_TYPES.find((known) => known === type) ?? 'car'
}

export interface Vehicle {
  id: number
  vehicle_type: VehicleType
  make: string
  model: string
  chassis_code: string
  model_year: number | null
  engine_code: string
  vin: string | null
  license_plate: string | null
  hsn: string | null
  tsn: string | null
  displacement_cc: number | null
  /** Whole kW; power_w is the precise value. */
  power_kw: number | null
  power_w: number | null
  fuel_type: FuelType | null
  current_odometer_km: number
  /** How the odometer reads; distances are always sent in km. */
  odometer_unit: DistanceUnit
  /** false: tracked by hours only; current_odometer_km is then 0 and means nothing. */
  has_odometer: boolean
  /** At most one for now. */
  hour_meters: HourMeter[]
  /** Display units for this vehicle; null follows the user's preference. */
  displacement_unit: DisplacementUnit | null
  power_unit: PowerUnit | null
  avatar_url: string | null
  archived: boolean
  reminder_counts: ReminderCounts
  created_at: string
  updated_at: string
  /** The signed-in user's per-vehicle permissions on it; empty when read only. */
  permissions: Permission[]
  /** Who shared the vehicle with the signed-in user, if another user did (API level 13). */
  shared_by?: { display_name: string } | null
  /** Fill-ups are logged for it and the Fuel tab is shown (API level 35); changed via PUT /vehicles/{id}/fuel-logging. */
  fuel_logging?: boolean
  /** Inspections are recorded for it and the Inspections tab is shown (API level 37); changed via PUT /vehicles/{id}/inspection-tracking. */
  inspection_tracking?: boolean
  /** The sale while the vehicle is sold, else null (API level 40); set via PUT /vehicles/{id}/sale, cleared on restore. */
  sale?: VehicleSale | null
}

/** A sold vehicle's sale (API level 40). */
export interface VehicleSale {
  /** YYYY-MM-DD. */
  sold_on: string
  /** null for vehicles without an odometer when none was given. */
  odometer_km: number | null
  /** null when none was given or the user doesn't see costs. */
  price_cents: number | null
}

/** A file that can go into a vehicle's handover package (API level 40). */
export interface HandoverDocument {
  /** attachment or library: which id list it goes into. */
  kind: string
  id: number
  /** service_logs, repairs, inspections, specs, accessories, tyres or library. */
  section: string
  /** Empty when there is none. */
  entry_title: string
  /** YYYY-MM-DD or null. */
  entry_date: string | null
  file_name: string
  mime_type: string
  size_bytes: number
}

export interface KbaVariant {
  make: string
  /** Empty when the KBA entry names only the brand. */
  model: string
  trade_name: string
  generation: string
  engine_code: string
  displacement_cc: number | null
  power_kw: number | null
  fuel_type: FuelType | null
  /** EU body code such as "AA" or "AC"; empty when unknown. */
  body_code: string
  year_from: number | null
  match: 'unique' | 'none'
}

export interface CatalogModel {
  name: string
  year_from: number | null
  year_to: number | null
}

export const CATALOG_BODIES = ['sedan', 'hatchback', 'estate', 'coupe', 'cabriolet', 'roadster', 'sportback'] as const
export type CatalogBody = (typeof CATALOG_BODIES)[number]

export interface CatalogGeneration extends CatalogModel {
  /** Chassis code ("W203") or descriptor with years; body is set for chassis codes when all variants share it. */
  body: CatalogBody | ''
}

export interface CatalogEngine {
  name: string
  engine_code: string
  displacement_cc: number | null
  power_kw: number | null
  fuel_type: FuelType | null
  /** Generation years for cars; years of first registration of a van or motorcycle version. */
  year_from: number | null
  year_to: number | null
}

export interface CatalogDataset {
  id: string
  name: string
  publisher: string
  uri: string
  stand?: string
  retrieved: string
  commit?: string
  license: string
  license_id: string
  license_url: string
  /** Verbatim attribution text required by the license; never translated. */
  attribution: string
  modified: boolean
}

export type CatalogUpdateState = 'idle' | 'running' | 'succeeded' | 'unchanged' | 'failed'

export interface CatalogUpdate {
  /** Online updates are allowed on this server (TORQ_CATALOG_ONLINE_UPDATES). */
  enabled: boolean
  state: CatalogUpdateState
  started_at: string | null
  finished_at: string | null
  error: string | null
}

export interface CatalogMeta {
  imported_at: string | null
  /** Bundled with this release, or fetched by an online update. */
  source: 'bundled' | 'online'
  datasets: CatalogDataset[]
  counts: { kba: number; vehicles: number; motorcycles: number; vans?: number }
  update: CatalogUpdate
}

export type ReadingSource = 'initial' | 'quick_update' | 'service_log' | 'repair_completion' | 'reminder_done' | 'fuel_fill_up' | 'condition_report' | 'inspection'

/** Links and, while corrections are marked (#80), the correction trail of a reading. */
interface ReadingTrail {
  service_log_id?: number
  repair_log_id?: number
  /** The fill-up that recorded the reading (API level 35). */
  fuel_fill_up_id?: number
  /** The condition report or inspection that recorded the reading (API level 37, odometer readings only). */
  condition_report_id?: number
  inspection_id?: number
  original_reading_date?: string
  corrected_at?: string
  deleted_at?: string
}

export interface OdometerReading extends ReadingTrail {
  id: number
  reading_date: string
  odometer_km: number
  source: ReadingSource
  /** The next older reading that isn't deleted; absent for the first and for deleted ones (API level 41). */
  previous_odometer_km?: number
  /** Shown with notes.view (#80). */
  note?: string
  original_odometer_km?: number
}

export interface VehicleSpecs {
  engine_oil_viscosity: string
  engine_oil_spec: string
  engine_oil_capacity_ml: number | null
  transmission_fluid_spec: string
  transmission_fluid_capacity_ml: number | null
  differential_fluid_spec: string
  differential_fluid_capacity_ml: number | null
  brake_fluid_spec: string
  brake_fluid_capacity_ml: number | null
  coolant_spec: string
  coolant_capacity_ml: number | null
  wheel_lug_torque_nm: number | null
  tire_pressure_front_bar: number | null
  tire_pressure_rear_bar: number | null
  /** Upper end of a tyre pressure range (normal to full load); null for a single value. */
  tire_pressure_front_max_bar: number | null
  tire_pressure_rear_max_bar: number | null
  /** Provenance per field, keyed like the fields (group fields without their group); none: entered by hand. */
  meta: Partial<Record<SpecMetaKey, SpecMeta>>
  motorcycle: MotorcycleSpecs
  /** Tyre sizes, spark plugs and oil filter, for every vehicle type (API level 22). */
  parts: PartsSpecs
  /** Suspension setup, shown for motorcycles (API level 22). */
  suspension: SuspensionSpecs
}

export interface PartsSpecs {
  /** Free text such as "120/70 ZR17 58W". */
  tire_size_front: string
  tire_size_rear: string
  spark_plug_type: string
  /** Electrode gap in mm; the max is the optional upper end of a range. */
  spark_plug_gap_min_mm: number | null
  spark_plug_gap_max_mm: number | null
  spark_plug_count: number | null
  oil_filter_part_number: string
}

export interface SuspensionSpecs {
  /** Free text: turns, clicks, positions or mm. */
  preload_front: string
  preload_rear: string
  /** Clicks out from fully closed. */
  compression_front_clicks: number | null
  compression_rear_clicks: number | null
  rebound_front_clicks: number | null
  rebound_rear_clicks: number | null
  /** Rider sag in mm. */
  sag_front_mm: number | null
  sag_rear_mm: number | null
}

export type FinalDrive = 'chain' | 'belt' | 'shaft'
export const FINAL_DRIVES: readonly FinalDrive[] = ['chain', 'belt', 'shaft']

/** Motorcycle fields of the spec sheet, kept for every vehicle type. */
export interface MotorcycleSpecs {
  final_drive: FinalDrive | null
  sprocket_front_teeth: number | null
  sprocket_rear_teeth: number | null
  /** Free text such as "525" or "520 X-ring". */
  chain_size: string
  chain_links: number | null
  fork_oil_spec: string
  /** Per fork leg. */
  fork_oil_capacity_ml: number | null
  /** Valve clearances in mm; the max is the optional upper end of a range. */
  valve_clearance_intake_min_mm: number | null
  valve_clearance_intake_max_mm: number | null
  valve_clearance_exhaust_min_mm: number | null
  valve_clearance_exhaust_max_mm: number | null
}

export type MotoFieldKey = keyof MotorcycleSpecs
export type PartsFieldKey = keyof PartsSpecs
export type SuspensionFieldKey = keyof SuspensionSpecs
/** Fields of the nested spec groups. */
export type GroupFieldKey = MotoFieldKey | PartsFieldKey | SuspensionFieldKey

export const SPEC_FIELD_KEYS = [
  'engine_oil_viscosity', 'engine_oil_spec', 'engine_oil_capacity_ml',
  'transmission_fluid_spec', 'transmission_fluid_capacity_ml',
  'differential_fluid_spec', 'differential_fluid_capacity_ml',
  'brake_fluid_spec', 'brake_fluid_capacity_ml',
  'coolant_spec', 'coolant_capacity_ml',
  'wheel_lug_torque_nm', 'tire_pressure_front_bar', 'tire_pressure_rear_bar',
  'tire_pressure_front_max_bar', 'tire_pressure_rear_max_bar',
] as const
export type SpecFieldKey = (typeof SPEC_FIELD_KEYS)[number]
/** Keys of spec provenance: top-level and group fields. */
export type SpecMetaKey = SpecFieldKey | GroupFieldKey

/** Where a spec value came from: the web auto-fill (is_auto) or a manual adjustment of it. */
export interface SpecMeta {
  is_auto: boolean
  source_url?: string
  source_name?: string
}

/**
 * One field of POST /vehicles/{id}/autofill-specs; capacities are keyed
 * *_capacity_l and given in litres, except fork oil (fork_oil_capacity_ml, mL).
 */
export interface AutofillValue {
  value: string | number | null
  /** Upper end of a range (tyre pressure, clearance, gap); absent or null for a single value. */
  value_max?: number | null
  source_url: string | null
  source_name: string | null
}

export interface Attachment {
  id: number
  original_name: string
  mime_type: string
  size_bytes: number
  caption: string
  url: string
  work_log_entry_id?: number | null
  /** before or after, on condition report finding photos only (API level 37). */
  phase?: AttachmentPhase | null
  created_at: string
}

export type AttachmentPhase = 'before' | 'after'

export interface SpecEntry {
  id: number
  label: string
  value: string
  sort_order: number
  attachments: Attachment[]
}

export interface ListResponse<T> {
  items: T[]
  total: number
}

export function vehicleName(v: Pick<Vehicle, 'make' | 'model'>): string {
  return `${v.make} ${v.model}`
}

export type CostType = 'parts' | 'fluids'

export interface ServiceCategory {
  id: number
  builtin_key: string | null
  custom_name: string | null
  is_fluid: boolean
  default_interval_km: number | null
  default_interval_months: number | null
  archived: boolean
  /** Set when a built-in only applies to one vehicle type ('car' includes vans); null for all types and for custom categories. */
  vehicle_type: VehicleType | null
}

export type ServiceItemAxle = 'both' | 'front' | 'rear'

export interface ServiceItem {
  id: number
  category_id: number
  /** Tells items of one category in an entry apart; empty when none (API level 39). */
  name: string
  brand: string
  specification: string
  quantity_ml: number | null
  quantity_unit: QuantityUnit | null
  oem_part_number: string
  aftermarket_part_number: string
  cost_cents: number | null
  cost_type: CostType
  axle?: ServiceItemAxle | null
}

/** The part fields of a service item that can prefill a new one. */
export interface ServiceItemParts {
  brand: string
  specification: string
  quantity_ml: number | null
  quantity_unit: QuantityUnit | null
  oem_part_number: string
  aftermarket_part_number: string
}

/** The parts of the most recent entry with an item in a category. */
export interface ServiceItemLast extends ServiceItemParts {
  service_log_id: number
  service_date: string
  odometer_km: number
  odometer_recorded: boolean
  axle: ServiceItemAxle | null
  /** The item's name; empty when none (API level 39). */
  name: string
}

/** Prefill sources for one category of a vehicle; plan is always null for now. */
export interface ServiceItemDefaults {
  service_category_id: number
  plan: ServiceItemParts | null
  /** The most recent item of any axle. */
  last: ServiceItemLast | null
  /** The most recent item per axle; an item without an axle counts for every axle. */
  last_by_axle: { front: ServiceItemLast | null; rear: ServiceItemLast | null; both: ServiceItemLast | null }
  /** The most recent item per distinct name (case-insensitive), newest first; unnamed items are left out (API level 39). */
  last_by_name: ServiceItemLast[]
}

export interface ServiceLog {
  id: number
  vehicle_id: number
  service_date: string
  /** 0 and meaningless when odometer_recorded is false (vehicle without an odometer). */
  odometer_km: number
  odometer_recorded: boolean
  meter_readings: MeterReading[]
  notes: string
  extra_cost_cents: number
  extra_cost_label: string
  items: ServiceItem[]
  total_cents: number
  attachments?: Attachment[]
  created_at: string
  updated_at: string
}

export type ReminderState = 'upcoming' | 'due_soon' | 'overdue'

export interface Reminder {
  id: number
  vehicle_id: number
  service_category_id: number | null
  /** Set on the reminder kept by an inspection type (API level 37): it can't be edited, deleted or marked done, only paused. */
  inspection_type_id?: number | null
  title: string
  interval_km: number | null
  interval_months: number | null
  interval_days: number | null
  lead_km: number | null
  lead_days: number | null
  start_date: string
  start_odometer_km: number
  /** Never done or unknown: due at the start point until the work is logged. */
  last_done_unknown: boolean
  /** hours is null for reminders without an hour meter. */
  baseline: { date: string; odometer_km: number; hours: number | null; source: 'service_log' | 'mark_done' | 'start' | 'unknown' | 'inspection' }
  next_due_km: number | null
  next_due_date: string | null
  remaining_km: number | null
  remaining_days: number | null
  state: ReminderState
  state_trigger: 'km' | 'time' | 'hours' | null
  paused: boolean
  /** The hour meter of an hours interval; null without one. */
  hour_meter_id: number | null
  interval_hours: number | null
  lead_hours: number | null
  start_hours: number | null
  last_done_hours: number | null
  next_due_hours: number | null
  /** Negative when overdue. */
  remaining_hours: number | null
}

/** The vehicle's reminder for a service plan item's category. */
export interface PlanReminder {
  id: number
  interval_km: number | null
  interval_months: number | null
  interval_days: number | null
  interval_hours: number | null
  paused: boolean
}

/** One item of a vehicle's service plan: the owner's manual interval for a category (API level 22). */
export interface ServicePlanItem {
  id: number
  service_category_id: number
  interval_km: number | null
  interval_months: number | null
  interval_hours: number | null
  note: string
  /** false when the category is archived or meant for another vehicle type. */
  category_applies: boolean
  reminder: PlanReminder | null
  /** Parts filled into new service entries of this category; null when none. */
  parts: ServiceItemParts | null
  /** The latest service entry with this category; null when never done (API level 30). */
  last_done: ServicePlanLastDone | null
  /** Next due point counted from last_done; null when it can't be counted (API level 30). */
  next_due: ServicePlanNextDue | null
}

export interface ServicePlanLastDone {
  service_log_id: number
  date: string
  odometer_km: number | null
  /** Reading of the vehicle's first hour meter. */
  hours: number | null
}

/** Remaining values are negative when overdue; the state list can grow. */
export interface ServicePlanNextDue {
  odometer_km: number | null
  date: string | null
  hours: number | null
  remaining_km: number | null
  remaining_days: number | null
  remaining_hours: number | null
  state: ReminderState | (string & {})
}

export interface ServicePlan {
  items: ServicePlanItem[]
}

export interface ServicePlanItemInput {
  service_category_id: number
  interval_km: number | null
  interval_months: number | null
  interval_hours: number | null
  note: string
  /** Absent keeps the stored parts, null clears them. */
  parts?: ServiceItemParts | null
}

/** Why "Create reminders" skipped a plan item; the list can grow. */
export type PlanSkipReason = 'exists' | 'category_unavailable' | 'no_odometer' | 'no_hour_meter' | (string & {})

export interface PlanReminderResult {
  created: Reminder[]
  skipped: { service_category_id: number; reason: PlanSkipReason; paused: boolean }[]
}

/** POST /vehicles/{id}/autofill-service-plan: suggestions keyed by service_category_id. */
export interface ServicePlanAutofill {
  items: Record<string, {
    interval_km: number | null
    interval_months: number | null
    interval_hours: number | null
    source_url: string | null
    source_name: string | null
  }>
}

export type RepairStatus = 'planned' | 'in_progress' | 'waiting_on_parts' | 'completed'
export type PartStatus = 'needed' | 'ordered' | 'in_stock' | 'installed'

export interface RepairSummary {
  id: number
  vehicle_id: number
  title: string
  status: RepairStatus
  /** null: no priority. */
  priority_id: number | null
  started_on: string | null
  completed_on: string | null
  completion_odometer_km: number | null
  /** false when completed on a vehicle without an odometer; completion_odometer_km is then 0. */
  completion_odometer_recorded: boolean
  completion_meter_readings: MeterReading[]
  fault_codes: string[]
  /** Tag names, sorted by name. */
  tags: string[]
  parts_total_cents: number
  part_status_counts: Record<PartStatus, number>
  total_minutes: number
  updated_at: string
}

/** A project priority of the garage, in list order. */
export interface RepairPriority {
  id: number
  /** urgent, high, normal or low for the built-ins; shown translated unless renamed. */
  builtin_key: string | null
  custom_name: string | null
  color: string
  sort_order: number
  is_default: boolean
  project_count: number
}

/** An hour meter counting operating hours, next to the odometer or instead of it. */
export interface HourMeter {
  id: number
  name: string
  /** Hours with at most one decimal. */
  current_hours: number
}

/** Hours recorded on a service entry, repair completion or reminder completion. */
export interface MeterReading {
  hour_meter_id: number
  hours: number
}

export interface HourMeterReading extends ReadingTrail {
  id: number
  reading_date: string
  hours: number
  source: ReadingSource
  /** The next older reading that isn't deleted; absent for the first and for deleted ones (API level 41). */
  previous_hours?: number
  created_at: string
  /** Shown with notes.view (#80). */
  note?: string
  original_hours?: number
}

/** A tag of the garage's shared tag list. */
export interface RepairTag {
  id: number
  name: string
  project_count: number
}

export interface TorqueSpec {
  label: string
  value_nm: number
  note: string
}

export interface RepairPart {
  id: number
  name: string
  oem_part_number: string
  aftermarket_brand: string
  aftermarket_part_number: string
  supplier_url: string
  quantity: number
  unit_cost_cents: number | null
  line_total_cents: number
  cost_type: CostType
  status: PartStatus
  sort_order: number
}

export interface RepairWorkLogEntry {
  id: number
  repair_log_id: number
  logged_on: string
  note: string
  duration_minutes: number | null
  created_at: string
  updated_at: string
}

export interface Repair extends RepairSummary {
  symptom: string
  root_cause: string
  procedure_notes: string
  special_tools: string
  torque_specs: TorqueSpec[]
  parts: RepairPart[]
  work_log: RepairWorkLogEntry[]
  attachments: Attachment[]
  /** Inventory tools the project needs (API level 36); empty without tools.view. */
  tools: ToolSummary[]
  /** The record the project was made from (API level 37); null or missing when none or not visible. */
  origin?: RepairOrigin | null
  created_at: string
}

/** Where a repair project came from: a condition report finding or an inspection defect. */
export type RepairOrigin =
  | { kind: 'condition_finding'; condition_report_id: number; report_date: string; area: ConditionAreaCode }
  | { kind: 'inspection_defect'; inspection_id: number; inspection_date: string; inspection_type_name: string }

export type WebhookPreset = 'discord' | 'ntfy' | 'gotify' | 'home_assistant' | 'generic_json'

export interface WebhookEvents {
  due_soon: boolean
  overdue: boolean
  weekly_digest: boolean
  monthly_digest: boolean
}

export interface Webhook {
  id: number
  name: string
  url: string
  preset: WebhookPreset
  enabled: boolean
  events: WebhookEvents
  headers: { name: string; value_set: boolean }[]
  owner_user_id: number | null
  created_at: string
  updated_at: string
}

export interface DeliveryResult {
  status: 'succeeded' | 'failed' | 'pending'
  status_code: number | null
  error: string | null
  response_excerpt: string
  duration_ms: number
}

export interface Delivery {
  id: number
  event: 'reminder_due_soon' | 'reminder_overdue' | 'digest_weekly' | 'digest_monthly' | 'test'
  reminder_id: number | null
  status: 'pending' | 'succeeded' | 'failed'
  attempt_count: number
  next_attempt_at: string | null
  last_status_code: number | null
  last_error: string
  response_excerpt: string
  duration_ms: number | null
  created_at: string
  completed_at: string | null
}

export interface InstanceSettings {
  weekly_digest_weekday: number
  weekly_digest_hour: number
  monthly_digest_day: number
  monthly_digest_hour: number
  base_url_configured: boolean
  time_zone: string
  max_upload_mb: number
  version: string
  /** Formats and units new users start with. */
  defaults: Formats
  branding: Branding & { contact: Contact }
  /** The switch for public vehicle links. */
  public_links_enabled: boolean
  /** Shows corrected and deleted readings in the histories (API level 21). */
  mark_reading_corrections: boolean
  legal: LegalSettings
}

export interface Costs {
  total_cents: number
  /** fuel_cents since API level 35 (#184), only for roles that see fuel. */
  by_source: { routine_service_cents: number; self_repair_cents: number; accessories_cents?: number; tyres_cents?: number; fuel_cents?: number }
  by_cost_type: { parts_cents: number; fluids_cents: number; other_cents: number }
  /** Received back for removed accessories, already subtracted (API level 21, #79). */
  accessory_refunds_cents?: number
  distance_km: number | null
  cost_per_km_cents: number | null
  /** Only for vehicles tracked by hours only. */
  hours: number | null
  cost_per_hour_cents: number | null
}

export interface CostReport extends Costs {
  from: string
  to: string
  by_vehicle?: (Costs & { vehicle_id: number })[]
}

export interface TimelineItem {
  /** Accessory kinds since API level 21 (#79); tyre swap since API level 27 (#104). */
  kind: 'service' | 'repair' | 'accessory_installed' | 'accessory_removed' | 'tyre_swap'
  id: number
  date: string
  odometer_km: number
  title?: string
  subtitle?: string
  entity_id?: number
  /** Tyre swaps since API level 38: the axle of the swap (#237). */
  axle?: TyreAxle
  category_ids?: number[]
  total_cents: number
  odometer_recorded: boolean
  meter_readings: MeterReading[]
}

export interface VehicleHistory {
  schema: string
  instance: { name: string }
  vehicle: {
    id: number; vehicle_type: VehicleType; make: string; model: string; chassis_code: string; model_year: number | null; engine_code: string; vin: string | null
    license_plate: string | null; current_odometer_km: number; hsn: string | null; tsn: string | null
    displacement_cc: number | null; power_kw: number | null; power_w: number | null; fuel_type: FuelType | null; odometer_unit: DistanceUnit
    displacement_unit: DisplacementUnit | null; power_unit: PowerUnit | null
    has_odometer: boolean; hour_meters: HourMeter[]
  }
  specs: Record<string, string | number | null>
  spec_entries: { label: string; value: string }[]
  /** The service plan (API level 22); empty without reminders.view. Older servers leave it out. */
  service_plan?: {
    category_key: string; category_name: string; interval_km: number | null; interval_months: number | null
    interval_hours: number | null; note: string
  }[]
  service_logs: {
    id: number
    service_date: string
    odometer_km: number
    odometer_recorded: boolean
    meter_readings: MeterReading[]
    notes?: string
    extra_cost_cents?: number
    extra_cost_label?: string
    total_cents?: number
    items: { category: string; name?: string; brand: string; specification: string; quantity_ml: number | null; quantity_unit: QuantityUnit | null; oem_part_number: string; aftermarket_part_number: string; cost_cents?: number | null; cost_type: CostType; axle?: ServiceItemAxle | null }[]
  }[]
  repairs: {
    id: number
    title: string
    started_on: string | null
    completed_on: string
    completion_odometer_km: number
    completion_odometer_recorded: boolean
    completion_meter_readings: MeterReading[]
    symptom: string
    root_cause: string
    procedure_notes?: string
    special_tools: string
    fault_codes: string[]
    torque_specs: TorqueSpec[]
    parts: { name: string; oem_part_number: string; aftermarket_brand: string; aftermarket_part_number: string; quantity: number; unit_cost_cents?: number | null; cost_type: CostType; status: PartStatus }[]
    parts_total_cents?: number
    total_minutes: number
    work_log: {
      logged_on: string
      duration_minutes: number | null
      note?: string
    }[]
  }[]
  accessories?: {
    id: number
    name: string
    manufacturer: string
    model: string
    part_number: string
    supplier: string
    purchased_on: string | null
    installed_on: string
    removed_on: string | null
    warranty_until: string | null
    installed_odometer_km: number | null
    installed_meter_readings: MeterReading[]
    /** API level 21 (#79). */
    removed_odometer_km?: number | null
    removed_meter_readings?: MeterReading[]
    refund_cents?: number
    part_cost_cents?: number | null
    installation_cost_cents?: number | null
    total_cents?: number
    notes?: string
  }[]
  tyre_sets?: HistoryTyreSet[]
  tyre_swaps?: HistoryTyreSwap[]
  /** Only when one is recorded; older servers leave it out (API level 38). */
  spare_wheel?: HistorySpareWheel
}

export type TyreSeason = 'summer' | 'winter' | 'all_season' | 'other'

/** The axle a tyre set is mounted on or a swap applies to; all is both axles (API level 38). */
export type TyreAxle = 'all' | 'front' | 'rear'

export interface TyreTreadMeasurement {
  id: number
  tyre_set_id: number
  measured_on: string
  odometer_km: number | null
  hour_meter_id: number | null
  hours: number | null
  front_left_mm: number | null
  front_right_mm: number | null
  rear_left_mm: number | null
  rear_right_mm: number | null
  front_mm: number | null
  rear_mm: number | null
  min_depth_mm: number | null
  notes: string
  created_at: string
  updated_at: string
}

export interface TyreSet {
  id: number
  vehicle_id: number
  name: string
  season: TyreSeason
  brand: string
  model: string
  size_front: string
  size_rear: string
  dot_front: string
  dot_rear: string
  wheel_details: string
  storage_location: string
  purchase_date: string | null
  /** Cost of the tyres; null without costs.view. */
  purchase_cost_cents: number | null
  /** Cost of the wheels (rims); null without costs.view (API level 31). */
  wheels_cost_cents: number | null
  /** Tyres plus wheels; 0 when neither is set or without costs.view (API level 31). */
  total_cents: number
  retired: boolean
  notes: string
  mounted: boolean
  /** The axles the set is mounted on; null when not mounted (API level 38). */
  mounted_axle: TyreAxle | null
  distance_km: number | null
  latest_tread: TyreTreadMeasurement | null
  tread_count: number
  /** Only on single-set responses, and only when there are any (API level 31). */
  attachments?: Attachment[]
  created_at: string
  updated_at: string
}

/** full_size, space_saver, or none (repair kit or run-flat tyres) (API level 38). */
export type SpareWheelKind = 'full_size' | 'space_saver' | 'none'
export type SpareWheelType = 'steel' | 'alloy' | 'other'
export type SpareWheelLocation = 'trunk' | 'underneath' | 'tailgate' | 'roof' | 'other'

/** A vehicle's spare wheel: one per vehicle, not a tyre set (API level 38). */
export interface TyreSpareWheel {
  id: number
  vehicle_id: number
  kind: SpareWheelKind
  brand: string
  model: string
  size: string
  dot: string
  tread_mm: number | null
  wheel_type: SpareWheelType | null
  wheel_size: string
  location: SpareWheelLocation | null
  pressure_bar: number | null
  /** Only for a space saver. */
  max_speed_kmh: number | null
  purchase_date: string | null
  /** Null without costs.view. */
  purchase_cost_cents: number | null
  last_checked_on: string | null
  /** Empty without notes.view. */
  notes: string
  created_at: string
  updated_at: string
}

/** The spare wheel in a history export (API level 38). */
export interface HistorySpareWheel {
  kind: SpareWheelKind
  brand: string
  model: string
  size: string
  dot: string
  tread_mm: number | null
  wheel_type: SpareWheelType | null
  wheel_size: string
  location: SpareWheelLocation | null
  pressure_bar: number | null
  max_speed_kmh: number | null
  purchase_date: string | null
  /** Only when costs are included. */
  purchase_cost_cents?: number | null
  last_checked_on: string | null
  /** Only when notes are included. */
  notes?: string
}

/** The spare wheel on a share link (API level 38). */
export type PublicSpareWheel = Omit<HistorySpareWheel, 'purchase_cost_cents' | 'notes'>

export interface TyreSwap {
  id: number
  vehicle_id: number
  mounted_set_id: number | null
  mounted_set_name: string
  unmounted_set_id: number | null
  unmounted_set_name: string
  /** The axle the set was mounted on or unmounted from (API level 38). */
  axle: TyreAxle
  swapped_on: string
  odometer_km: number | null
  hour_meter_id: number | null
  hours: number | null
  /** The service entry the swap was done in; null without service_logs.view (API level 31). */
  service_log_id: number | null
  notes: string
  created_at: string
  updated_at: string
}

export interface HistoryTyreTread {
  measured_on: string
  min_depth_mm: number | null
  front_left_mm: number | null
  front_right_mm: number | null
  rear_left_mm: number | null
  rear_right_mm: number | null
  front_mm: number | null
  rear_mm: number | null
}

export interface HistoryTyreSet {
  id: number
  name: string
  season: TyreSeason
  brand: string
  model: string
  size_front: string
  size_rear: string
  dot_front: string
  dot_rear: string
  wheel_details: string
  storage_location: string
  purchase_date: string | null
  purchase_cost_cents?: number | null
  /** API level 31; only when costs are included. */
  wheels_cost_cents?: number | null
  /** API level 31; only when costs are included and either cost is set. */
  total_cents?: number
  retired: boolean
  mounted: boolean
  /** The axles the set is mounted on; null when not mounted (API level 38). */
  mounted_axle: TyreAxle | null
  distance_km: number | null
  latest_tread: HistoryTyreTread | null
  notes?: string
  /** API level 31; older servers leave it out. */
  attachments?: { caption: string; mime_type: string; original_name: string; size_bytes: number }[]
}

export interface HistoryTyreSwap {
  id: number
  mounted_set_id: number | null
  mounted_set_name: string
  unmounted_set_id: number | null
  unmounted_set_name: string
  /** The axle the set was mounted on or unmounted from (API level 38). */
  axle: TyreAxle
  swapped_on: string
  odometer_km: number | null
  meter_readings: MeterReading[]
  notes?: string
}

/** A completed repair project on a share link (#152). */
export interface PublicRepair {
  title: string
  completed_on: string
  odometer_km: number
  odometer_recorded: boolean
  meter_readings: MeterReading[]
  /** Null unless the owner included symptom and cause. */
  symptom: string | null
  /** Null unless the owner included symptom and cause. */
  root_cause: string | null
  parts: PublicRepairPart[]
  /** Null unless the owner included costs. */
  parts_total_cents: number | null
}

export interface PublicRepairPart {
  name: string
  oem_part_number: string
  aftermarket_brand: string
  aftermarket_part_number: string
  quantity: number
  /** Null unless the owner included costs. */
  unit_cost_cents: number | null
}

export interface PublicTyreTread {
  measured_on: string
  min_depth_mm: number | null
  front_left_mm: number | null
  front_right_mm: number | null
  rear_left_mm: number | null
  rear_right_mm: number | null
  front_mm: number | null
  rear_mm: number | null
}

export interface PublicTyreSet {
  id: number
  name: string
  season: TyreSeason
  brand: string
  model: string
  size_front: string
  size_rear: string
  dot_front: string
  dot_rear: string
  wheel_details: string
  storage_location: string
  purchase_date: string | null
  retired: boolean
  mounted: boolean
  /** The axles the set is mounted on; null when not mounted (API level 38). */
  mounted_axle: TyreAxle | null
  distance_km: number | null
  latest_tread: PublicTyreTread | null
}

export interface PublicTyreSwap {
  mounted_set_id: number | null
  mounted_set_name: string
  unmounted_set_id: number | null
  unmounted_set_name: string
  /** The axle the set was mounted on or unmounted from (API level 38). */
  axle: TyreAxle
  swapped_on: string
  odometer_km: number | null
  hours: MeterReading | null
}

/** A part or extension fitted to a vehicle after purchase (#56). */
export interface Accessory {
  id: number
  vehicle_id: number
  name: string
  manufacturer: string
  model: string
  part_number: string
  supplier: string
  purchased_on: string | null
  installed_on: string
  removed_on: string | null
  warranty_until: string | null
  /** The warranty ended before today (server time zone). */
  warranty_expired: boolean
  installed_odometer_km: number | null
  installed_hours: MeterReading | null
  /** Null when not entered or hidden by the role. */
  part_cost_cents: number | null
  installation_cost_cents: number | null
  /** 0 when the role doesn't see costs. */
  total_cents: number
  /** What was received back on removal; null when not entered or hidden by the role (#79). */
  refund_cents: number | null
  removed_odometer_km: number | null
  removed_hours: MeterReading | null
  notes: string
  /** Only on single-accessory responses. */
  attachments?: Attachment[]
  created_at: string
  updated_at: string
}

export type EmailSecurity = 'tls' | 'starttls' | 'none'

/** Mail server settings without the password (#55). */
export interface EmailSettings {
  enabled: boolean
  /** environment: set by TORQ_SMTP_*, only `enabled` can change. */
  source: 'database' | 'environment'
  host: string
  port: number
  security: EmailSecurity
  username: string
  password_set: boolean
  from_address: string
  from_name: string
  status: { last_success_at: string | null; last_error: string | null; last_error_at: string | null }
  /** Password reset by email (#60). */
  password_reset_enabled: boolean
  password_reset_available: boolean
  base_url_configured: boolean
}

export interface EmailSettingsInput {
  enabled: boolean
  host: string
  port: number
  security: EmailSecurity
  username: string
  /** Omitted keeps the stored password, "" removes it. */
  password?: string
  from_address: string
  from_name: string
  /** Omitted keeps the switch. */
  password_reset_enabled?: boolean
}

export interface EmailResult {
  ok: boolean
  error: string | null
  detail: string
}

export type EmailKind =
  | 'reminder_due_soon'
  | 'reminder_overdue'
  | 'digest_weekly'
  | 'digest_monthly'
  | 'test'
  | 'password_reset'
  | 'email_confirm'
  | 'password_changed'
  | 'email_changed'
  | 'invitation'
  | 'history'

export interface EmailDelivery {
  id: number
  address: string
  kind: EmailKind
  status: 'pending' | 'succeeded' | 'failed'
  attempt_count: number
  last_error: string | null
  last_detail: string
  created_at: string
  completed_at: string | null
}

/** The signed-in user's address and mail opt-ins. */
export interface MyEmail {
  email: string
  due_soon: boolean
  overdue: boolean
  weekly: boolean
  monthly: boolean
  /** Read only: confirmed addresses can be used for password reset (#60). */
  confirmed?: boolean
}

/** library (API level 34) is returned only when requested in `kinds`. */
export type SearchKind = 'vehicle' | 'service' | 'project' | 'accessory' | 'spec' | 'library'

export interface SearchVehicleRef {
  id: number
  name: string
}

export interface SearchHit {
  kind: SearchKind
  /** For library hits, the document ID. */
  id: number
  /** null only for library hits of general documents. */
  vehicle: SearchVehicleRef | null
  date: string | null
  title: string
  /** For library hits, text or caption. */
  matched_field: string
  excerpt: string
  /** The matching page; library hits only. */
  page?: number
}

export interface SearchResponse {
  query: string
  items: SearchHit[]
  truncated: boolean
}

export type CategoryResolutionAction = 'matched' | 'will_create' | 'fallback_other'

export interface CategoryResolution {
  source_name: string
  resolved_name: string
  action: CategoryResolutionAction
}

export interface TorqPreviewVehicle {
  vehicle_type: string
  make: string
  model: string
  chassis_code: string
  model_year: number | null
  engine_code: string
  current_odometer_km: number
  odometer_unit: string
  has_odometer: boolean
  hour_meters_count: number
}

export interface TorqPreviewCounts {
  specs_populated: number
  spec_entries: number
  service_plan: number
  service_logs: number
  repairs: number
  accessories: number
  attachments_skipped: number
  /** API level 39; absent from older servers. */
  fill_ups?: number
}

export interface TorqImportPreview {
  schema: string
  vehicle: TorqPreviewVehicle
  counts: TorqPreviewCounts
  categories: CategoryResolution[]
  warnings: string[]
}

export interface BatchServiceInput {
  row_index: number
  service_date: string
  odometer_km: number | null
  category_id: number | null
  category_key: string | null
  category_name: string | null
  brand: string
  specification: string
  quantity_ml: number | null
  oem_part_number: string
  aftermarket_part_number: string
  cost_cents: number | null
  cost_type: CostType | ''
  notes: string
}

export interface BatchRepairInput {
  row_index: number
  title: string
  completed_on: string
  odometer_km: number | null
  symptom: string
  root_cause: string
  procedure_notes: string
  cost_cents: number | null
  cost_type: CostType | ''
}

export interface BatchAccessoryInput {
  row_index: number
  name: string
  manufacturer: string
  model: string
  part_number: string
  installed_on: string
  installed_odometer_km: number | null
  part_cost_cents: number | null
  notes: string
}

/** A fill-up in a batch import (API level 39). */
export interface BatchFillUpInput {
  row_index: number
  fill_date: string
  odometer_km: number | null
  volume_ml: number
  total_cost_cents: number | null
  full_tank: boolean
  missed_previous: boolean
  notes: string
}

export interface BatchImportRequest {
  services: BatchServiceInput[]
  repairs: BatchRepairInput[]
  accessories: BatchAccessoryInput[]
  /** Sent only when non-empty, so older servers still accept other imports. */
  fill_ups?: BatchFillUpInput[]
}

export interface BatchCounts {
  service_logs: number
  repairs: number
  accessories: number
  /** API level 39; absent from older servers. */
  fill_ups?: number
}

export type BatchRecordKind = 'service' | 'repair' | 'accessory' | 'fill_up'

export interface DuplicateHit {
  kind: BatchRecordKind
  row_index: number
  reason: string
}

export interface RowError {
  kind: BatchRecordKind
  row_index: number
  field: string
  code: string
}

export interface BatchImportPreview {
  valid_counts: BatchCounts
  duplicates: DuplicateHit[]
  errors: RowError[]
  odometer_update_km: number | null
  /** The import switches the vehicle's fuel logging on (API level 39). */
  fuel_logging_will_enable?: boolean
}

export interface CreatedCounts {
  vehicle: number
  spec_entries: number
  service_plan: number
  service_logs: number
  repairs: number
  accessories: number
  /** API level 39; absent from older servers. */
  fill_ups?: number
}

export interface ImportResult {
  vehicle_id: number
  created: CreatedCounts
  odometer_updated_to_km: number | null
  /** This import switched the vehicle's fuel logging on (API level 39). */
  fuel_logging_enabled?: boolean
}

/** Indexing state of a library document; the server may add values (listed in openapi.yaml). */
export type LibraryStatus = 'queued' | 'indexing' | 'ocr' | 'ready' | 'failed'

/** A PDF in the reference library (#170, API level 34). */
export interface LibraryDocument {
  id: number
  /** null: a general document for all vehicles. */
  vehicle_id: number | null
  title: string
  note: string
  file_name: string
  size_bytes: number
  /** Pages found by indexing; 0 before. */
  page_count: number
  pages_without_text: number
  /** upload or webdav. */
  source: string
  source_path: string
  status: LibraryStatus
  /** An error code (library.unreadable, …) when status is failed; '' otherwise. */
  failure: string
  bookmark_count: number
  created_by_id: number | null
  created_at: string
  updated_at: string
  indexed_at: string | null
  can_edit: boolean
  can_delete: boolean
}

/** One page of a library document, without its text. */
export interface LibraryPage {
  page: number
  has_text: boolean
  /** pdf, ocr or none. */
  text_source: string
  caption: string
}

/** A bookmarked page of a library document, shared by everyone who sees it. */
export interface LibraryBookmark {
  id: number
  page: number
  /** Empty when none. */
  label: string
  created_at: string
}

/** A page that matched a library search. */
export interface LibrarySearchHit {
  document_id: number
  document_title: string
  vehicle_id: number | null
  page: number
  excerpt: string
  /** text or caption. */
  match: string
}

export interface LibrarySearchResponse {
  items: LibrarySearchHit[]
  truncated: boolean
}

/** The caller's account on the library's WebDAV server; the password is never returned (API level 34). */
export interface WebdavCredentials {
  configured: boolean
  /** Present when configured. */
  username?: string
  /** When the server last accepted the credentials; present when configured. */
  verified_at?: string
}

/** A folder or PDF on the WebDAV server. */
export interface WebdavEntry {
  name: string
  /** Relative to the account's root, without leading slash. */
  path: string
  /** folder or file (files are PDFs). */
  type: string
  size_bytes?: number
  modified_at?: string
}

export interface WebdavListing {
  /** The listed folder; '' for the root. */
  path: string
  items: WebdavEntry[]
}

/** A fuel fill-up (API level 35, #184); amounts in mL, distances in km, money in cents. */
export interface FillUp {
  id: number
  vehicle_id: number
  fill_date: string
  odometer_km: number | null
  volume_ml: number
  /** Cents per litre, with sub-cent precision; null without costs.view. */
  price_per_l_cents: number | null
  /** null without costs.view. */
  total_cost_cents: number | null
  full_tank: boolean
  missed_previous: boolean
  /** Empty without notes.view. */
  notes: string
  /** Set only on a full fill-up closing a measured segment: the distance and fuel since the previous full one. */
  economy_distance_km: number | null
  economy_volume_ml: number | null
  created_at: string
  updated_at: string
}

/** Body of POST /vehicles/{id}/fill-ups and PUT /fill-ups/{id}. Given price or total, the server derives the other. */
export interface FillUpInput {
  fill_date: string
  volume_ml: number
  odometer_km: number | null
  /** Left out without costs.view; the server keeps the stored values. */
  price_per_l_cents?: number | null
  total_cost_cents?: number | null
  full_tank: boolean
  missed_previous: boolean
  /** Left out without notes.view. */
  notes?: string
}

/** Totals over a vehicle's fill-ups; average economy is measured_volume_ml over measured_distance_km. */
export interface FillUpSummary {
  count: number
  total_volume_ml: number
  total_cost_cents: number
  measured_distance_km: number
  measured_volume_ml: number
}

/** GET /vehicles/{id}/fill-ups: newest first. */
export interface FillUpList {
  items: FillUp[]
  summary: FillUpSummary
}

// --- Tool inventory (API level 36, #185) ---

export type ToolUnitKind = 'toolbox' | 'cabinet' | 'shelving' | 'wall' | 'other'
export type ToolCompartmentKind = 'drawer' | 'shelf' | 'bin' | 'other'
/** '' means not set. */
export type ToolPowerSource = '' | 'manual' | 'battery' | 'corded' | 'air' | 'hydraulic'
/** The standard a tool's size is shown in; '' shows it metric. */
export type ToolStandard = '' | 'metric' | 'sae'
export type ToolStatus = 'available' | 'lent' | 'borrowed' | 'missing'

export interface ToolRef {
  id: number
  name: string
}

export interface ToolUnitRef extends ToolRef {
  kind: ToolUnitKind
}

export interface ToolCompartmentRef extends ToolRef {
  kind: ToolCompartmentKind
}

/** Where a tool is: all null when it isn't stored; compartment null for a tool stored on a unit. */
export interface ToolPlace {
  location: ToolRef | null
  unit: ToolUnitRef | null
  compartment: ToolCompartmentRef | null
}

export interface ToolLocation {
  id: number
  name: string
  notes: string
  position: number
  unit_count: number
  /** The tools stored anywhere in the location. */
  tool_count: number
  created_at: string
  updated_at: string
}

export interface ToolUnit {
  id: number
  location_id: number
  kind: ToolUnitKind
  name: string
  notes: string
  columns: number
  rows: number
  position: number
  compartment_count: number
  /** The tools on the unit or in its compartments. */
  tool_count: number
  created_at: string
  updated_at: string
}

/** A rectangle of cells in its unit's grid; col and row are 0-based. */
export interface ToolCompartment {
  id: number
  unit_id: number
  kind: ToolCompartmentKind
  name: string
  notes: string
  col: number
  row: number
  col_span: number
  row_span: number
  tool_count: number
  created_at: string
  updated_at: string
}

/** A tool; size in mm and voltage in V. */
export interface Tool {
  id: number
  name: string
  category: string
  power_source: ToolPowerSource
  size_mm: number | null
  standard: ToolStandard
  brand: string
  model_number: string
  voltage_v: number | null
  material: string
  notes: string
  unit_id: number | null
  compartment_id: number | null
  place: ToolPlace
  status: ToolStatus
  /** Set for lent and borrowed. */
  status_person: string
  status_date: string | null
  created_at: string
  updated_at: string
}

/** A tool in lists of other records (storage pages, repair projects). */
export type ToolSummary = Pick<Tool, 'id' | 'name' | 'category' | 'size_mm' | 'standard' | 'status' | 'status_person' | 'place'>

/** Body of POST /tools and PUT /tools/{id}: at most one of unit_id and compartment_id. */
export type ToolInput = Omit<Tool, 'id' | 'place' | 'created_at' | 'updated_at'>

export interface ToolUnitWithCompartments extends ToolUnit {
  compartments: ToolCompartment[]
}

export interface ToolLocationTree extends ToolLocation {
  units: ToolUnitWithCompartments[]
}

/** GET /tool-storage. */
export interface ToolStorage {
  locations: ToolLocationTree[]
  unstored_count: number
}

/** GET /tool-locations/{id}. */
export interface ToolLocationDetail {
  location: ToolLocation
  units: ToolUnit[]
}

/** GET /tool-units/{id}: tools are those stored on the unit itself. */
export interface ToolUnitDetail {
  unit: ToolUnit
  location: ToolRef
  compartments: ToolCompartment[]
  tools: ToolSummary[]
}

/** GET /tool-compartments/{id}. */
export interface ToolCompartmentDetail {
  compartment: ToolCompartment
  location: ToolRef
  unit: ToolUnitRef
  tools: ToolSummary[]
}

/** A repair project that needs a tool. */
export interface ToolRepair {
  id: number
  title: string
  status: RepairStatus
  vehicle_id: number
}

/** GET /tools/{id}: repairs are those the user may see. */
export interface ToolDetail {
  tool: Tool
  repairs: ToolRepair[]
}

// --- Condition reports (API level 37, #186) ---

/** The six areas of a report, in the order the server returns them. */
export type ConditionAreaCode = 'body_paint' | 'interior' | 'underbody_rust' | 'leaks' | 'tyres' | 'brakes'
export type ConditionRating = 'good' | 'fair' | 'poor' | 'not_checked'

/** Wear measurements in mm; null when not measured. */
export interface ConditionMeasurements {
  tread_front_left_mm: number | null
  tread_front_right_mm: number | null
  tread_rear_left_mm: number | null
  tread_rear_right_mm: number | null
  tread_front_mm: number | null
  tread_rear_mm: number | null
  pad_front_mm: number | null
  pad_rear_mm: number | null
  disc_front_mm: number | null
  disc_rear_mm: number | null
}

interface ConditionReportBase {
  id: number
  vehicle_id: number
  report_date: string
  odometer_km: number | null
  title: string
  /** Empty without notes.view. */
  notes: string
  measurements: ConditionMeasurements
  ratings: { good: number; fair: number; poor: number; not_checked: number }
  findings: number
  open_findings: number
  created_at: string
  updated_at: string
}

/** A report in GET /vehicles/{id}/condition-reports (newest first). */
export interface ConditionReportSummary extends ConditionReportBase {
  areas: { area: ConditionAreaCode; rating: ConditionRating }[]
}

/** The project made from a finding; null without repairs.view. */
export interface ConditionFindingRepair {
  id: number
  title: string
  status: RepairStatus
}

export interface ConditionFinding {
  id: number
  area: ConditionAreaCode
  description: string
  fixed: boolean
  repair_id: number | null
  repair: ConditionFindingRepair | null
  /** Photos with their phase; empty without attachments.view. */
  attachments: Attachment[]
  created_at: string
  updated_at: string
}

export interface ConditionArea {
  id: number
  area: ConditionAreaCode
  rating: ConditionRating
  note: string
  attachments: Attachment[]
  findings: ConditionFinding[]
}

/** GET /condition-reports/{id}: always six areas in fixed order. */
export interface ConditionReport extends ConditionReportBase {
  areas: ConditionArea[]
}

/** Body of POST /vehicles/{id}/condition-reports and PUT /condition-reports/{id}. PUT replaces the measurements. */
export interface ConditionReportInput {
  report_date: string
  odometer_km?: number | null
  title?: string
  /** Left out without notes.view. */
  notes?: string
  areas?: { area: ConditionAreaCode; rating: ConditionRating; note: string }[]
  /** Measurements left out are null. */
  measurements?: Partial<ConditionMeasurements>
}

/** Body of POST /condition-reports/{id}/areas/{area}/findings and PUT /condition-findings/{id}. */
export interface ConditionFindingInput {
  description: string
  fixed?: boolean
}

// --- Damage map (API level 38, #187) ---

/** The five outline views of the damage map. */
export type DamageMarkView = 'top' | 'left' | 'right' | 'front' | 'rear'
export type DamageMarkKind = 'damage' | 'rust' | 'leak'

/** A condition report finding as a damage mark links it (GET /vehicles/{id}/condition-findings). */
export interface ConditionFindingRef {
  id: number
  report_id: number
  report_date: string
  /** Empty when the report has no title. */
  report_title: string
  area: ConditionAreaCode
  description: string
  fixed: boolean
  repair_log_id: number | null
}

/** A mark on a vehicle's damage map; x and y are 0–1 within the view's drawing. */
export interface DamageMark {
  id: number
  vehicle_id: number
  view: DamageMarkView
  x: number
  y: number
  kind: DamageMarkKind
  note: string
  fixed: boolean
  finding_id: number | null
  finding: ConditionFindingRef | null
  /** Empty without attachments.view. */
  attachments: Attachment[]
  created_at: string
  updated_at: string
}

/** Body of POST /vehicles/{id}/damage-marks and PUT /damage-marks/{id} (full replace). */
export interface DamageMarkInput {
  view: DamageMarkView
  x: number
  y: number
  kind: DamageMarkKind
  note?: string
  fixed?: boolean
  finding_id?: number | null
}

// --- Inspections (API level 37, #186) ---

/** A user-defined periodic inspection of a vehicle, e.g. TÜV/HU or MOT. */
export interface InspectionType {
  id: number
  vehicle_id: number
  name: string
  interval_months: number
  lead_days: number
  /** The latest inspection of the type; null without one. */
  latest_inspection_id: number | null
  /** That inspection's next due date; null without one. */
  next_due_date: string | null
  created_at: string
  updated_at: string
}

export interface InspectionTypeInput {
  name: string
  interval_months: number | null
  lead_days?: number | null
}

export type InspectionResult = 'passed' | 'passed_with_defects' | 'failed'

export interface InspectionDefect {
  id: number
  description: string
  repair_id: number | null
  /** The project made from the defect; null without repairs.view. */
  repair: ConditionFindingRepair | null
}

export interface Inspection {
  id: number
  vehicle_id: number
  inspection_type_id: number
  inspection_type_name: string
  inspection_date: string
  odometer_km: number | null
  result: InspectionResult
  next_due_date: string | null
  /** Empty without notes.view. */
  notes: string
  defects: InspectionDefect[]
  /** Empty without attachments.view. */
  attachments: Attachment[]
  created_at: string
  updated_at: string
}

/** Body of POST /vehicles/{id}/inspections and PUT /inspections/{id}. */
export interface InspectionInput {
  inspection_type_id: number
  inspection_date: string
  odometer_km?: number | null
  result: InspectionResult
  /** Left out without notes.view. */
  notes?: string
  /** null on create: the inspection date plus the type's interval; on PUT: none. */
  next_due_date?: string | null
  /** Defects sent with their id keep it and their repair project; the others are deleted. */
  defects?: { id?: number; description: string }[]
}
