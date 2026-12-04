package vehicles

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/url"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/app-torq/torq/internal/apperr"
	"github.com/app-torq/torq/internal/clock"
	"github.com/app-torq/torq/internal/store"
)

// Specs is the structured part of the quick-reference spec sheet (FR-014).
// Capacities are in mL, torque in Nm, pressure in bar.
type Specs struct {
	EngineOilViscosity          string
	EngineOilSpec               string
	EngineOilCapacityMl         *int64
	TransmissionFluidSpec       string
	TransmissionFluidCapacityMl *int64
	DifferentialFluidSpec       string
	DifferentialFluidCapacityMl *int64
	BrakeFluidSpec              string
	BrakeFluidCapacityMl        *int64
	CoolantSpec                 string
	CoolantCapacityMl           *int64
	WheelLugTorqueNm            *float64
	TirePressureFrontBar        *float64
	TirePressureRearBar         *float64
	// TirePressure*MaxBar make the pressure a range (normal to full load);
	// they need the lower value and must not be below it.
	TirePressureFrontMaxBar *float64
	TirePressureRearMaxBar  *float64
	// Meta records, per spec field, where its value came from. Entries for
	// empty fields are dropped on save.
	Meta map[string]SpecMeta
	// Motorcycle holds the motorcycle fields; nil keeps the stored ones, so
	// clients that don't know them never clear them (specs/006-motorcycles).
	Motorcycle *MotorcycleSpecs
	// Parts (every vehicle type) and Suspension (shown for motorcycles)
	// follow the same rule: nil keeps the stored values and their Meta.
	Parts      *PartsSpecs
	Suspension *SuspensionSpecs
}

// PartsSpecs are the parts a DIY mechanic buys by spec: tyre sizes, spark
// plugs and the oil filter. The spark plug gap is a range in mm (the max is
// optional).
type PartsSpecs struct {
	TireSizeFront       string
	TireSizeRear        string
	SparkPlugType       string
	SparkPlugGapMinMm   *float64
	SparkPlugGapMaxMm   *float64
	SparkPlugCount      *int64
	OilFilterPartNumber string
}

func (p *PartsSpecs) validate(v *apperr.Validation) {
	const g = "parts."
	for field, r := range map[string]struct {
		s   *string
		max int
	}{
		"tire_size_front": {&p.TireSizeFront, 40}, "tire_size_rear": {&p.TireSizeRear, 40},
		"spark_plug_type": {&p.SparkPlugType, 60}, "oil_filter_part_number": {&p.OilFilterPartNumber, 60},
	} {
		*r.s = strings.TrimSpace(*r.s)
		v.Check(utf8.RuneCountInString(*r.s) > r.max, g+field, "validation.length")
	}
	v.Check(p.SparkPlugGapMinMm != nil && (*p.SparkPlugGapMinMm <= 0 || *p.SparkPlugGapMinMm > 3), g+"spark_plug_gap_min_mm", "validation.range")
	v.Check(p.SparkPlugGapMaxMm != nil && (*p.SparkPlugGapMaxMm <= 0 || *p.SparkPlugGapMaxMm > 3 ||
		p.SparkPlugGapMinMm == nil || *p.SparkPlugGapMaxMm < *p.SparkPlugGapMinMm), g+"spark_plug_gap_max_mm", "validation.range")
	v.Check(p.SparkPlugCount != nil && (*p.SparkPlugCount < 1 || *p.SparkPlugCount > 24), g+"spark_plug_count", "validation.range")
}

// SuspensionSpecs are the rider's suspension setup, front and rear. Preload
// is free text (turns, clicks, positions or mm); damping is in clicks out
// from fully closed; sag is rider sag in mm.
type SuspensionSpecs struct {
	PreloadFront           string
	PreloadRear            string
	CompressionFrontClicks *int64
	CompressionRearClicks  *int64
	ReboundFrontClicks     *int64
	ReboundRearClicks      *int64
	SagFrontMm             *float64
	SagRearMm              *float64
}

func (m *SuspensionSpecs) validate(v *apperr.Validation) {
	const g = "suspension."
	m.PreloadFront, m.PreloadRear = strings.TrimSpace(m.PreloadFront), strings.TrimSpace(m.PreloadRear)
	v.Check(utf8.RuneCountInString(m.PreloadFront) > 40, g+"preload_front", "validation.length")
	v.Check(utf8.RuneCountInString(m.PreloadRear) > 40, g+"preload_rear", "validation.length")
	for field, n := range map[string]*int64{
		"compression_front_clicks": m.CompressionFrontClicks, "compression_rear_clicks": m.CompressionRearClicks,
		"rebound_front_clicks": m.ReboundFrontClicks, "rebound_rear_clicks": m.ReboundRearClicks,
	} {
		v.Check(n != nil && (*n < 0 || *n > 60), g+field, "validation.range")
	}
	for field, mm := range map[string]*float64{"sag_front_mm": m.SagFrontMm, "sag_rear_mm": m.SagRearMm} {
		v.Check(mm != nil && (*mm <= 0 || *mm > 200), g+field, "validation.range")
	}
}

// FinalDrives are the stored final_drive values.
var FinalDrives = []string{"chain", "belt", "shaft"}

// MotorcycleSpecs are the motorcycle fields of the spec sheet. They are
// stored for every vehicle, so they survive a change of the vehicle type.
// Fork oil is per fork leg in mL; valve clearances are ranges in mm (the max
// is optional).
type MotorcycleSpecs struct {
	FinalDrive                 *string
	SprocketFrontTeeth         *int64
	SprocketRearTeeth          *int64
	ChainSize                  string
	ChainLinks                 *int64
	ForkOilSpec                string
	ForkOilCapacityMl          *int64
	ValveClearanceIntakeMinMm  *float64
	ValveClearanceIntakeMaxMm  *float64
	ValveClearanceExhaustMinMm *float64
	ValveClearanceExhaustMaxMm *float64
}

func (m *MotorcycleSpecs) validate(v *apperr.Validation) {
	const p = "motorcycle."
	m.FinalDrive = trimOrNil(m.FinalDrive, false)
	v.Check(m.FinalDrive != nil && !slices.Contains(FinalDrives, *m.FinalDrive), p+"final_drive", "validation.invalid_choice")
	for field, r := range map[string]struct {
		n        *int64
		min, max int64
	}{
		"sprocket_front_teeth": {m.SprocketFrontTeeth, 5, 99}, "sprocket_rear_teeth": {m.SprocketRearTeeth, 10, 150},
		"chain_links": {m.ChainLinks, 20, 300}, "fork_oil_capacity_ml": {m.ForkOilCapacityMl, 1, 5000},
	} {
		v.Check(r.n != nil && (*r.n < r.min || *r.n > r.max), p+field, "validation.range")
	}
	for field, r := range map[string][2]*float64{
		"valve_clearance_intake":  {m.ValveClearanceIntakeMinMm, m.ValveClearanceIntakeMaxMm},
		"valve_clearance_exhaust": {m.ValveClearanceExhaustMinMm, m.ValveClearanceExhaustMaxMm},
	} {
		v.Check(r[0] != nil && (*r[0] <= 0 || *r[0] > 2), p+field+"_min_mm", "validation.range")
		// A maximum needs a lower value and must not be below it.
		v.Check(r[1] != nil && (*r[1] <= 0 || *r[1] > 2 || r[0] == nil || *r[1] < *r[0]), p+field+"_max_mm", "validation.range")
	}
	m.ChainSize, m.ForkOilSpec = strings.TrimSpace(m.ChainSize), strings.TrimSpace(m.ForkOilSpec)
	v.Check(utf8.RuneCountInString(m.ChainSize) > 40, p+"chain_size", "validation.length")
	v.Check(utf8.RuneCountInString(m.ForkOilSpec) > 120, p+"fork_oil_spec", "validation.length")
}

// SpecMeta is the provenance of one spec field. IsAuto is true while the
// value is the one the auto-fill found at SourceURL; a manual change sets it
// to false.
type SpecMeta struct {
	IsAuto     bool   `json:"is_auto"`
	SourceURL  string `json:"source_url,omitempty"`
	SourceName string `json:"source_name,omitempty"`
}

// Keys of the nested spec groups, as used in the API (inside the group's
// object) and in specs_meta (without a prefix).
var (
	MotorcycleFields = []string{
		"final_drive", "sprocket_front_teeth", "sprocket_rear_teeth", "chain_size", "chain_links",
		"fork_oil_spec", "fork_oil_capacity_ml",
		"valve_clearance_intake_min_mm", "valve_clearance_intake_max_mm",
		"valve_clearance_exhaust_min_mm", "valve_clearance_exhaust_max_mm",
	}
	PartsFields = []string{
		"tire_size_front", "tire_size_rear", "spark_plug_type", "spark_plug_gap_min_mm", "spark_plug_gap_max_mm",
		"spark_plug_count", "oil_filter_part_number",
	}
	SuspensionFields = []string{
		"preload_front", "preload_rear", "compression_front_clicks", "compression_rear_clicks",
		"rebound_front_clicks", "rebound_rear_clicks", "sag_front_mm", "sag_rear_mm",
	}
)

// SpecFields are the keys of the structured spec sheet, as used in
// specs_meta: the top-level fields and those of the nested groups.
var SpecFields = slices.Concat([]string{
	"engine_oil_viscosity", "engine_oil_spec", "engine_oil_capacity_ml",
	"transmission_fluid_spec", "transmission_fluid_capacity_ml",
	"differential_fluid_spec", "differential_fluid_capacity_ml",
	"brake_fluid_spec", "brake_fluid_capacity_ml",
	"coolant_spec", "coolant_capacity_ml",
	"wheel_lug_torque_nm", "tire_pressure_front_bar", "tire_pressure_rear_bar",
	"tire_pressure_front_max_bar", "tire_pressure_rear_max_bar",
}, MotorcycleFields, PartsFields, SuspensionFields)

// omittedGroupFields lists the meta keys of the groups in that are nil;
// their stored values and meta entries are kept.
func (in Specs) omittedGroupFields() []string {
	var out []string
	if in.Motorcycle == nil {
		out = append(out, MotorcycleFields...)
	}
	if in.Parts == nil {
		out = append(out, PartsFields...)
	}
	if in.Suspension == nil {
		out = append(out, SuspensionFields...)
	}
	return out
}

// filled reports which spec fields hold a value. Fields of omitted groups
// are absent.
func (in Specs) filled() map[string]bool {
	f := map[string]bool{
		"engine_oil_viscosity": in.EngineOilViscosity != "", "engine_oil_spec": in.EngineOilSpec != "",
		"engine_oil_capacity_ml":  in.EngineOilCapacityMl != nil,
		"transmission_fluid_spec": in.TransmissionFluidSpec != "", "transmission_fluid_capacity_ml": in.TransmissionFluidCapacityMl != nil,
		"differential_fluid_spec": in.DifferentialFluidSpec != "", "differential_fluid_capacity_ml": in.DifferentialFluidCapacityMl != nil,
		"brake_fluid_spec": in.BrakeFluidSpec != "", "brake_fluid_capacity_ml": in.BrakeFluidCapacityMl != nil,
		"coolant_spec": in.CoolantSpec != "", "coolant_capacity_ml": in.CoolantCapacityMl != nil,
		"wheel_lug_torque_nm": in.WheelLugTorqueNm != nil, "tire_pressure_front_bar": in.TirePressureFrontBar != nil,
		"tire_pressure_rear_bar":      in.TirePressureRearBar != nil,
		"tire_pressure_front_max_bar": in.TirePressureFrontMaxBar != nil, "tire_pressure_rear_max_bar": in.TirePressureRearMaxBar != nil,
	}
	if m := in.Motorcycle; m != nil {
		for k, ok := range map[string]bool{
			"final_drive": m.FinalDrive != nil, "sprocket_front_teeth": m.SprocketFrontTeeth != nil,
			"sprocket_rear_teeth": m.SprocketRearTeeth != nil, "chain_size": m.ChainSize != "", "chain_links": m.ChainLinks != nil,
			"fork_oil_spec": m.ForkOilSpec != "", "fork_oil_capacity_ml": m.ForkOilCapacityMl != nil,
			"valve_clearance_intake_min_mm": m.ValveClearanceIntakeMinMm != nil, "valve_clearance_intake_max_mm": m.ValveClearanceIntakeMaxMm != nil,
			"valve_clearance_exhaust_min_mm": m.ValveClearanceExhaustMinMm != nil, "valve_clearance_exhaust_max_mm": m.ValveClearanceExhaustMaxMm != nil,
		} {
			f[k] = ok
		}
	}
	if p := in.Parts; p != nil {
		for k, ok := range map[string]bool{
			"tire_size_front": p.TireSizeFront != "", "tire_size_rear": p.TireSizeRear != "", "spark_plug_type": p.SparkPlugType != "",
			"spark_plug_gap_min_mm": p.SparkPlugGapMinMm != nil, "spark_plug_gap_max_mm": p.SparkPlugGapMaxMm != nil,
			"spark_plug_count": p.SparkPlugCount != nil, "oil_filter_part_number": p.OilFilterPartNumber != "",
		} {
			f[k] = ok
		}
	}
	if m := in.Suspension; m != nil {
		for k, ok := range map[string]bool{
			"preload_front": m.PreloadFront != "", "preload_rear": m.PreloadRear != "",
			"compression_front_clicks": m.CompressionFrontClicks != nil, "compression_rear_clicks": m.CompressionRearClicks != nil,
			"rebound_front_clicks": m.ReboundFrontClicks != nil, "rebound_rear_clicks": m.ReboundRearClicks != nil,
			"sag_front_mm": m.SagFrontMm != nil, "sag_rear_mm": m.SagRearMm != nil,
		} {
			f[k] = ok
		}
	}
	return f
}

// ParseSpecsMeta decodes the stored specs_meta column; a damaged value reads
// as no metadata rather than failing the spec sheet.
func ParseSpecsMeta(raw string) map[string]SpecMeta {
	out := map[string]SpecMeta{}
	if json.Unmarshal([]byte(raw), &out) != nil {
		return map[string]SpecMeta{}
	}
	return out
}

// validateMeta checks the metadata of filled fields and returns the entries
// to keep.
func validateMeta(v *apperr.Validation, meta map[string]SpecMeta, filled map[string]bool) map[string]SpecMeta {
	keep := map[string]SpecMeta{}
	for field, m := range meta {
		known := false
		for _, f := range SpecFields {
			known = known || f == field
		}
		if !known {
			v.Add("meta", "validation.invalid_choice")
			continue
		}
		if !filled[field] {
			continue
		}
		m.SourceURL, m.SourceName = strings.TrimSpace(m.SourceURL), strings.TrimSpace(m.SourceName)
		if m.SourceURL != "" {
			u, err := url.Parse(m.SourceURL)
			v.Check(err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || len(m.SourceURL) > 2048, "meta."+field, "validation.url")
		}
		v.Check(m.IsAuto && m.SourceURL == "", "meta."+field, "validation.required")
		v.Check(utf8.RuneCountInString(m.SourceName) > 100, "meta."+field, "validation.length")
		keep[field] = m
	}
	return keep
}

// GetSpecs returns the spec sheet and its custom entries.
func (s *Service) GetSpecs(ctx context.Context, vehicleID int64) (store.VehicleSpec, []store.VehicleSpecEntry, error) {
	q := store.New(s.DB.Reader)
	spec, err := q.GetVehicleSpecs(ctx, vehicleID)
	if errors.Is(err, sql.ErrNoRows) {
		return store.VehicleSpec{}, nil, apperr.NotFound()
	}
	if err != nil {
		return store.VehicleSpec{}, nil, err
	}
	entries, err := q.ListSpecEntries(ctx, vehicleID)
	return spec, entries, err
}

func nullFloat(p *float64) sql.NullFloat64 {
	if p == nil {
		return sql.NullFloat64{}
	}
	return sql.NullFloat64{Float64: *p, Valid: true}
}

// PutSpecs replaces the structured spec sheet.
func (s *Service) PutSpecs(ctx context.Context, vehicleID int64, in Specs) (store.VehicleSpec, error) {
	var v apperr.Validation
	for field, ml := range map[string]*int64{
		"engine_oil_capacity_ml":         in.EngineOilCapacityMl,
		"transmission_fluid_capacity_ml": in.TransmissionFluidCapacityMl,
		"differential_fluid_capacity_ml": in.DifferentialFluidCapacityMl,
		"brake_fluid_capacity_ml":        in.BrakeFluidCapacityMl,
		"coolant_capacity_ml":            in.CoolantCapacityMl,
	} {
		v.Check(ml != nil && *ml <= 0, field, "validation.positive")
	}
	v.Check(in.WheelLugTorqueNm != nil && *in.WheelLugTorqueNm <= 0, "wheel_lug_torque_nm", "validation.positive")
	for field, bar := range map[string]*float64{
		"tire_pressure_front_bar": in.TirePressureFrontBar, "tire_pressure_rear_bar": in.TirePressureRearBar,
		"tire_pressure_front_max_bar": in.TirePressureFrontMaxBar, "tire_pressure_rear_max_bar": in.TirePressureRearMaxBar,
	} {
		v.Check(bar != nil && (*bar <= 0 || *bar > 10), field, "validation.range")
	}
	// A maximum needs a lower value and must not be below it.
	for field, r := range map[string][2]*float64{
		"tire_pressure_front_max_bar": {in.TirePressureFrontBar, in.TirePressureFrontMaxBar},
		"tire_pressure_rear_max_bar":  {in.TirePressureRearBar, in.TirePressureRearMaxBar},
	} {
		v.Check(r[1] != nil && (r[0] == nil || *r[1] < *r[0]), field, "validation.range")
	}
	texts := map[string]*string{
		"engine_oil_viscosity": &in.EngineOilViscosity, "engine_oil_spec": &in.EngineOilSpec,
		"transmission_fluid_spec": &in.TransmissionFluidSpec, "differential_fluid_spec": &in.DifferentialFluidSpec,
		"brake_fluid_spec": &in.BrakeFluidSpec, "coolant_spec": &in.CoolantSpec,
	}
	for field, p := range texts {
		*p = strings.TrimSpace(*p)
		v.Check(utf8.RuneCountInString(*p) > 120, field, "validation.length")
	}
	if in.Motorcycle != nil {
		in.Motorcycle.validate(&v)
	}
	if in.Parts != nil {
		in.Parts.validate(&v)
	}
	if in.Suspension != nil {
		in.Suspension.validate(&v)
	}
	meta := validateMeta(&v, in.Meta, in.filled())
	if err := v.Err(); err != nil {
		return store.VehicleSpec{}, err
	}
	var out store.VehicleSpec
	err := s.DB.WithTx(ctx, func(tx *sql.Tx) error {
		q := store.New(tx)
		// Groups the request omits keep their stored meta entries.
		if omitted := in.omittedGroupFields(); len(omitted) > 0 {
			cur, err := q.GetVehicleSpecs(ctx, vehicleID)
			if err != nil {
				return err
			}
			stored := ParseSpecsMeta(cur.SpecsMeta)
			for _, k := range omitted {
				if m, ok := stored[k]; ok {
					meta[k] = m
				}
			}
		}
		b, err := json.Marshal(meta)
		if err != nil {
			return err
		}
		if out, err = s.putSpecs(ctx, q, vehicleID, in, string(b)); err != nil {
			return err
		}
		if m := in.Motorcycle; m != nil {
			out, err = q.UpdateMotorcycleSpecs(ctx, store.UpdateMotorcycleSpecsParams{
				FinalDrive: nullStringPtr(m.FinalDrive), SprocketFrontTeeth: nullInt(m.SprocketFrontTeeth), SprocketRearTeeth: nullInt(m.SprocketRearTeeth),
				ChainSize: m.ChainSize, ChainLinks: nullInt(m.ChainLinks), ForkOilSpec: m.ForkOilSpec, ForkOilCapacityMl: nullInt(m.ForkOilCapacityMl),
				ValveClearanceIntakeMinMm: nullFloat(m.ValveClearanceIntakeMinMm), ValveClearanceIntakeMaxMm: nullFloat(m.ValveClearanceIntakeMaxMm),
				ValveClearanceExhaustMinMm: nullFloat(m.ValveClearanceExhaustMinMm), ValveClearanceExhaustMaxMm: nullFloat(m.ValveClearanceExhaustMaxMm),
				VehicleID: vehicleID,
			})
			if err != nil {
				return err
			}
		}
		if p := in.Parts; p != nil {
			out, err = q.UpdatePartsSpecs(ctx, store.UpdatePartsSpecsParams{
				TireSizeFront: p.TireSizeFront, TireSizeRear: p.TireSizeRear, SparkPlugType: p.SparkPlugType,
				SparkPlugGapMinMm: nullFloat(p.SparkPlugGapMinMm), SparkPlugGapMaxMm: nullFloat(p.SparkPlugGapMaxMm),
				SparkPlugCount: nullInt(p.SparkPlugCount), OilFilterPartNumber: p.OilFilterPartNumber, VehicleID: vehicleID,
			})
			if err != nil {
				return err
			}
		}
		if m := in.Suspension; m != nil {
			out, err = q.UpdateSuspensionSpecs(ctx, store.UpdateSuspensionSpecsParams{
				PreloadFront: m.PreloadFront, PreloadRear: m.PreloadRear,
				CompressionFrontClicks: nullInt(m.CompressionFrontClicks), CompressionRearClicks: nullInt(m.CompressionRearClicks),
				ReboundFrontClicks: nullInt(m.ReboundFrontClicks), ReboundRearClicks: nullInt(m.ReboundRearClicks),
				SagFrontMm: nullFloat(m.SagFrontMm), SagRearMm: nullFloat(m.SagRearMm), VehicleID: vehicleID,
			})
		}
		return err
	})
	if errors.Is(err, sql.ErrNoRows) {
		return store.VehicleSpec{}, apperr.NotFound()
	}
	return out, err
}

func (s *Service) putSpecs(ctx context.Context, q *store.Queries, vehicleID int64, in Specs, meta string) (store.VehicleSpec, error) {
	return q.UpdateVehicleSpecs(ctx, store.UpdateVehicleSpecsParams{
		EngineOilViscosity: in.EngineOilViscosity, EngineOilSpec: in.EngineOilSpec, EngineOilCapacityMl: nullInt(in.EngineOilCapacityMl),
		TransmissionFluidSpec: in.TransmissionFluidSpec, TransmissionFluidCapacityMl: nullInt(in.TransmissionFluidCapacityMl),
		DifferentialFluidSpec: in.DifferentialFluidSpec, DifferentialFluidCapacityMl: nullInt(in.DifferentialFluidCapacityMl),
		BrakeFluidSpec: in.BrakeFluidSpec, BrakeFluidCapacityMl: nullInt(in.BrakeFluidCapacityMl),
		CoolantSpec: in.CoolantSpec, CoolantCapacityMl: nullInt(in.CoolantCapacityMl),
		WheelLugTorqueNm: nullFloat(in.WheelLugTorqueNm), TirePressureFrontBar: nullFloat(in.TirePressureFrontBar),
		TirePressureRearBar: nullFloat(in.TirePressureRearBar), TirePressureFrontMaxBar: nullFloat(in.TirePressureFrontMaxBar),
		TirePressureRearMaxBar: nullFloat(in.TirePressureRearMaxBar), SpecsMeta: meta, UpdatedAt: clock.Timestamp(s.Clock.Now()), VehicleID: vehicleID,
	})
}

func validateEntry(label, value string) error {
	var v apperr.Validation
	n := utf8.RuneCountInString(label)
	v.Check(n < 1 || n > 80, "label", "validation.length")
	v.Check(utf8.RuneCountInString(value) > 2000, "value", "validation.length")
	return v.Err()
}

// CreateSpecEntry appends a custom key-value entry.
func (s *Service) CreateSpecEntry(ctx context.Context, vehicleID int64, label, value string) (store.VehicleSpecEntry, error) {
	label, value = strings.TrimSpace(label), strings.TrimSpace(value)
	if err := validateEntry(label, value); err != nil {
		return store.VehicleSpecEntry{}, err
	}
	var out store.VehicleSpecEntry
	err := s.DB.WithTx(ctx, func(tx *sql.Tx) error {
		q := store.New(tx)
		if _, err := Get(ctx, q, vehicleID); err != nil {
			return err
		}
		maxOrder, err := q.MaxSpecEntryOrder(ctx, vehicleID)
		if err != nil {
			return err
		}
		now := clock.Timestamp(s.Clock.Now())
		out, err = q.CreateSpecEntry(ctx, store.CreateSpecEntryParams{
			VehicleID: vehicleID, Label: label, Value: value, SortOrder: maxOrder + 1, CreatedAt: now, UpdatedAt: now,
		})
		return err
	})
	return out, err
}

// GetSpecEntry returns one custom entry.
func (s *Service) GetSpecEntry(ctx context.Context, id int64) (store.VehicleSpecEntry, error) {
	e, err := store.New(s.DB.Reader).GetSpecEntry(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return store.VehicleSpecEntry{}, apperr.NotFound()
	}
	return e, err
}

// UpdateSpecEntry changes label and/or value; nil leaves a field unchanged.
func (s *Service) UpdateSpecEntry(ctx context.Context, id int64, label, value *string) (store.VehicleSpecEntry, error) {
	cur, err := s.GetSpecEntry(ctx, id)
	if err != nil {
		return store.VehicleSpecEntry{}, err
	}
	l, val := cur.Label, cur.Value
	if label != nil {
		l = strings.TrimSpace(*label)
	}
	if value != nil {
		val = strings.TrimSpace(*value)
	}
	if err := validateEntry(l, val); err != nil {
		return store.VehicleSpecEntry{}, err
	}
	return store.New(s.DB.Writer).UpdateSpecEntry(ctx, store.UpdateSpecEntryParams{Label: l, Value: val, UpdatedAt: clock.Timestamp(s.Clock.Now()), ID: id})
}

// DeleteSpecEntry removes an entry (its images are removed by cascade; files after commit).
func (s *Service) DeleteSpecEntry(ctx context.Context, id int64, collect func(ctx context.Context, tx *sql.Tx) ([]string, error)) ([]string, error) {
	var files []string
	err := s.DB.WithTx(ctx, func(tx *sql.Tx) error {
		q := store.New(tx)
		if _, err := q.GetSpecEntry(ctx, id); errors.Is(err, sql.ErrNoRows) {
			return apperr.NotFound()
		} else if err != nil {
			return err
		}
		if collect != nil {
			var err error
			if files, err = collect(ctx, tx); err != nil {
				return err
			}
		}
		return q.DeleteSpecEntry(ctx, id)
	})
	return files, err
}

// ReorderSpecEntries rewrites sort_order; ids must list every entry exactly once.
func (s *Service) ReorderSpecEntries(ctx context.Context, vehicleID int64, ids []int64) ([]store.VehicleSpecEntry, error) {
	var out []store.VehicleSpecEntry
	err := s.DB.WithTx(ctx, func(tx *sql.Tx) error {
		q := store.New(tx)
		if _, err := Get(ctx, q, vehicleID); err != nil {
			return err
		}
		entries, err := q.ListSpecEntries(ctx, vehicleID)
		if err != nil {
			return err
		}
		if !sameIDs(ids, entries) {
			return apperr.Unprocessable("spec_entries.order_mismatch", nil)
		}
		for i, id := range ids {
			if err := q.SetSpecEntryOrder(ctx, store.SetSpecEntryOrderParams{SortOrder: int64(i + 1), ID: id, VehicleID: vehicleID}); err != nil {
				return err
			}
		}
		out, err = q.ListSpecEntries(ctx, vehicleID)
		return err
	})
	return out, err
}

func sameIDs(ids []int64, entries []store.VehicleSpecEntry) bool {
	if len(ids) != len(entries) {
		return false
	}
	seen := make(map[int64]bool, len(ids))
	for _, id := range ids {
		if seen[id] {
			return false
		}
		seen[id] = true
	}
	for _, e := range entries {
		if !seen[e.ID] {
			return false
		}
	}
	return true
}
