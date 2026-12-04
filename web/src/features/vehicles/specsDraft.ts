// Editable state of the "Edit data" spec dialog: the input texts plus, per
// field, where the value came from (web auto-fill or a manual adjustment).
// Pure functions so the rules are easy to test; nothing is saved until the
// user saves the dialog.
import { metricField, parseNumber, readMetricField, type MetricField } from "../../lib/format";
import {
  LENGTH,
  PRESSURE,
  TORQUE,
  VOLUME,
  type LengthUnit,
  type PressureUnit,
  type TorqueUnit,
  type UnitSpec,
  type VolumeUnit,
} from "../../lib/units";
import {
  SPEC_FIELD_KEYS,
  type AutofillValue,
  type GroupFieldKey,
  type NumberFormat,
  type SpecFieldKey,
  type SpecMeta,
  type SpecMetaKey,
  type VehicleSpecs,
} from "../../lib/types";

/** The nested spec groups the API sends and takes as objects. */
export type SpecGroup = "motorcycle" | "parts" | "suspension";

/**
 * How a group field is typed: free text, a choice, a whole number, or a
 * number converted to the user's units (fork oil volume, small lengths).
 */
type GroupKind = "text" | "choice" | "int" | "volume" | "fine" | "sag";

export const GROUP_FIELDS: Record<GroupFieldKey, { group: SpecGroup; kind: GroupKind }> = {
  final_drive: { group: "motorcycle", kind: "choice" },
  sprocket_front_teeth: { group: "motorcycle", kind: "int" },
  sprocket_rear_teeth: { group: "motorcycle", kind: "int" },
  chain_size: { group: "motorcycle", kind: "text" },
  chain_links: { group: "motorcycle", kind: "int" },
  fork_oil_spec: { group: "motorcycle", kind: "text" },
  fork_oil_capacity_ml: { group: "motorcycle", kind: "volume" },
  valve_clearance_intake_min_mm: { group: "motorcycle", kind: "fine" },
  valve_clearance_intake_max_mm: { group: "motorcycle", kind: "fine" },
  valve_clearance_exhaust_min_mm: { group: "motorcycle", kind: "fine" },
  valve_clearance_exhaust_max_mm: { group: "motorcycle", kind: "fine" },
  tire_size_front: { group: "parts", kind: "text" },
  tire_size_rear: { group: "parts", kind: "text" },
  spark_plug_type: { group: "parts", kind: "text" },
  spark_plug_gap_min_mm: { group: "parts", kind: "fine" },
  spark_plug_gap_max_mm: { group: "parts", kind: "fine" },
  spark_plug_count: { group: "parts", kind: "int" },
  oil_filter_part_number: { group: "parts", kind: "text" },
  preload_front: { group: "suspension", kind: "text" },
  preload_rear: { group: "suspension", kind: "text" },
  compression_front_clicks: { group: "suspension", kind: "int" },
  compression_rear_clicks: { group: "suspension", kind: "int" },
  rebound_front_clicks: { group: "suspension", kind: "int" },
  rebound_rear_clicks: { group: "suspension", kind: "int" },
  sag_front_mm: { group: "suspension", kind: "sag" },
  sag_rear_mm: { group: "suspension", kind: "sag" },
};
const GROUP_KEYS = Object.keys(GROUP_FIELDS) as GroupFieldKey[];
const isGroupKey = (k: SpecMetaKey): k is GroupFieldKey => k in GROUP_FIELDS;

/** Every field of the dialog. */
export const DRAFT_KEYS: readonly SpecMetaKey[] = [...SPEC_FIELD_KEYS, ...GROUP_KEYS];

/** The key a field's server error comes under ("parts.spark_plug_count"). */
export function errorKey(k: SpecMetaKey): string {
  return isGroupKey(k) ? `${GROUP_FIELDS[k].group}.${k}` : k;
}

export interface SpecsDraft {
  values: Record<SpecMetaKey, string>;
  meta: Partial<Record<SpecMetaKey, SpecMeta>>;
  /** The text an auto-filled field had when it was filled; typing it back restores the source. */
  auto: Partial<Record<SpecMetaKey, { value: string; meta: SpecMeta }>>;
  /** Saved numbers and their texts: an untouched field is saved unchanged. */
  stored: Partial<Record<SpecMetaKey, MetricField>>;
}

/** The units the dialog shows capacities, torque, pressure and small lengths in. */
export interface SpecUnits {
  volume: VolumeUnit;
  torque: TorqueUnit;
  pressure: PressureUnit;
  length: LengthUnit;
}

export const METRIC_SPEC_UNITS: SpecUnits = {
  volume: "l",
  torque: "nm",
  pressure: "bar",
  length: "mm",
};

export interface AutofillSummary {
  filled: SpecMetaKey[];
  /** Found, but the field already had a value and overwriting was off. */
  kept: SpecMetaKey[];
  /** No value with a reliable source. */
  missing: SpecMetaKey[];
}

const isCapacity = (k: SpecFieldKey) => k.endsWith("_capacity_ml");
const isText = (k: SpecFieldKey) =>
  k === "engine_oil_viscosity" || k.endsWith("_spec");

/** The display unit of a converted field; null for texts and whole numbers. */
function unitSpec(k: SpecMetaKey, units: SpecUnits): UnitSpec | null {
  if (isGroupKey(k)) {
    const kind = GROUP_FIELDS[k].kind;
    if (kind === "volume") return VOLUME[units.volume];
    if (kind === "fine" || kind === "sag") return LENGTH[kind][units.length];
    return null;
  }
  if (isText(k)) return null;
  if (isCapacity(k)) return VOLUME[units.volume];
  if (k === "wheel_lug_torque_nm") return TORQUE[units.torque];
  return PRESSURE[units.pressure];
}

/** The stored value of a field. */
function storedValue(specs: VehicleSpecs, k: SpecMetaKey): string | number | null {
  if (!isGroupKey(k)) return specs[k];
  const g = GROUP_FIELDS[k].group;
  // Older servers don't send parts and suspension yet.
  const group = specs[g] as Partial<Record<GroupFieldKey, string | number | null>> | undefined;
  return group?.[k] ?? (GROUP_FIELDS[k].kind === "text" ? "" : null);
}

export function initialDraft(
  specs: VehicleSpecs,
  nf: NumberFormat,
  units: SpecUnits = METRIC_SPEC_UNITS,
): SpecsDraft {
  const values = {} as Record<SpecMetaKey, string>;
  const auto: SpecsDraft["auto"] = {};
  const stored: SpecsDraft["stored"] = {};
  for (const k of DRAFT_KEYS) {
    const v = storedValue(specs, k);
    const spec = unitSpec(k, units);
    if (spec) {
      stored[k] = metricField(typeof v === "number" ? v : null, spec, nf);
      values[k] = stored[k].text;
    } else {
      values[k] = v === null ? "" : String(v);
    }
    const m = specs.meta[k];
    if (m?.is_auto && values[k] !== "") auto[k] = { value: values[k], meta: m };
  }
  return { values, meta: { ...specs.meta }, auto, stored };
}

/**
 * A manual edit. Changing an auto-filled value marks the field as adjusted by
 * hand (is_auto false, source dropped); the other fields keep their sources.
 */
export function editField(
  d: SpecsDraft,
  k: SpecMetaKey,
  text: string,
): SpecsDraft {
  const values = { ...d.values, [k]: text };
  const found = d.auto[k];
  if (!found && !d.meta[k]) return { ...d, values };
  const meta: SpecsDraft["meta"] = Object.fromEntries(
    Object.entries(d.meta).filter(([key]) => key !== k),
  );
  if (found && text.trim() === found.value.trim()) meta[k] = found.meta;
  else if (text.trim() !== "") meta[k] = { is_auto: false };
  return { ...d, values, meta };
}

/** The upper-bound field of a range, keyed by its lower-bound field. */
export const RANGE_MAX: Partial<Record<SpecMetaKey, SpecMetaKey>> = {
  tire_pressure_front_bar: "tire_pressure_front_max_bar",
  tire_pressure_rear_bar: "tire_pressure_rear_max_bar",
  valve_clearance_intake_min_mm: "valve_clearance_intake_max_mm",
  valve_clearance_exhaust_min_mm: "valve_clearance_exhaust_max_mm",
  spark_plug_gap_min_mm: "spark_plug_gap_max_mm",
};
const rangeMaxKeys = new Set<SpecMetaKey>(Object.values(RANGE_MAX));

/**
 * The badge state of a range: auto while every filled end is auto-filled,
 * otherwise the manual marker of whichever end was changed.
 */
export function rangeMeta(
  d: SpecsDraft,
  lo: SpecMetaKey,
  hi: SpecMetaKey,
): SpecMeta | undefined {
  const metas = [d.meta[lo], d.meta[hi]].filter(
    (m): m is SpecMeta => m !== undefined,
  );
  return metas.find((m) => !m.is_auto) ?? metas[0];
}

/** The auto-fill answer's key for a field: capacities come in litres, except fork oil. */
function autofillKey(k: SpecMetaKey): string {
  return isGroupKey(k) ? k : k.replace(/_capacity_ml$/, "_capacity_l");
}

/** Applies an auto-fill answer; with overwrite off, fields that have a value stay untouched. */
export function applyAutofill(
  d: SpecsDraft,
  fields: Record<string, AutofillValue | undefined>,
  overwrite: boolean,
  nf: NumberFormat,
  units: SpecUnits = METRIC_SPEC_UNITS,
): { draft: SpecsDraft; summary: AutofillSummary } {
  const draft: SpecsDraft = {
    ...d,
    values: { ...d.values },
    meta: { ...d.meta },
    auto: { ...d.auto },
  };
  // Capacities arrive in litres, everything else in the stored unit.
  const metric = (k: SpecMetaKey, n: number) => (!isGroupKey(k) && isCapacity(k) ? n * 1000 : n);
  const text = (k: SpecMetaKey, v: string | number) => {
    if (typeof v === "string") return v;
    const spec = unitSpec(k, units);
    return spec ? metricField(metric(k, v), spec, nf).text : String(Math.round(v));
  };
  const summary: AutofillSummary = { filled: [], kept: [], missing: [] };
  for (const k of DRAFT_KEYS) {
    // Range maxima arrive with their lower value as value_max.
    if (rangeMaxKeys.has(k)) continue;
    const key = autofillKey(k);
    // Group fields count only when the lookup covers them (motorcycle
    // fields aren't looked up for cars).
    if (isGroupKey(k) && !(key in fields)) continue;
    const f = fields[key];
    if (!f || f.value === null || f.value === "" || !f.source_url) {
      summary.missing.push(k);
      continue;
    }
    if (!overwrite && d.values[k].trim() !== "") {
      summary.kept.push(k);
      continue;
    }
    const value = text(k, f.value);
    const meta: SpecMeta = {
      is_auto: true,
      source_url: f.source_url,
      ...(f.source_name ? { source_name: f.source_name } : {}),
    };
    draft.values[k] = value;
    draft.meta[k] = meta;
    draft.auto[k] = { value, meta };
    const maxKey = RANGE_MAX[k];
    if (maxKey) {
      // A single value replaces a former range; a range sets both ends.
      const hi = f.value_max ?? null;
      const hiText = hi === null ? "" : text(maxKey, hi);
      draft.values[maxKey] = hiText;
      if (hi === null) {
        draft.meta = Object.fromEntries(
          Object.entries(draft.meta).filter(([key]) => key !== maxKey),
        );
      } else {
        draft.meta[maxKey] = meta;
        draft.auto[maxKey] = { value: hiText, meta };
      }
    }
    summary.filled.push(k);
  }
  return { draft, summary };
}

/**
 * The PUT /specs body, or field errors for numbers that do not parse. The
 * web app always sends every group.
 */
export function toRequestBody(
  d: SpecsDraft,
  nf: NumberFormat,
  units: SpecUnits = METRIC_SPEC_UNITS,
): { body: Record<string, unknown>; errors: Record<string, string> } {
  const body: Record<string, unknown> = {};
  const groups: Record<SpecGroup, Record<string, unknown>> = { motorcycle: {}, parts: {}, suspension: {} };
  const errors: Record<string, string> = {};
  const meta: Partial<Record<SpecMetaKey, SpecMeta>> = {};
  for (const k of DRAFT_KEYS) {
    const raw = d.values[k].trim();
    const target = isGroupKey(k) ? groups[GROUP_FIELDS[k].group] : body;
    const spec = unitSpec(k, units);
    const kind = isGroupKey(k) ? GROUP_FIELDS[k].kind : null;
    if (kind === "choice") {
      target[k] = raw === "" ? null : raw;
    } else if (!spec && kind !== "int") {
      target[k] = raw;
    } else if (raw === "") {
      target[k] = null;
    } else if (!spec) {
      const n = parseNumber(raw, nf);
      if (n === null || !Number.isInteger(n)) errors[errorKey(k)] = "validation.number";
      target[k] = n;
    } else {
      const integer = kind === "volume" || (!isGroupKey(k) && isCapacity(k));
      const n = readMetricField(raw, d.stored[k] ?? { text: "", value: null }, spec, nf, integer);
      if (n === undefined) errors[errorKey(k)] = "validation.number";
      target[k] = n ?? null;
    }
    const m = d.meta[k];
    if (m && raw !== "") meta[k] = m;
  }
  body.meta = meta;
  Object.assign(body, groups);
  return { body, errors };
}
