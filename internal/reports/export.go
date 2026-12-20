package reports

import (
	"context"
	"database/sql"
	"encoding/csv"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"

	"github.com/app-torq/torq/internal/i18n"
	"github.com/app-torq/torq/internal/repairs"
	"github.com/app-torq/torq/internal/servicelog"
	"github.com/app-torq/torq/internal/store"
	"github.com/app-torq/torq/internal/vehicles"
)

func sqlStr(s string) sql.NullString { return sql.NullString{String: s, Valid: true} }

// ExportOptions control what a history export contains (FR-047).
type ExportOptions struct {
	IncludeCosts bool
	IncludeNotes bool
	// The Omit fields leave out what the reader's role doesn't see (#49).
	OmitServices, OmitRepairs, OmitAttachments, OmitVehicleIDs bool
	OmitAccessories                                            bool
	OmitServicePlan                                            bool
	OmitTyres                                                  bool
	// IncludeFuel adds the fill-ups (#217); opt-in so share links never get them.
	IncludeFuel bool
	Locale      i18n.Locale // localizes built-in category names
}

// History is the torq.vehicle-history/v1 document (research R19).
type History struct {
	Schema   string           `json:"schema"`
	Instance HistoryInstance  `json:"instance"`
	Vehicle  HistoryVehicle   `json:"vehicle"`
	Specs    map[string]any   `json:"specs"`
	Entries  []HistoryEntry   `json:"spec_entries"`
	Services []HistoryService `json:"service_logs"`
	Repairs  []HistoryRepair  `json:"repairs"`
	// Accessories fitted to the vehicle, removed ones included (#56).
	Accessories []HistoryAccessory `json:"accessories"`
	// ServicePlan is the intervals from the owner's manual (#28).
	ServicePlan []HistoryPlanItem `json:"service_plan"`
	// TyreSets and TyreSwaps belong to the vehicle (#104).
	TyreSets  []HistoryTyreSet  `json:"tyre_sets,omitempty"`
	TyreSwaps []HistoryTyreSwap `json:"tyre_swaps,omitempty"`
	// SpareWheel is the vehicle's spare wheel, if recorded (#236).
	SpareWheel *HistorySpareWheel `json:"spare_wheel,omitempty"`
	// FillUps are the vehicle's fuel fill-ups, oldest first (#217).
	FillUps []HistoryFillUp `json:"fill_ups,omitempty"`
}

// HistoryFillUp is one fuel fill-up (#217). Costs and notes follow the
// export options.
type HistoryFillUp struct {
	ID             int64    `json:"id"`
	Date           string   `json:"date"`
	OdometerKm     *int64   `json:"odometer_km"`
	VolumeMl       int64    `json:"volume_ml"`
	PricePerLCents *float64 `json:"price_per_l_cents,omitempty"`
	TotalCostCents *int64   `json:"total_cost_cents,omitempty"`
	FullTank       bool     `json:"full_tank"`
	MissedPrevious bool     `json:"missed_previous"`
	Notes          string   `json:"notes,omitempty"`
}

// HistoryPlanItem is one item of the vehicle's service plan. CategoryKey is
// the built-in key, empty for custom categories.
type HistoryPlanItem struct {
	CategoryKey    string `json:"category_key"`
	CategoryName   string `json:"category_name"`
	IntervalKm     *int64 `json:"interval_km"`
	IntervalMonths *int64 `json:"interval_months"`
	IntervalHours  *int64 `json:"interval_hours"`
	Note           string `json:"note"`
}

// HistoryInstance names the torq instance the history comes from (#32).
type HistoryInstance struct {
	Name string `json:"name"`
}

type HistoryVehicle struct {
	ID                int64   `json:"id"`
	VehicleType       string  `json:"vehicle_type"`
	Make              string  `json:"make"`
	Model             string  `json:"model"`
	ChassisCode       string  `json:"chassis_code"`
	ModelYear         *int64  `json:"model_year"`
	EngineCode        string  `json:"engine_code"`
	VIN               *string `json:"vin"`
	LicensePlate      *string `json:"license_plate"`
	CurrentOdometerKm int64   `json:"current_odometer_km"`
	HSN               *string `json:"hsn"`
	TSN               *string `json:"tsn"`
	DisplacementCC    *int64  `json:"displacement_cc"`
	PowerKW           *int64  `json:"power_kw"`
	PowerW            *int64  `json:"power_w"`
	FuelType          *string `json:"fuel_type"`
	// OdometerUnit is how the vehicle's odometer reads; distances stay in km.
	OdometerUnit string `json:"odometer_unit"`
	// DisplacementUnit and PowerUnit are the vehicle's display units; null
	// means the user's preference.
	DisplacementUnit *string `json:"displacement_unit"`
	PowerUnit        *string `json:"power_unit"`
	// HasOdometer is false for vehicles tracked by hours only; their
	// distances are 0 and mean nothing.
	HasOdometer bool               `json:"has_odometer"`
	HourMeters  []HistoryHourMeter `json:"hour_meters"`
	// FuelLogging is the vehicle's fuel logging switch (#217).
	FuelLogging bool `json:"fuel_logging"`
}

// HistoryHourMeter is a vehicle's hour meter with its current hours.
type HistoryHourMeter struct {
	ID           int64   `json:"id"`
	Name         string  `json:"name"`
	CurrentHours float64 `json:"current_hours"`
}

// HistoryReading is the hours of an hour meter recorded on an entry.
type HistoryReading struct {
	HourMeterID int64   `json:"hour_meter_id"`
	Hours       float64 `json:"hours"`
}

func readingsOf(in []vehicles.HoursReading) []HistoryReading {
	out := make([]HistoryReading, 0, len(in))
	for _, r := range in {
		out = append(out, HistoryReading{HourMeterID: r.MeterID, Hours: vehicles.TenthsToHours(r.HoursTenths)})
	}
	return out
}

type HistoryEntry struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

type HistoryAttachment struct {
	OriginalName string `json:"original_name"`
	MimeType     string `json:"mime_type"`
	SizeBytes    int64  `json:"size_bytes"`
	Caption      string `json:"caption"`
}

type HistoryServiceItem struct {
	CategoryKey           string  `json:"category_key,omitempty"`
	Category              string  `json:"category"`
	Name                  string  `json:"name"`
	Brand                 string  `json:"brand"`
	Specification         string  `json:"specification"`
	QuantityMl            *int64  `json:"quantity_ml"`
	QuantityUnit          *string `json:"quantity_unit"`
	OEMPartNumber         string  `json:"oem_part_number"`
	AftermarketPartNumber string  `json:"aftermarket_part_number"`
	CostCents             *int64  `json:"cost_cents,omitempty"`
	CostType              string  `json:"cost_type"`
	Axle                  *string `json:"axle"`
}

type HistoryService struct {
	ID               int64                `json:"id"`
	Date             string               `json:"service_date"`
	OdometerKm       int64                `json:"odometer_km"`
	OdometerRecorded bool                 `json:"odometer_recorded"`
	MeterReadings    []HistoryReading     `json:"meter_readings"`
	Notes            string               `json:"notes,omitempty"`
	ExtraCostCents   *int64               `json:"extra_cost_cents,omitempty"`
	ExtraCostLabel   string               `json:"extra_cost_label,omitempty"`
	TotalCents       *int64               `json:"total_cents,omitempty"`
	Items            []HistoryServiceItem `json:"items"`
	Attachments      []HistoryAttachment  `json:"attachments"`
}

type HistoryTorque struct {
	Label   string  `json:"label"`
	ValueNm float64 `json:"value_nm"`
	Note    string  `json:"note"`
}

type HistoryPart struct {
	Name                  string `json:"name"`
	OEMPartNumber         string `json:"oem_part_number"`
	AftermarketBrand      string `json:"aftermarket_brand"`
	AftermarketPartNumber string `json:"aftermarket_part_number"`
	Quantity              int64  `json:"quantity"`
	UnitCostCents         *int64 `json:"unit_cost_cents,omitempty"`
	CostType              string `json:"cost_type"`
	Status                string `json:"status"`
}

type HistoryWorkLogEntry struct {
	LoggedOn        string `json:"logged_on"`
	DurationMinutes *int64 `json:"duration_minutes"`
	Note            string `json:"note,omitempty"`
}

type HistoryRepair struct {
	ID               int64                 `json:"id"`
	Title            string                `json:"title"`
	StartedOn        *string               `json:"started_on"`
	CompletedOn      string                `json:"completed_on"`
	OdometerKm       int64                 `json:"completion_odometer_km"`
	OdometerRecorded bool                  `json:"completion_odometer_recorded"`
	MeterReadings    []HistoryReading      `json:"completion_meter_readings"`
	Symptom          string                `json:"symptom"`
	RootCause        string                `json:"root_cause"`
	Procedure        string                `json:"procedure_notes,omitempty"`
	SpecialTools     string                `json:"special_tools"`
	FaultCodes       []string              `json:"fault_codes"`
	TorqueSpecs      []HistoryTorque       `json:"torque_specs"`
	Parts            []HistoryPart         `json:"parts"`
	PartsTotal       *int64                `json:"parts_total_cents,omitempty"`
	TotalMinutes     int64                 `json:"total_minutes"`
	WorkLog          []HistoryWorkLogEntry `json:"work_log"`
	Attachments      []HistoryAttachment   `json:"attachments"`
}

// HistoryAccessory is an accessory with its reading at installation.
type HistoryAccessory struct {
	ID                    int64            `json:"id"`
	Name                  string           `json:"name"`
	Manufacturer          string           `json:"manufacturer"`
	Model                 string           `json:"model"`
	PartNumber            string           `json:"part_number"`
	Supplier              string           `json:"supplier"`
	PurchasedOn           *string          `json:"purchased_on"`
	InstalledOn           string           `json:"installed_on"`
	RemovedOn             *string          `json:"removed_on"`
	WarrantyUntil         *string          `json:"warranty_until"`
	InstalledOdometerKm   *int64           `json:"installed_odometer_km"`
	InstalledHours        []HistoryReading `json:"installed_meter_readings"`
	PartCostCents         *int64           `json:"part_cost_cents,omitempty"`
	InstallationCostCents *int64           `json:"installation_cost_cents,omitempty"`
	TotalCents            *int64           `json:"total_cents,omitempty"`
	// What was received back on removal (with costs) and the readings at
	// removal (#79).
	RefundCents       *int64              `json:"refund_cents,omitempty"`
	RemovedOdometerKm *int64              `json:"removed_odometer_km"`
	RemovedHours      []HistoryReading    `json:"removed_meter_readings"`
	Notes             string              `json:"notes,omitempty"`
	Attachments       []HistoryAttachment `json:"attachments"`
}

// HistoryTyreTread is the latest tread depth measurement on an exported tyre set (#104).
type HistoryTyreTread struct {
	MeasuredOn   string   `json:"measured_on"`
	MinDepthMM   *float64 `json:"min_depth_mm"`
	FrontLeftMM  *float64 `json:"front_left_mm"`
	FrontRightMM *float64 `json:"front_right_mm"`
	RearLeftMM   *float64 `json:"rear_left_mm"`
	RearRightMM  *float64 `json:"rear_right_mm"`
	FrontMM      *float64 `json:"front_mm"`
	RearMM       *float64 `json:"rear_mm"`
}

// HistoryTyreSet is a tyre and wheel set belonging to the vehicle (#104).
type HistoryTyreSet struct {
	ID              int64   `json:"id"`
	Name            string  `json:"name"`
	Season          string  `json:"season"`
	Brand           string  `json:"brand"`
	Model           string  `json:"model"`
	SizeFront       string  `json:"size_front"`
	SizeRear        string  `json:"size_rear"`
	DotFront        string  `json:"dot_front"`
	DotRear         string  `json:"dot_rear"`
	WheelDetails    string  `json:"wheel_details"`
	StorageLocation string  `json:"storage_location"`
	PurchaseDate    *string `json:"purchase_date"`
	// PurchaseCostCents is the tyres cost, WheelsCostCents the wheels (rims)
	// cost, TotalCents their sum (#146); all only with costs.
	PurchaseCostCents *int64              `json:"purchase_cost_cents,omitempty"`
	WheelsCostCents   *int64              `json:"wheels_cost_cents,omitempty"`
	TotalCents        *int64              `json:"total_cents,omitempty"`
	Retired           bool                `json:"retired"`
	Mounted           bool                `json:"mounted"`
	MountedAxle       *string             `json:"mounted_axle"`
	DistanceKm        *int64              `json:"distance_km"`
	LatestTread       *HistoryTyreTread   `json:"latest_tread"`
	Notes             string              `json:"notes,omitempty"`
	Attachments       []HistoryAttachment `json:"attachments"`
}

// HistorySpareWheel is the vehicle's spare wheel (#236). Kind, WheelType and
// Location are the stored keys; values are metric.
type HistorySpareWheel struct {
	Kind              string   `json:"kind"`
	Brand             string   `json:"brand"`
	Model             string   `json:"model"`
	Size              string   `json:"size"`
	Dot               string   `json:"dot"`
	TreadMM           *float64 `json:"tread_mm"`
	WheelType         *string  `json:"wheel_type"`
	WheelSize         string   `json:"wheel_size"`
	Location          *string  `json:"location"`
	PressureBar       *float64 `json:"pressure_bar"`
	MaxSpeedKmh       *int64   `json:"max_speed_kmh"`
	PurchaseDate      *string  `json:"purchase_date"`
	PurchaseCostCents *int64   `json:"purchase_cost_cents,omitempty"`
	LastCheckedOn     *string  `json:"last_checked_on"`
	Notes             string   `json:"notes,omitempty"`
}

// HistoryTyreSwap is a seasonal mount, swap, or unmount event (#104).
type HistoryTyreSwap struct {
	ID               int64            `json:"id"`
	MountedSetID     *int64           `json:"mounted_set_id"`
	MountedSetName   string           `json:"mounted_set_name"`
	UnmountedSetID   *int64           `json:"unmounted_set_id"`
	UnmountedSetName string           `json:"unmounted_set_name"`
	Axle             string           `json:"axle"`
	SwappedOn        string           `json:"swapped_on"`
	OdometerKm       *int64           `json:"odometer_km"`
	Hours            []HistoryReading `json:"meter_readings"`
	Notes            string           `json:"notes,omitempty"`
}

func ptrI(n sql.NullInt64) *int64 {
	if !n.Valid {
		return nil
	}
	v := n.Int64
	return &v
}

func ptrS(n sql.NullString) *string {
	if !n.Valid {
		return nil
	}
	v := n.String
	return &v
}

func ptrF(n sql.NullFloat64) any {
	if !n.Valid {
		return nil
	}
	return n.Float64
}

func ptrFloat(n sql.NullFloat64) *float64 {
	if !n.Valid {
		return nil
	}
	v := n.Float64
	return &v
}

func attachmentsOf(rows []store.Attachment) []HistoryAttachment {
	out := make([]HistoryAttachment, 0, len(rows))
	for _, a := range rows {
		out = append(out, HistoryAttachment{OriginalName: a.OriginalName, MimeType: a.MimeType, SizeBytes: a.SizeBytes, Caption: a.Caption})
	}
	return out
}

// History builds the complete history document for one vehicle.
func (s *Service) History(ctx context.Context, vehicleID int64, opt ExportOptions) (History, error) {
	v, err := s.Vehicles.Get(ctx, vehicleID)
	if err != nil {
		return History{}, err
	}
	q := store.New(s.DB.Reader)
	spec, entries, err := s.Vehicles.GetSpecs(ctx, vehicleID)
	if err != nil {
		return History{}, err
	}
	settings, err := q.GetInstanceSettings(ctx)
	if err != nil {
		return History{}, err
	}
	h := History{
		Schema:   "torq.vehicle-history/v1",
		Instance: HistoryInstance{Name: settings.BrandName},
		Vehicle: HistoryVehicle{ID: v.ID, VehicleType: v.VehicleType, Make: v.Make, Model: v.Model, ChassisCode: v.ChassisCode, ModelYear: ptrI(v.ModelYear),
			EngineCode: v.EngineCode, VIN: ptrS(v.Vin), LicensePlate: ptrS(v.LicensePlate), CurrentOdometerKm: v.CurrentOdometerKm,
			HSN: ptrS(v.Hsn), TSN: ptrS(v.Tsn), DisplacementCC: ptrI(v.DisplacementCc), PowerKW: ptrI(v.PowerKw), PowerW: ptrI(v.PowerW), FuelType: ptrS(v.FuelType),
			OdometerUnit: v.OdometerUnit, DisplacementUnit: ptrS(v.DisplacementUnit), PowerUnit: ptrS(v.PowerUnit),
			HasOdometer: v.HasOdometer == 1, FuelLogging: v.FuelLogging == 1, HourMeters: []HistoryHourMeter{}},
		Specs: map[string]any{
			"engine_oil_viscosity": spec.EngineOilViscosity, "engine_oil_spec": spec.EngineOilSpec, "engine_oil_capacity_ml": ptrI(spec.EngineOilCapacityMl),
			"transmission_fluid_spec": spec.TransmissionFluidSpec, "transmission_fluid_capacity_ml": ptrI(spec.TransmissionFluidCapacityMl),
			"differential_fluid_spec": spec.DifferentialFluidSpec, "differential_fluid_capacity_ml": ptrI(spec.DifferentialFluidCapacityMl),
			"brake_fluid_spec": spec.BrakeFluidSpec, "brake_fluid_capacity_ml": ptrI(spec.BrakeFluidCapacityMl),
			"coolant_spec": spec.CoolantSpec, "coolant_capacity_ml": ptrI(spec.CoolantCapacityMl),
			"wheel_lug_torque_nm": ptrF(spec.WheelLugTorqueNm), "tire_pressure_front_bar": ptrF(spec.TirePressureFrontBar),
			"tire_pressure_rear_bar": ptrF(spec.TirePressureRearBar), "tire_pressure_front_max_bar": ptrF(spec.TirePressureFrontMaxBar),
			"tire_pressure_rear_max_bar": ptrF(spec.TirePressureRearMaxBar),
			// Motorcycle fields (#28), stored for every vehicle type.
			"final_drive": ptrS(spec.FinalDrive), "sprocket_front_teeth": ptrI(spec.SprocketFrontTeeth),
			"sprocket_rear_teeth": ptrI(spec.SprocketRearTeeth), "chain_size": spec.ChainSize, "chain_links": ptrI(spec.ChainLinks),
			"fork_oil_spec": spec.ForkOilSpec, "fork_oil_capacity_ml": ptrI(spec.ForkOilCapacityMl),
			"valve_clearance_intake_min_mm": ptrF(spec.ValveClearanceIntakeMinMm), "valve_clearance_intake_max_mm": ptrF(spec.ValveClearanceIntakeMaxMm),
			"valve_clearance_exhaust_min_mm": ptrF(spec.ValveClearanceExhaustMinMm), "valve_clearance_exhaust_max_mm": ptrF(spec.ValveClearanceExhaustMaxMm),
			// Parts for every vehicle type and the suspension setup (#28).
			"tire_size_front": spec.TireSizeFront, "tire_size_rear": spec.TireSizeRear, "spark_plug_type": spec.SparkPlugType,
			"spark_plug_gap_min_mm": ptrF(spec.SparkPlugGapMinMm), "spark_plug_gap_max_mm": ptrF(spec.SparkPlugGapMaxMm),
			"spark_plug_count": ptrI(spec.SparkPlugCount), "oil_filter_part_number": spec.OilFilterPartNumber,
			"preload_front": spec.PreloadFront, "preload_rear": spec.PreloadRear,
			"compression_front_clicks": ptrI(spec.CompressionFrontClicks), "compression_rear_clicks": ptrI(spec.CompressionRearClicks),
			"rebound_front_clicks": ptrI(spec.ReboundFrontClicks), "rebound_rear_clicks": ptrI(spec.ReboundRearClicks),
			"sag_front_mm": ptrF(spec.SagFrontMm), "sag_rear_mm": ptrF(spec.SagRearMm),
		},
		Entries: []HistoryEntry{}, Services: []HistoryService{}, Repairs: []HistoryRepair{}, Accessories: []HistoryAccessory{},
		ServicePlan: []HistoryPlanItem{},
	}
	for _, e := range entries {
		h.Entries = append(h.Entries, HistoryEntry{Label: e.Label, Value: e.Value})
	}
	meters, err := vehicles.MetersFor(ctx, q, []int64{vehicleID})
	if err != nil {
		return History{}, err
	}
	for _, m := range meters[vehicleID] {
		h.Vehicle.HourMeters = append(h.Vehicle.HourMeters, HistoryHourMeter{ID: m.ID, Name: m.Name, CurrentHours: vehicles.TenthsToHours(m.CurrentHoursTenths)})
	}

	cats, err := s.categoryNames(ctx, q, opt.Locale)
	if err != nil {
		return History{}, err
	}
	if !opt.OmitServicePlan {
		plan, err := q.ListServicePlanItems(ctx, vehicleID)
		if err != nil {
			return History{}, err
		}
		for _, it := range plan {
			c, err := q.GetCategory(ctx, it.ServiceCategoryID)
			if err != nil {
				return History{}, err
			}
			h.ServicePlan = append(h.ServicePlan, HistoryPlanItem{CategoryKey: c.BuiltinKey.String, CategoryName: cats[it.ServiceCategoryID].name,
				IntervalKm: ptrI(it.IntervalKm), IntervalMonths: ptrI(it.IntervalMonths), IntervalHours: ptrI(it.IntervalHours), Note: it.Note})
		}
	}
	logs, _, err := s.ServiceLog.List(ctx, servicelog.Filter{VehicleID: vehicleID, Limit: 1 << 30})
	if err != nil {
		return History{}, err
	}
	if opt.OmitServices {
		logs = nil
	}
	for _, l := range logs {
		atts, err := q.ListAttachmentsForServiceLog(ctx, sql.NullInt64{Int64: l.ID, Valid: true})
		if err != nil {
			return History{}, err
		}
		hs := HistoryService{ID: l.ID, Date: l.ServiceDate, OdometerKm: l.OdometerKm, OdometerRecorded: l.OdometerRecorded == 1,
			MeterReadings: readingsOf(l.MeterReadings), Items: []HistoryServiceItem{}, Attachments: attachmentsOf(atts)}
		if opt.IncludeNotes {
			hs.Notes = l.Notes
		}
		if opt.IncludeCosts {
			extra, total := l.ExtraCostCents, l.TotalCents()
			hs.ExtraCostCents, hs.TotalCents, hs.ExtraCostLabel = &extra, &total, l.ExtraCostLabel
		}
		for _, it := range l.Items {
			cat := cats[it.CategoryID]
			item := HistoryServiceItem{CategoryKey: cat.key, Category: cat.name, Name: it.Name, Brand: it.Brand, Specification: it.Specification,
				QuantityMl: ptrI(it.QuantityMl), QuantityUnit: ptrS(it.QuantityUnit), OEMPartNumber: it.OemPartNumber,
				AftermarketPartNumber: it.AftermarketPartNumber, CostType: it.CostType, Axle: ptrS(it.Axle)}
			if opt.IncludeCosts {
				item.CostCents = ptrI(it.CostCents)
			}
			hs.Items = append(hs.Items, item)
		}
		h.Services = append(h.Services, hs)
	}

	reps, _, err := s.Repairs.List(ctx, repairs.Filter{VehicleID: vehicleID, Statuses: []string{repairs.StatusCompleted}, Limit: 1 << 30})
	if err != nil {
		return History{}, err
	}
	if opt.OmitRepairs {
		reps = nil
	}
	for _, summary := range reps {
		r, err := s.Repairs.Get(ctx, summary.ID)
		if err != nil {
			return History{}, err
		}
		atts, err := q.ListAttachmentsForRepair(ctx, sql.NullInt64{Int64: r.ID, Valid: true})
		if err != nil {
			return History{}, err
		}
		hr := HistoryRepair{ID: r.ID, Title: r.Title, StartedOn: ptrS(r.StartedOn), CompletedOn: r.CompletedOn.String,
			OdometerKm: r.CompletionOdometerKm.Int64, OdometerRecorded: r.CompletionOdometerRecorded == 1,
			MeterReadings: readingsOf(r.CompletionMeterReadings), Symptom: r.Symptom, RootCause: r.RootCause, SpecialTools: r.SpecialTools,
			FaultCodes: r.FaultCodes, TorqueSpecs: []HistoryTorque{}, Parts: []HistoryPart{},
			TotalMinutes: r.TotalMinutes, WorkLog: []HistoryWorkLogEntry{}, Attachments: attachmentsOf(atts)}
		if hr.FaultCodes == nil {
			hr.FaultCodes = []string{}
		}
		if opt.IncludeNotes {
			hr.Procedure = r.ProcedureNotes
		}
		if opt.IncludeCosts {
			total := r.Totals.TotalCents
			hr.PartsTotal = &total
		}
		for _, ts := range r.TorqueSpecs {
			hr.TorqueSpecs = append(hr.TorqueSpecs, HistoryTorque{Label: ts.Label, ValueNm: ts.ValueNm, Note: ts.Note})
		}
		for _, p := range r.Parts {
			hp := HistoryPart{Name: p.Name, OEMPartNumber: p.OemPartNumber, AftermarketBrand: p.AftermarketBrand,
				AftermarketPartNumber: p.AftermarketPartNumber, Quantity: p.Quantity, CostType: p.CostType, Status: p.Status}
			if opt.IncludeCosts {
				hp.UnitCostCents = ptrI(p.UnitCostCents)
			}
			hr.Parts = append(hr.Parts, hp)
		}
		for _, wl := range r.WorkLog {
			entry := HistoryWorkLogEntry{
				LoggedOn:        wl.LoggedOn,
				DurationMinutes: ptrI(wl.DurationMinutes),
			}
			if opt.IncludeNotes {
				entry.Note = wl.Note
			}
			hr.WorkLog = append(hr.WorkLog, entry)
		}
		h.Repairs = append(h.Repairs, hr)
	}
	if !opt.OmitAccessories && s.Accessories != nil {
		if err := s.addAccessories(ctx, q, vehicleID, opt, &h); err != nil {
			return History{}, err
		}
	}
	if !opt.OmitTyres && s.Tyres != nil {
		if err := s.addTyres(ctx, q, vehicleID, opt, &h); err != nil {
			return History{}, err
		}
	}
	if opt.IncludeFuel {
		if err := addFillUps(ctx, q, vehicleID, opt, &h); err != nil {
			return History{}, err
		}
	}
	if opt.OmitVehicleIDs {
		h.Vehicle.VIN, h.Vehicle.LicensePlate = nil, nil
	}
	if opt.OmitAttachments {
		for i := range h.Services {
			h.Services[i].Attachments = []HistoryAttachment{}
		}
		for i := range h.Repairs {
			h.Repairs[i].Attachments = []HistoryAttachment{}
		}
		for i := range h.Accessories {
			h.Accessories[i].Attachments = []HistoryAttachment{}
		}
		for i := range h.TyreSets {
			h.TyreSets[i].Attachments = []HistoryAttachment{}
		}
	}
	return h, nil
}

// addFillUps adds the vehicle's fill-ups, oldest first.
func addFillUps(ctx context.Context, q *store.Queries, vehicleID int64, opt ExportOptions, h *History) error {
	rows, err := q.ListFuelFillUpsForVehicle(ctx, vehicleID)
	if err != nil {
		return err
	}
	slices.Reverse(rows) // the query returns newest first (fill_date, id)
	for _, f := range rows {
		hf := HistoryFillUp{ID: f.ID, Date: f.FillDate, OdometerKm: ptrI(f.OdometerKm), VolumeMl: f.VolumeMl,
			FullTank: f.FullTank == 1, MissedPrevious: f.MissedPrevious == 1}
		if opt.IncludeCosts {
			hf.PricePerLCents, hf.TotalCostCents = ptrFloat(f.PricePerLCents), ptrI(f.TotalCostCents)
		}
		if opt.IncludeNotes {
			hf.Notes = f.Notes
		}
		h.FillUps = append(h.FillUps, hf)
	}
	return nil
}

func (s *Service) addAccessories(ctx context.Context, q *store.Queries, vehicleID int64, opt ExportOptions, h *History) error {
	list, err := s.Accessories.List(ctx, vehicleID)
	if err != nil {
		return err
	}
	for _, a := range list {
		atts, err := q.ListAttachmentsForAccessory(ctx, sql.NullInt64{Int64: a.ID, Valid: true})
		if err != nil {
			return err
		}
		ha := HistoryAccessory{ID: a.ID, Name: a.Name, Manufacturer: a.Manufacturer, Model: a.Model, PartNumber: a.PartNumber,
			Supplier: a.Supplier, PurchasedOn: ptrS(a.PurchasedOn), InstalledOn: a.InstalledOn, RemovedOn: ptrS(a.RemovedOn),
			WarrantyUntil: ptrS(a.WarrantyUntil), InstalledOdometerKm: ptrI(a.InstalledOdometerKm), InstalledHours: []HistoryReading{},
			RemovedOdometerKm: ptrI(a.RemovedOdometerKm), RemovedHours: []HistoryReading{}, Attachments: attachmentsOf(atts)}
		if r := a.Hours(); r != nil {
			ha.InstalledHours = readingsOf([]vehicles.HoursReading{*r})
		}
		if r := a.RemovedHours(); r != nil {
			ha.RemovedHours = readingsOf([]vehicles.HoursReading{*r})
		}
		if opt.IncludeNotes {
			ha.Notes = a.Notes
		}
		if opt.IncludeCosts {
			total := a.TotalCents()
			ha.PartCostCents, ha.InstallationCostCents, ha.TotalCents = ptrI(a.PartCostCents), ptrI(a.InstallationCostCents), &total
			ha.RefundCents = ptrI(a.RefundCents)
		}
		h.Accessories = append(h.Accessories, ha)
	}
	return nil
}

func (s *Service) addTyres(ctx context.Context, q *store.Queries, vehicleID int64, opt ExportOptions, h *History) error {
	sets, err := s.Tyres.ListSets(ctx, vehicleID)
	if err != nil {
		return err
	}
	for _, ts := range sets {
		atts, err := q.ListAttachmentsForTyreSet(ctx, sql.NullInt64{Int64: ts.ID, Valid: true})
		if err != nil {
			return err
		}
		ht := HistoryTyreSet{
			ID:              ts.ID,
			Name:            ts.Name,
			Season:          ts.Season,
			Brand:           ts.Brand,
			Model:           ts.Model,
			SizeFront:       ts.SizeFront,
			SizeRear:        ts.SizeRear,
			DotFront:        ts.DotFront,
			DotRear:         ts.DotRear,
			WheelDetails:    ts.WheelDetails,
			StorageLocation: ts.StorageLocation,
			PurchaseDate:    ptrS(ts.PurchaseDate),
			Retired:         ts.Retired == 1,
			Mounted:         ts.Mounted,
			MountedAxle:     ts.MountedAxle,
			DistanceKm:      ts.DistanceKm,
			Attachments:     attachmentsOf(atts),
		}
		if opt.IncludeCosts {
			ht.PurchaseCostCents, ht.WheelsCostCents = ptrI(ts.PurchaseCostCents), ptrI(ts.WheelsCostCents)
			if ts.PurchaseCostCents.Valid || ts.WheelsCostCents.Valid {
				total := ts.TotalCents()
				ht.TotalCents = &total
			}
		}
		if opt.IncludeNotes {
			ht.Notes = ts.Notes
		}
		if ts.LatestTread != nil {
			m := ts.LatestTread
			ht.LatestTread = &HistoryTyreTread{
				MeasuredOn:   m.MeasuredOn,
				MinDepthMM:   m.MinDepthMM(),
				FrontLeftMM:  ptrFloat(m.FrontLeftMm),
				FrontRightMM: ptrFloat(m.FrontRightMm),
				RearLeftMM:   ptrFloat(m.RearLeftMm),
				RearRightMM:  ptrFloat(m.RearRightMm),
				FrontMM:      ptrFloat(m.FrontMm),
				RearMM:       ptrFloat(m.RearMm),
			}
		}
		h.TyreSets = append(h.TyreSets, ht)
	}
	swaps, err := s.Tyres.ListSwaps(ctx, vehicleID)
	if err != nil {
		return err
	}
	for _, sw := range swaps {
		hs := HistoryTyreSwap{
			ID:               sw.ID,
			MountedSetID:     ptrI(sw.MountedSetID),
			MountedSetName:   sw.MountedSetName,
			UnmountedSetID:   ptrI(sw.UnmountedSetID),
			UnmountedSetName: sw.UnmountedSetName,
			Axle:             sw.Axle,
			SwappedOn:        sw.SwappedOn,
			OdometerKm:       ptrI(sw.OdometerKm),
			Hours:            []HistoryReading{},
		}
		if sw.HourMeterID.Valid && sw.HoursTenths.Valid {
			hs.Hours = readingsOf([]vehicles.HoursReading{{MeterID: sw.HourMeterID.Int64, HoursTenths: sw.HoursTenths.Int64}})
		}
		if opt.IncludeNotes {
			hs.Notes = sw.Notes
		}
		h.TyreSwaps = append(h.TyreSwaps, hs)
	}
	spare, err := s.Tyres.GetSpare(ctx, vehicleID)
	if err != nil || spare == nil {
		return err
	}
	sw := &HistorySpareWheel{
		Kind:          spare.Kind,
		Brand:         spare.Brand,
		Model:         spare.Model,
		Size:          spare.Size,
		Dot:           spare.Dot,
		TreadMM:       ptrFloat(spare.TreadMm),
		WheelType:     ptrS(spare.WheelType),
		WheelSize:     spare.WheelSize,
		Location:      ptrS(spare.Location),
		PressureBar:   ptrFloat(spare.PressureBar),
		MaxSpeedKmh:   ptrI(spare.MaxSpeedKmh),
		PurchaseDate:  ptrS(spare.PurchaseDate),
		LastCheckedOn: ptrS(spare.LastCheckedOn),
	}
	if opt.IncludeCosts {
		sw.PurchaseCostCents = ptrI(spare.PurchaseCostCents)
	}
	if opt.IncludeNotes {
		sw.Notes = spare.Notes
	}
	h.SpareWheel = sw
	return nil
}

type categoryInfo struct {
	key  string
	name string
}

func (s *Service) categoryNames(ctx context.Context, q *store.Queries, loc i18n.Locale) (map[int64]categoryInfo, error) {
	rows, err := q.ListCategories(ctx, store.ListCategoriesParams{IncludeArchived: 1})
	if err != nil {
		return nil, err
	}
	out := make(map[int64]categoryInfo, len(rows))
	for _, c := range rows {
		if c.BuiltinKey.Valid {
			out[c.ID] = categoryInfo{key: c.BuiltinKey.String, name: loc.T("categories."+c.BuiltinKey.String, nil)}
		} else {
			out[c.ID] = categoryInfo{name: c.CustomName.String}
		}
	}
	return out, nil
}

// CSVHeader is the fixed column order of the CSV export. The vehicle columns
// were appended later (specs/002, FR-027) and are filled only on the leading
// "vehicle" record; the hour meter columns came next (#24), then the vehicle
// type (#28, vehicle record only), then the service plan intervals (#28,
// "service_plan" records only). Appending keeps existing columns in their
// positions.
var CSVHeader = []string{"record_type", "date", "odometer_km", "record_title", "category_or_part", "brand", "specification",
	"quantity", "unit", "oem_part_number", "aftermarket_part_number", "cost", "cost_type", "status", "notes",
	"hsn", "tsn", "displacement_cc", "power_kw", "fuel_type", "hour_meter", "hours", "vehicle_type",
	"interval_km", "interval_months", "interval_hours"}

// planCols is the number of service plan columns at the end.
const planCols = 3

// vehicleCols is the number of vehicle columns before the hour meter columns.
const vehicleCols = 5

// hoursCols renders the hour meter columns: the meter's name and hours of
// the first reading, empty without one.
func hoursCols(meters map[int64]string, readings []HistoryReading) []string {
	if len(readings) == 0 {
		return []string{"", ""}
	}
	return []string{meters[readings[0].HourMeterID], strconv.FormatFloat(readings[0].Hours, 'f', -1, 64)}
}

// kmCol is an entry's odometer cell, empty when no distance was recorded.
func kmCol(km int64, recorded bool) string {
	if !recorded {
		return ""
	}
	return strconv.FormatInt(km, 10)
}

func strOr(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func intOr(p *int64) string {
	if p == nil {
		return ""
	}
	return strconv.FormatInt(*p, 10)
}

// money renders cents as a plain decimal with a dot (machine-readable).
func money(cents *int64) string {
	if cents == nil {
		return ""
	}
	c := *cents
	sign := ""
	if c < 0 {
		sign, c = "-", -c
	}
	return fmt.Sprintf("%s%d.%02d", sign, c/100, c%100)
}

// qty returns the quantity in metric units: mL when it was entered in mL,
// otherwise L (including amounts entered in US units).
func qty(ml *int64, unit *string) (string, string) {
	if ml == nil || unit == nil {
		return "", ""
	}
	if *unit == "mL" {
		return strconv.FormatInt(*ml, 10), "mL"
	}
	return strconv.FormatFloat(float64(*ml)/1000, 'f', -1, 64), "L"
}

// neutralize prefixes text cells a spreadsheet would run as a formula
// ("=", "+", "-", "@", tab, CR) with a quote. Numbers stay as they are, so
// negative amounts remain numeric.
func neutralize(rec []string) []string {
	for i, v := range rec {
		if v == "" || !strings.ContainsRune("=+-@\t\r", rune(v[0])) {
			continue
		}
		if _, err := strconv.ParseFloat(v, 64); err == nil {
			continue
		}
		rec[i] = "'" + v
	}
	return rec
}

// WriteCSV writes the history as one flat RFC 4180 file, UTF-8 with BOM so
// spreadsheets open umlauts correctly (research R19). Text that looks like a
// formula is neutralized.
func WriteCSV(w io.Writer, h History) error {
	if _, err := io.WriteString(w, "\uFEFF"); err != nil {
		return err
	}
	cw := csv.NewWriter(w)
	if err := cw.Write(CSVHeader); err != nil {
		return err
	}
	if h.Instance.Name != "" {
		rec := make([]string, len(CSVHeader))
		rec[0], rec[3] = "instance", h.Instance.Name
		if err := cw.Write(neutralize(rec)); err != nil {
			return err
		}
	}
	v := h.Vehicle
	meters := map[int64]string{}
	for _, m := range v.HourMeters {
		meters[m.ID] = m.Name
	}
	base := slices.Index(CSVHeader, "hsn")
	vehicleRow := make([]string, len(CSVHeader))
	vehicleRow[slices.Index(CSVHeader, "vehicle_type")] = v.VehicleType
	vehicleRow[0], vehicleRow[2], vehicleRow[3], vehicleRow[4], vehicleRow[6] =
		"vehicle", kmCol(v.CurrentOdometerKm, v.HasOdometer), strings.TrimSpace(v.Make+" "+v.Model), v.ChassisCode, v.EngineCode
	copy(vehicleRow[base:], []string{strOr(v.HSN), strOr(v.TSN), intOr(v.DisplacementCC), intOr(v.PowerKW), strOr(v.FuelType)})
	if len(v.HourMeters) > 0 {
		m := v.HourMeters[0]
		copy(vehicleRow[base+vehicleCols:], hoursCols(meters, []HistoryReading{{HourMeterID: m.ID, Hours: m.CurrentHours}}))
	}
	if err := cw.Write(neutralize(vehicleRow)); err != nil {
		return err
	}
	// Line-item rows leave the vehicle columns empty, carry their hours and
	// leave the vehicle type and plan intervals empty.
	write := func(rec []string, readings []HistoryReading) error {
		rec = append(rec, make([]string, vehicleCols)...)
		rec = append(append(rec, hoursCols(meters, readings)...), "")
		return cw.Write(neutralize(append(rec, make([]string, planCols)...)))
	}
	for _, it := range h.ServicePlan {
		rec := make([]string, len(CSVHeader))
		rec[0], rec[4], rec[14] = "service_plan", it.CategoryName, it.Note
		copy(rec[len(rec)-planCols:], []string{intOr(it.IntervalKm), intOr(it.IntervalMonths), intOr(it.IntervalHours)})
		if err := cw.Write(neutralize(rec)); err != nil {
			return err
		}
	}
	for _, s := range h.Services {
		km := kmCol(s.OdometerKm, s.OdometerRecorded)
		for _, it := range s.Items {
			q, unit := qty(it.QuantityMl, it.QuantityUnit)
			cat := it.Category
			if it.Axle != nil && *it.Axle != "" {
				cat += " (" + *it.Axle + ")"
			}
			if err := write([]string{"service", s.Date, km, "", cat, it.Brand, it.Specification,
				q, unit, it.OEMPartNumber, it.AftermarketPartNumber, money(it.CostCents), it.CostType, "", s.Notes}, s.MeterReadings); err != nil {
				return err
			}
		}
		if s.ExtraCostCents != nil && *s.ExtraCostCents > 0 {
			if err := write([]string{"service_extra", s.Date, km, s.ExtraCostLabel, "", "", "",
				"", "", "", "", money(s.ExtraCostCents), "other", "", ""}, s.MeterReadings); err != nil {
				return err
			}
		}
	}
	for _, r := range h.Repairs {
		km := kmCol(r.OdometerKm, r.OdometerRecorded)
		if len(r.Parts) == 0 {
			if err := write([]string{"repair", r.CompletedOn, km, r.Title, "", "", "", "", "", "", "", "", "", "completed", r.Procedure}, r.MeterReadings); err != nil {
				return err
			}
			continue
		}
		for _, p := range r.Parts {
			var cost *int64
			if p.UnitCostCents != nil {
				v := *p.UnitCostCents * p.Quantity
				cost = &v
			}
			if err := write([]string{"repair_part", r.CompletedOn, km, r.Title, p.Name, p.AftermarketBrand, "",
				strconv.FormatInt(p.Quantity, 10), "pcs", p.OEMPartNumber, p.AftermarketPartNumber, money(cost), p.CostType, p.Status, r.Procedure}, r.MeterReadings); err != nil {
				return err
			}
		}
	}
	for _, a := range h.Accessories {
		status := "installed"
		if a.RemovedOn != nil {
			status = "removed"
		}
		if err := write([]string{"accessory", a.InstalledOn, intOr(a.InstalledOdometerKm), a.Name, a.Model, a.Manufacturer, "",
			"", "", a.PartNumber, "", money(a.TotalCents), "parts", status, a.Notes}, a.InstalledHours); err != nil {
			return err
		}
		// The removal is a row of its own, with what was received back (#79).
		if a.RemovedOn != nil {
			var refund *int64
			if a.RefundCents != nil {
				r := -*a.RefundCents
				refund = &r
			}
			if err := write([]string{"accessory_removal", *a.RemovedOn, intOr(a.RemovedOdometerKm), a.Name, a.Model, a.Manufacturer, "",
				"", "", a.PartNumber, "", money(refund), "parts", "removed", ""}, a.RemovedHours); err != nil {
				return err
			}
		}
	}
	for _, ts := range h.TyreSets {
		status := "stored"
		if ts.Mounted {
			status = "mounted"
		} else if ts.Retired {
			status = "retired"
		}
		var specParts []string
		if ts.Season != "" {
			specParts = append(specParts, ts.Season)
		}
		if ts.SizeFront != "" || ts.SizeRear != "" {
			if ts.SizeRear != "" && ts.SizeRear != ts.SizeFront {
				specParts = append(specParts, ts.SizeFront+" / "+ts.SizeRear)
			} else if ts.SizeFront != "" {
				specParts = append(specParts, ts.SizeFront)
			} else {
				specParts = append(specParts, ts.SizeRear)
			}
		}
		if err := write([]string{"tyre_set", strOr(ts.PurchaseDate), "", ts.Name, ts.Model, ts.Brand, strings.Join(specParts, " · "),
			"", "", "", "", money(ts.TotalCents), "parts", status, ts.Notes}, nil); err != nil {
			return err
		}
	}
	for _, sw := range h.TyreSwaps {
		title := sw.MountedSetName
		unmounted := ""
		status := "mounted"
		if title == "" {
			title = sw.UnmountedSetName
			status = "unmounted"
		} else if sw.UnmountedSetName != "" {
			unmounted = sw.UnmountedSetName
			status = "swapped"
		}
		if err := write([]string{"tyre_swap", sw.SwappedOn, intOr(sw.OdometerKm), title, unmounted, "", "",
			"", "", "", "", "", "", status, sw.Notes}, sw.Hours); err != nil {
			return err
		}
	}
	// The spare wheel (#236): its kind as the title, the tyre size and wheel
	// as the specification, the DOT code in the part number column and where
	// it is stowed as the status.
	if sp := h.SpareWheel; sp != nil {
		spec := join(sp.Size, strOr(sp.WheelType), sp.WheelSize)
		if err := write([]string{"spare_wheel", strOr(sp.PurchaseDate), "", sp.Kind, sp.Model, sp.Brand, spec,
			"", "", sp.Dot, "", money(sp.PurchaseCostCents), "parts", strOr(sp.Location), sp.Notes}, nil); err != nil {
			return err
		}
	}
	cw.Flush()
	return cw.Error()
}
