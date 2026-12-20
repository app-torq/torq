// Package importer validates, previews, and atomically imports torq JSON
// vehicle histories and metric maintenance record batches. Routine service logs
// and self-repair logs are kept strictly separate (Constitution II).
package importer

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/app-torq/torq/internal/apperr"
	"github.com/app-torq/torq/internal/clock"
	"github.com/app-torq/torq/internal/db"
	"github.com/app-torq/torq/internal/i18n"
	"github.com/app-torq/torq/internal/store"
	"github.com/app-torq/torq/internal/vehicles"
)

// Validation bounds and limits shared across torq JSON and batch imports.
const (
	SchemaTorqHistoryV1 = "torq.vehicle-history/v1"
	MaxBatchRecords     = 5000
	MaxOdometerKm       = 9_999_999
	MaxCostCents        = 10_000_000_000
)

// Structured error and warning codes returned by the importer.
const (
	ErrUnsupportedSchema = "import.unsupported_schema"
	ErrEmptyBatch        = "import.empty_batch"
	ErrTooManyRecords    = "import.too_many_records"
	ErrDuplicateEntry    = "import.duplicate_entry"

	WarnAttachmentsNotRestored = "import.attachments_not_restored"
	WarnCategoryFallbackOther  = "import.category_fallback_other"
	WarnVehicleIDsOmitted      = "import.vehicle_ids_omitted"
	// WarnFuelLoggingNotRestored: the export had fuel logging on, but the
	// importing user may not switch it on (#217).
	WarnFuelLoggingNotRestored = "import.fuel_logging_not_restored"
)

// Category resolution actions reported in previews.
const (
	CategoryMatched       = "matched"
	CategoryWillCreate    = "will_create"
	CategoryFallbackOther = "fallback_other"
)

// Service executes import previews and atomic commits.
type Service struct {
	DB    *db.DB
	Clock clock.Clock
}

// TorqImportOptions controls permissions and defaults for torq JSON imports.
type TorqImportOptions struct {
	UserID              int64
	IncludeVehicleIDs   bool
	CanManageCategories bool
	DefaultOdometerUnit string
	// CanManageFuelLogging allows switching on the new vehicle's fuel
	// logging when the export had it on (#217).
	CanManageFuelLogging bool
	Grant                func(ctx context.Context, tx *sql.Tx, vehicleID int64) error
}

// TorqImportPreview summarizes a validated torq.vehicle-history/v1 document.
type TorqImportPreview struct {
	Schema     string               `json:"schema"`
	Vehicle    TorqPreviewVehicle   `json:"vehicle"`
	Counts     TorqPreviewCounts    `json:"counts"`
	Categories []CategoryResolution `json:"categories"`
	Warnings   []string             `json:"warnings"`
}

// TorqPreviewVehicle summarizes the vehicle profile to be created.
type TorqPreviewVehicle struct {
	VehicleType       string `json:"vehicle_type"`
	Make              string `json:"make"`
	Model             string `json:"model"`
	ChassisCode       string `json:"chassis_code"`
	ModelYear         *int64 `json:"model_year"`
	EngineCode        string `json:"engine_code"`
	CurrentOdometerKm int64  `json:"current_odometer_km"`
	OdometerUnit      string `json:"odometer_unit"`
	HasOdometer       bool   `json:"has_odometer"`
	HourMetersCount   int    `json:"hour_meters_count"`
}

// TorqPreviewCounts reports the entity counts in a torq JSON export.
type TorqPreviewCounts struct {
	SpecsPopulated     int `json:"specs_populated"`
	SpecEntries        int `json:"spec_entries"`
	ServicePlan        int `json:"service_plan"`
	ServiceLogs        int `json:"service_logs"`
	Repairs            int `json:"repairs"`
	Accessories        int `json:"accessories"`
	FillUps            int `json:"fill_ups"`
	AttachmentsSkipped int `json:"attachments_skipped"`
}

// CategoryResolution describes how one source category resolves in torq.
type CategoryResolution struct {
	SourceName   string `json:"source_name"`
	ResolvedName string `json:"resolved_name"`
	Action       string `json:"action"`
}

// BatchImportRequest is the strictly-metric payload for appending records to an
// existing vehicle.
type BatchImportRequest struct {
	Services    []BatchServiceInput   `json:"services"`
	Repairs     []BatchRepairInput    `json:"repairs"`
	Accessories []BatchAccessoryInput `json:"accessories"`
	FillUps     []BatchFillUpInput    `json:"fill_ups"`
}

// BatchServiceInput is one normalized metric service row.
type BatchServiceInput struct {
	RowIndex              int     `json:"row_index"`
	ServiceDate           string  `json:"service_date"`
	OdometerKm            *int64  `json:"odometer_km"`
	CategoryID            *int64  `json:"category_id"`
	CategoryKey           *string `json:"category_key"`
	CategoryName          *string `json:"category_name"`
	Brand                 string  `json:"brand"`
	Specification         string  `json:"specification"`
	QuantityMl            *int64  `json:"quantity_ml"`
	OEMPartNumber         string  `json:"oem_part_number"`
	AftermarketPartNumber string  `json:"aftermarket_part_number"`
	CostCents             *int64  `json:"cost_cents"`
	CostType              string  `json:"cost_type"`
	Notes                 string  `json:"notes"`
}

// BatchRepairInput is one normalized metric completed repair row.
type BatchRepairInput struct {
	RowIndex       int    `json:"row_index"`
	Title          string `json:"title"`
	CompletedOn    string `json:"completed_on"`
	OdometerKm     *int64 `json:"odometer_km"`
	Symptom        string `json:"symptom"`
	RootCause      string `json:"root_cause"`
	ProcedureNotes string `json:"procedure_notes"`
	CostCents      *int64 `json:"cost_cents"`
	CostType       string `json:"cost_type"`
}

// BatchAccessoryInput is one normalized metric accessory row.
type BatchAccessoryInput struct {
	RowIndex            int    `json:"row_index"`
	Name                string `json:"name"`
	Manufacturer        string `json:"manufacturer"`
	Model               string `json:"model"`
	PartNumber          string `json:"part_number"`
	InstalledOn         string `json:"installed_on"`
	InstalledOdometerKm *int64 `json:"installed_odometer_km"`
	PartCostCents       *int64 `json:"part_cost_cents"`
	Notes               string `json:"notes"`
}

// BatchFillUpInput is one normalized metric fuel fill-up row. The price per
// litre is derived from the total.
type BatchFillUpInput struct {
	RowIndex       int    `json:"row_index"`
	FillDate       string `json:"fill_date"`
	OdometerKm     *int64 `json:"odometer_km"`
	VolumeMl       int64  `json:"volume_ml"`
	TotalCostCents *int64 `json:"total_cost_cents"`
	FullTank       bool   `json:"full_tank"`
	MissedPrevious bool   `json:"missed_previous"`
	Notes          string `json:"notes"`
}

// BatchImportPreview reports validation errors, likely duplicates, and counts.
type BatchImportPreview struct {
	ValidCounts      BatchCounts    `json:"valid_counts"`
	Duplicates       []DuplicateHit `json:"duplicates"`
	Errors           []RowError     `json:"errors"`
	OdometerUpdateKm *int64         `json:"odometer_update_km"`
	// FuelLoggingWillEnable is true when the commit would switch on the
	// vehicle's fuel logging for the imported fill-ups.
	FuelLoggingWillEnable bool `json:"fuel_logging_will_enable"`
}

// BatchCounts counts valid incoming records per entity kind.
type BatchCounts struct {
	ServiceLogs int `json:"service_logs"`
	Repairs     int `json:"repairs"`
	Accessories int `json:"accessories"`
	FillUps     int `json:"fill_ups"`
}

// DuplicateHit identifies a row matching an existing record on the vehicle.
type DuplicateHit struct {
	Kind     string `json:"kind"`
	RowIndex int    `json:"row_index"`
	Reason   string `json:"reason"`
}

// RowError identifies a single field validation failure in a batch request.
type RowError struct {
	Kind     string `json:"kind"`
	RowIndex int    `json:"row_index"`
	Field    string `json:"field"`
	Code     string `json:"code"`
}

// ImportResult summarizes what a commit persisted.
type ImportResult struct {
	VehicleID           int64         `json:"vehicle_id"`
	Created             CreatedCounts `json:"created"`
	OdometerUpdatedToKm *int64        `json:"odometer_updated_to_km"`
	// FuelLoggingEnabled is true when this commit switched on the vehicle's
	// fuel logging for imported fill-ups.
	FuelLoggingEnabled bool `json:"fuel_logging_enabled"`
}

// CreatedCounts reports the number of rows created per entity kind.
type CreatedCounts struct {
	Vehicle     int `json:"vehicle"`
	SpecEntries int `json:"spec_entries"`
	ServicePlan int `json:"service_plan"`
	ServiceLogs int `json:"service_logs"`
	Repairs     int `json:"repairs"`
	Accessories int `json:"accessories"`
	FillUps     int `json:"fill_ups"`
}

type categoryResolver struct {
	canManage   bool
	byKey       map[string]store.ServiceCategory
	byLocalized map[string]store.ServiceCategory
	byCustom    map[string]store.ServiceCategory
	planned     map[string]string
	other       store.ServiceCategory
	hasOther    bool
	resolutions []CategoryResolution
	seenRes     map[string]bool
	fallback    bool
}

func loadCategoryResolver(ctx context.Context, q *store.Queries, canManageCategories bool) (*categoryResolver, error) {
	rows, err := q.ListCategories(ctx, store.ListCategoriesParams{IncludeArchived: 1})
	if err != nil {
		return nil, err
	}
	enLoc := i18n.Locale{Lang: "en"}
	deLoc := i18n.Locale{Lang: "de"}
	r := &categoryResolver{
		canManage:   canManageCategories,
		byKey:       make(map[string]store.ServiceCategory),
		byLocalized: make(map[string]store.ServiceCategory),
		byCustom:    make(map[string]store.ServiceCategory),
		planned:     make(map[string]string),
		resolutions: []CategoryResolution{},
		seenRes:     make(map[string]bool),
	}
	for _, c := range rows {
		if c.BuiltinKey.Valid {
			k := strings.ToLower(strings.TrimSpace(c.BuiltinKey.String))
			r.byKey[k] = c
			if k == "other" {
				r.other = c
				r.hasOther = true
			}
			enName := strings.ToLower(strings.TrimSpace(enLoc.T("categories."+c.BuiltinKey.String, nil)))
			deName := strings.ToLower(strings.TrimSpace(deLoc.T("categories."+c.BuiltinKey.String, nil)))
			if enName != "" {
				r.byLocalized[enName] = c
			}
			if deName != "" {
				r.byLocalized[deName] = c
			}
		} else if c.CustomName.Valid {
			r.byCustom[strings.ToLower(strings.TrimSpace(c.CustomName.String))] = c
		}
	}
	return r, nil
}

func builtinDisplayName(c store.ServiceCategory) string {
	if c.BuiltinKey.Valid {
		return i18n.Default.T("categories."+c.BuiltinKey.String, nil)
	}
	return c.CustomName.String
}

func (r *categoryResolver) record(res CategoryResolution) {
	dedupKey := strings.ToLower(res.SourceName) + "|" + res.Action + "|" + strings.ToLower(res.ResolvedName)
	if !r.seenRes[dedupKey] {
		r.seenRes[dedupKey] = true
		r.resolutions = append(r.resolutions, res)
	}
	if res.Action == CategoryFallbackOther {
		r.fallback = true
	}
}

func (r *categoryResolver) matchExisting(key, name string) (store.ServiceCategory, bool) {
	if key != "" {
		if c, ok := r.byKey[strings.ToLower(key)]; ok {
			return c, true
		}
	}
	if name != "" {
		lower := strings.ToLower(name)
		if c, ok := r.byKey[lower]; ok {
			return c, true
		}
		if c, ok := r.byLocalized[lower]; ok {
			return c, true
		}
		if c, ok := r.byCustom[lower]; ok {
			return c, true
		}
	}
	return store.ServiceCategory{}, false
}

// plan resolves a category without writing to the database.
func (r *categoryResolver) plan(key, name string, v *apperr.Validation, field string) CategoryResolution {
	key = strings.TrimSpace(key)
	name = strings.TrimSpace(name)
	sourceName := name
	if sourceName == "" {
		sourceName = key
	}

	if c, ok := r.matchExisting(key, name); ok {
		res := CategoryResolution{
			SourceName:   sourceName,
			ResolvedName: builtinDisplayName(c),
			Action:       CategoryMatched,
		}
		r.record(res)
		return res
	}

	if name != "" && r.canManage {
		if utf8.RuneCountInString(name) > 64 {
			if v != nil {
				v.Add(field, "validation.length")
			}
			return CategoryResolution{}
		}
		lower := strings.ToLower(name)
		if existingName, ok := r.planned[lower]; ok {
			res := CategoryResolution{
				SourceName:   sourceName,
				ResolvedName: existingName,
				Action:       CategoryWillCreate,
			}
			r.record(res)
			return res
		}
		r.planned[lower] = name
		res := CategoryResolution{
			SourceName:   sourceName,
			ResolvedName: name,
			Action:       CategoryWillCreate,
		}
		r.record(res)
		return res
	}

	resolved := "Other"
	if r.hasOther {
		resolved = builtinDisplayName(r.other)
	}
	res := CategoryResolution{
		SourceName:   sourceName,
		ResolvedName: resolved,
		Action:       CategoryFallbackOther,
	}
	r.record(res)
	return res
}

// resolveOrCreate resolves an existing category or creates a custom one inside
// tx when permitted, falling back to built-in "other" otherwise.
func (r *categoryResolver) resolveOrCreate(ctx context.Context, q *store.Queries, key, name string, isFluid bool) (store.ServiceCategory, CategoryResolution, error) {
	key = strings.TrimSpace(key)
	name = strings.TrimSpace(name)
	sourceName := name
	if sourceName == "" {
		sourceName = key
	}

	if c, ok := r.matchExisting(key, name); ok {
		res := CategoryResolution{
			SourceName:   sourceName,
			ResolvedName: builtinDisplayName(c),
			Action:       CategoryMatched,
		}
		r.record(res)
		return c, res, nil
	}

	if name != "" && r.canManage {
		if utf8.RuneCountInString(name) > 64 {
			var v apperr.Validation
			v.Add("category", "validation.length")
			return store.ServiceCategory{}, CategoryResolution{}, v.Err()
		}
		c, err := q.CreateCustomCategory(ctx, store.CreateCustomCategoryParams{
			CustomName: sql.NullString{String: name, Valid: true},
			IsFluid:    boolInt(isFluid),
		})
		if err != nil {
			return store.ServiceCategory{}, CategoryResolution{}, err
		}
		r.byCustom[strings.ToLower(name)] = c
		res := CategoryResolution{
			SourceName:   sourceName,
			ResolvedName: name,
			Action:       CategoryWillCreate,
		}
		r.record(res)
		return c, res, nil
	}

	if !r.hasOther {
		return store.ServiceCategory{}, CategoryResolution{}, fmt.Errorf("built-in 'other' service category not found")
	}
	res := CategoryResolution{
		SourceName:   sourceName,
		ResolvedName: builtinDisplayName(r.other),
		Action:       CategoryFallbackOther,
	}
	r.record(res)
	return r.other, res, nil
}

func trimLen(v *apperr.Validation, s *string, field string, maxLen int) {
	*s = strings.TrimSpace(*s)
	v.Check(utf8.RuneCountInString(*s) > maxLen, field, "validation.length")
}

func validateDate(v *apperr.Validation, field, date, today string, allowFuture, required bool) {
	date = strings.TrimSpace(date)
	if date == "" {
		if required {
			v.Add(field, "validation.required")
		}
		return
	}
	if _, ok := vehicles.ParseDate(date); !ok {
		v.Add(field, "validation.date")
		return
	}
	if !allowFuture && date > today {
		v.Add(field, "validation.future_date")
	}
}

func validateOdometer(v *apperr.Validation, field string, km int64) {
	if km < 0 {
		v.Add(field, "validation.non_negative")
		return
	}
	if km > MaxOdometerKm {
		v.Add(field, "validation.range")
	}
}

func validateCost(v *apperr.Validation, field string, cents *int64) {
	if cents == nil {
		return
	}
	if *cents < 0 {
		v.Add(field, "validation.non_negative")
		return
	}
	if *cents > MaxCostCents {
		v.Add(field, "validation.range")
	}
}

func boolInt(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

func nullStr(s string) sql.NullString { return sql.NullString{String: s, Valid: s != ""} }

func nullStrPtr(s *string) sql.NullString {
	if s == nil {
		return sql.NullString{}
	}
	return sql.NullString{String: *s, Valid: true}
}

func nullInt(p *int64) sql.NullInt64 {
	if p == nil {
		return sql.NullInt64{}
	}
	return sql.NullInt64{Int64: *p, Valid: true}
}

func nullFloat(p *float64) sql.NullFloat64 {
	if p == nil {
		return sql.NullFloat64{}
	}
	return sql.NullFloat64{Float64: *p, Valid: true}
}

func trimOrNil(s *string, upper bool) *string {
	if s == nil {
		return nil
	}
	t := strings.TrimSpace(*s)
	if upper {
		t = strings.ToUpper(t)
	}
	if t == "" {
		return nil
	}
	return &t
}
