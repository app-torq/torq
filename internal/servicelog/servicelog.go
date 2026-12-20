package servicelog

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/app-torq/torq/internal/apperr"
	"github.com/app-torq/torq/internal/clock"
	"github.com/app-torq/torq/internal/db"
	"github.com/app-torq/torq/internal/store"
	"github.com/app-torq/torq/internal/vehicles"
)

// Cost types (data-model §3).
const (
	CostParts  = "parts"
	CostFluids = "fluids"
)

// Axle positions for tyre and brake service items (#117).
const (
	AxleBoth  = "both"
	AxleFront = "front"
	AxleRear  = "rear"
)

// Axles are the allowed values for an item's axle field.
var Axles = []string{AxleBoth, AxleFront, AxleRear}

// WarningInconsistentOdometer is returned when the km does not fit the
// vehicle's other service entries.
const WarningInconsistentOdometer = "odometer.inconsistent_with_history"

// Service owns service logs and categories.
type Service struct {
	DB       *db.DB
	Clock    clock.Clock
	Vehicles *vehicles.Service
	// CollectFiles returns attachment storage keys of a log before deletion.
	CollectFiles func(ctx context.Context, tx *sql.Tx, serviceLogID int64) ([]string, error)
	// RemoveFiles deletes collected files after commit.
	RemoveFiles func(keys []string)
}

// QuantityUnits are the units a quantity can be entered in. The amount is
// always stored in mL; the unit only decides how it is shown.
var QuantityUnits = []string{"L", "mL", "qt", "gal", "fl_oz"}

// ItemInput is one item worked on in a session. A session may hold several
// items of one category when their names differ (#227).
type ItemInput struct {
	CategoryID            int64
	Name                  string // optional; tells items of one category apart
	Brand                 string
	Specification         string
	QuantityMl            *int64
	QuantityUnit          string // the unit it was entered in (QuantityUnits); required when QuantityMl is set
	OEMPartNumber         string
	AftermarketPartNumber string
	CostCents             *int64
	CostType              string // optional; defaults from the category
	Axle                  string // optional; one of Axles
}

// Input is a complete service session.
type Input struct {
	VehicleID      int64
	ServiceDate    string
	OdometerKm     int64
	Notes          string
	ExtraCostCents int64
	ExtraCostLabel string
	Items          []ItemInput
	// NoOdometerKm is set when no distance was given; that is only allowed
	// for vehicles without an odometer, whose entries need hours instead.
	NoOdometerKm bool
	// MeterReadings are hours for the vehicle's hour meters.
	MeterReadings []vehicles.HoursReading
}

// Log is a service session with its items.
type Log struct {
	store.ServiceLog
	Items         []store.ServiceLogItem
	MeterReadings []vehicles.HoursReading
}

// TotalCents sums item costs and the extra cost.
func (l Log) TotalCents() int64 {
	total := l.ExtraCostCents
	for _, it := range l.Items {
		if it.CostCents.Valid {
			total += it.CostCents.Int64
		}
	}
	return total
}

func trimLen(v *apperr.Validation, s *string, field string, maxLen int) {
	*s = strings.TrimSpace(*s)
	v.Check(utf8.RuneCountInString(*s) > maxLen, field, "validation.length")
}

// validate checks the input against the vehicle and returns whether the
// entry records a distance (false for vehicles without an odometer). Archived
// categories are accepted only when kept holds them: the categories the
// stored entry already has, so it stays editable after an archive.
func (s *Service) validate(ctx context.Context, q *store.Queries, in *Input, kept map[int64]bool) (bool, error) {
	veh, err := vehicles.Get(ctx, q, in.VehicleID)
	if err != nil {
		if e, ok := apperr.As(err); ok && e.Code == "not_found" {
			var v apperr.Validation
			v.Add("vehicle_id", "validation.invalid_choice")
			return false, v.Err()
		}
		return false, err
	}
	recorded := veh.HasOdometer == 1
	if !recorded {
		in.OdometerKm = 0
	}
	var v apperr.Validation
	v.Check(recorded && in.NoOdometerKm, "odometer_km", "validation.required")
	if err := vehicles.ValidateReadings(ctx, q, in.VehicleID, in.MeterReadings, !recorded, "meter_readings", &v); err != nil {
		return false, err
	}
	return recorded, s.validateFields(ctx, q, in, kept, &v)
}

func (s *Service) validateFields(ctx context.Context, q *store.Queries, in *Input, kept map[int64]bool, v *apperr.Validation) error {
	if _, ok := vehicles.ParseDate(in.ServiceDate); !ok {
		v.Add("service_date", "validation.date")
	} else {
		v.Check(in.ServiceDate > s.Clock.Today(), "service_date", "validation.future_date")
	}
	v.Check(in.OdometerKm < 0, "odometer_km", "validation.non_negative")
	v.Check(in.ExtraCostCents < 0, "extra_cost_cents", "validation.non_negative")
	trimLen(v, &in.Notes, "notes", 10000)
	trimLen(v, &in.ExtraCostLabel, "extra_cost_label", 120)
	if len(in.Items) == 0 {
		return apperr.Unprocessable("service_log.items_required", nil)
	}
	// Items of one category must differ by name (case-insensitive); within
	// the same name only a single front+rear pair is allowed.
	type group struct {
		categoryID int64
		name       string
	}
	seen := map[group][]string{}
	for i := range in.Items {
		it := &in.Items[i]
		prefix := "items." + strconv.Itoa(i) + "."
		trimLen(v, &it.Name, prefix+"name", 120)
		it.Axle = strings.TrimSpace(it.Axle)
		if it.Axle != "" && !slices.Contains(Axles, it.Axle) {
			v.Add(prefix+"axle", "validation.invalid_choice")
		} else {
			g := group{it.CategoryID, strings.ToLower(it.Name)}
			if prev := seen[g]; len(prev) > 0 {
				if !allowAxlePair(prev, it.Axle) {
					return apperr.Unprocessable("service_log.duplicate_category", map[string]any{"index": i})
				}
			}
			seen[g] = append(seen[g], it.Axle)
		}
		cat, err := q.GetCategory(ctx, it.CategoryID)
		if errors.Is(err, sql.ErrNoRows) {
			v.Add(prefix+"category_id", "validation.invalid_choice")
			continue
		}
		if err != nil {
			return err
		}
		if cat.ArchivedAt.Valid && !kept[cat.ID] {
			return apperr.Unprocessable("service_log.category_archived", map[string]any{"index": i})
		}
		if it.CostType == "" {
			it.CostType = CostParts
			if cat.IsFluid == 1 {
				it.CostType = CostFluids
			}
		}
		v.Check(it.CostType != CostParts && it.CostType != CostFluids, prefix+"cost_type", "validation.invalid_choice")
		if it.QuantityMl != nil {
			v.Check(*it.QuantityMl <= 0, prefix+"quantity_ml", "validation.positive")
			v.Check(!slices.Contains(QuantityUnits, it.QuantityUnit), prefix+"quantity_unit", "validation.invalid_choice")
		} else {
			it.QuantityUnit = ""
		}
		v.Check(it.CostCents != nil && *it.CostCents < 0, prefix+"cost_cents", "validation.non_negative")
		trimLen(v, &it.Brand, prefix+"brand", 120)
		trimLen(v, &it.Specification, prefix+"specification", 120)
		trimLen(v, &it.OEMPartNumber, prefix+"oem_part_number", 64)
		trimLen(v, &it.AftermarketPartNumber, prefix+"aftermarket_part_number", 64)
	}
	return v.Err()
}

func allowAxlePair(prev []string, next string) bool {
	if len(prev) != 1 {
		return false
	}
	return (prev[0] == AxleFront && next == AxleRear) || (prev[0] == AxleRear && next == AxleFront)
}

// recordMeterReadings replaces the entry's hour meter readings.
func (s *Service) recordMeterReadings(ctx context.Context, tx *sql.Tx, l store.ServiceLog, readings []vehicles.HoursReading) error {
	if err := store.New(tx).DeleteServiceLogMeterReadings(ctx, sql.NullInt64{Int64: l.ID, Valid: true}); err != nil {
		return err
	}
	for _, r := range readings {
		r.ServiceLogID = l.ID
		if err := s.Vehicles.RecordHoursReading(ctx, tx, l.ServiceDate, vehicles.SourceServiceLog, r); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) writeItems(ctx context.Context, q *store.Queries, logID int64, items []ItemInput) error {
	for i, it := range items {
		qty, unit := sql.NullInt64{}, sql.NullString{}
		if it.QuantityMl != nil {
			qty = sql.NullInt64{Int64: *it.QuantityMl, Valid: true}
			unit = sql.NullString{String: it.QuantityUnit, Valid: true}
		}
		var axle sql.NullString
		if it.Axle != "" {
			axle = sql.NullString{String: it.Axle, Valid: true}
		}
		if err := q.InsertServiceLogItem(ctx, store.InsertServiceLogItemParams{
			ServiceLogID: logID, CategoryID: it.CategoryID, Brand: it.Brand, Specification: it.Specification,
			QuantityMl: qty, QuantityUnit: unit, OemPartNumber: it.OEMPartNumber, AftermarketPartNumber: it.AftermarketPartNumber,
			CostCents: nullInt(it.CostCents), CostType: it.CostType, SortOrder: int64(i + 1), Axle: axle, Name: it.Name,
		}); err != nil {
			return err
		}
	}
	return nil
}

// recordReading replaces the log's odometer reading and returns any history
// warning. Entries without a recorded distance get no odometer reading.
func (s *Service) recordReading(ctx context.Context, tx *sql.Tx, l store.ServiceLog) ([]string, error) {
	q := store.New(tx)
	if err := q.DeleteServiceLogReading(ctx, sql.NullInt64{Int64: l.ID, Valid: true}); err != nil {
		return nil, err
	}
	if l.OdometerRecorded == 0 {
		return nil, nil
	}
	readingID, err := s.Vehicles.RecordReading(ctx, tx, l.VehicleID, l.ServiceDate, l.OdometerKm, vehicles.SourceServiceLog)
	if err != nil {
		return nil, err
	}
	if err := q.LinkReadingToServiceLog(ctx, store.LinkReadingToServiceLogParams{ServiceLogID: sql.NullInt64{Int64: l.ID, Valid: true}, ID: readingID}); err != nil {
		return nil, err
	}
	n, err := q.CountInconsistentServiceLogs(ctx, store.CountInconsistentServiceLogsParams{
		VehicleID: l.VehicleID, ID: l.ID, ServiceDate: l.ServiceDate, OdometerKm: l.OdometerKm,
	})
	if err != nil {
		return nil, err
	}
	if n > 0 {
		return []string{WarningInconsistentOdometer}, nil
	}
	return nil, nil
}

// Create records a service session, updates the odometer and re-evaluates
// linked reminders in one transaction (FR-018, FR-019).
func (s *Service) Create(ctx context.Context, in Input, createdBy int64) (Log, []string, error) {
	var out Log
	var warnings []string
	err := s.DB.WithTx(ctx, func(tx *sql.Tx) error {
		q := store.New(tx)
		recorded, err := s.validate(ctx, q, &in, nil)
		if err != nil {
			return err
		}
		now := clock.Timestamp(s.Clock.Now())
		l, err := q.CreateServiceLog(ctx, store.CreateServiceLogParams{
			VehicleID: in.VehicleID, ServiceDate: in.ServiceDate, OdometerKm: in.OdometerKm, OdometerRecorded: boolInt(recorded), Notes: in.Notes,
			ExtraCostCents: in.ExtraCostCents, ExtraCostLabel: in.ExtraCostLabel,
			CreatedBy: sql.NullInt64{Int64: createdBy, Valid: createdBy > 0}, CreatedAt: now, UpdatedAt: now,
		})
		if err != nil {
			return err
		}
		if err := s.writeItems(ctx, q, l.ID, in.Items); err != nil {
			return err
		}
		if warnings, err = s.recordReading(ctx, tx, l); err != nil {
			return err
		}
		if err := s.recordMeterReadings(ctx, tx, l, in.MeterReadings); err != nil {
			return err
		}
		if err := s.Vehicles.AfterHistoryChange(ctx, tx, l.VehicleID); err != nil {
			return err
		}
		out, err = load(ctx, q, l.ID)
		return err
	})
	return out, warnings, err
}

func boolInt(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

// Replace overwrites a session including its items (PUT).
func (s *Service) Replace(ctx context.Context, id int64, in Input) (Log, []string, error) {
	var out Log
	var warnings []string
	err := s.DB.WithTx(ctx, func(tx *sql.Tx) error {
		q := store.New(tx)
		cur, err := q.GetServiceLog(ctx, id)
		if errors.Is(err, sql.ErrNoRows) {
			return apperr.NotFound()
		}
		if err != nil {
			return err
		}
		curItems, err := q.ListServiceLogItems(ctx, id)
		if err != nil {
			return err
		}
		kept := make(map[int64]bool, len(curItems))
		for _, it := range curItems {
			kept[it.CategoryID] = true
		}
		recorded, err := s.validate(ctx, q, &in, kept)
		if err != nil {
			return err
		}
		l, err := q.UpdateServiceLog(ctx, store.UpdateServiceLogParams{
			VehicleID: in.VehicleID, ServiceDate: in.ServiceDate, OdometerKm: in.OdometerKm, OdometerRecorded: boolInt(recorded), Notes: in.Notes,
			ExtraCostCents: in.ExtraCostCents, ExtraCostLabel: in.ExtraCostLabel, UpdatedAt: clock.Timestamp(s.Clock.Now()), ID: id,
		})
		if err != nil {
			return err
		}
		if err := q.DeleteServiceLogItems(ctx, id); err != nil {
			return err
		}
		if err := s.writeItems(ctx, q, id, in.Items); err != nil {
			return err
		}
		if warnings, err = s.recordReading(ctx, tx, l); err != nil {
			return err
		}
		if err := s.recordMeterReadings(ctx, tx, l, in.MeterReadings); err != nil {
			return err
		}
		if err := s.Vehicles.AfterHistoryChange(ctx, tx, l.VehicleID); err != nil {
			return err
		}
		if cur.VehicleID != l.VehicleID {
			if err := s.Vehicles.AfterHistoryChange(ctx, tx, cur.VehicleID); err != nil {
				return err
			}
		}
		out, err = load(ctx, q, id)
		return err
	})
	return out, warnings, err
}

// Delete removes a session; linked reminders fall back to the previous
// baseline. The current odometer is not lowered.
func (s *Service) Delete(ctx context.Context, id int64) (vehicleID int64, err error) {
	var files []string
	err = s.DB.WithTx(ctx, func(tx *sql.Tx) error {
		q := store.New(tx)
		cur, err := q.GetServiceLog(ctx, id)
		if errors.Is(err, sql.ErrNoRows) {
			return apperr.NotFound()
		}
		if err != nil {
			return err
		}
		vehicleID = cur.VehicleID
		if s.CollectFiles != nil {
			if files, err = s.CollectFiles(ctx, tx, id); err != nil {
				return err
			}
		}
		if err := q.DeleteServiceLog(ctx, id); err != nil {
			return err
		}
		return s.Vehicles.AfterHistoryChange(ctx, tx, cur.VehicleID)
	})
	if err == nil && s.RemoveFiles != nil && len(files) > 0 {
		s.RemoveFiles(files)
	}
	return vehicleID, err
}

func load(ctx context.Context, q *store.Queries, id int64) (Log, error) {
	l, err := q.GetServiceLog(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return Log{}, apperr.NotFound()
	}
	if err != nil {
		return Log{}, err
	}
	items, err := q.ListServiceLogItems(ctx, id)
	if err != nil {
		return Log{}, err
	}
	readings, err := meterReadingsFor(ctx, q, []int64{id})
	return Log{ServiceLog: l, Items: items, MeterReadings: readings[id]}, err
}

// meterReadingsFor returns the hour meter readings of the given entries.
func meterReadingsFor(ctx context.Context, q *store.Queries, ids []int64) (map[int64][]vehicles.HoursReading, error) {
	nids := make([]sql.NullInt64, len(ids))
	for i, id := range ids {
		nids[i] = sql.NullInt64{Int64: id, Valid: true}
	}
	rows, err := q.ListServiceLogMeterReadings(ctx, nids)
	if err != nil {
		return nil, err
	}
	out := map[int64][]vehicles.HoursReading{}
	for _, r := range rows {
		id := r.ServiceLogID.Int64
		out[id] = append(out[id], vehicles.HoursReading{MeterID: r.HourMeterID, HoursTenths: r.HoursTenths, ServiceLogID: id})
	}
	return out, nil
}

// Get returns one session with items.
func (s *Service) Get(ctx context.Context, id int64) (Log, error) {
	return load(ctx, store.New(s.DB.Reader), id)
}

// Filter narrows the logbook list.
type Filter struct {
	VehicleID int64
	// VehicleIDs limits the result to these vehicles; nil means all.
	VehicleIDs []int64
	// SkipNotes keeps the search out of notes the reader may not see.
	SkipNotes  bool
	CategoryID int64
	From, To   string
	Q          string
	Limit      int64
	Offset     int64
}

// List returns sessions (newest first) and the total count.
func (s *Service) List(ctx context.Context, f Filter) ([]Log, int64, error) {
	q := store.New(s.DB.Reader)
	rows, err := q.ListServiceLogs(ctx, store.ListServiceLogsParams{
		VehicleID: f.VehicleID, CategoryID: f.CategoryID, FromDate: f.From, ToDate: f.To, Q: f.Q, Lim: f.Limit, Off: f.Offset,
		Scope: db.Scope(f.VehicleIDs), SkipNotes: boolInt(f.SkipNotes),
	})
	if err != nil {
		return nil, 0, err
	}
	total, err := q.CountServiceLogs(ctx, store.CountServiceLogsParams{
		VehicleID: f.VehicleID, CategoryID: f.CategoryID, FromDate: f.From, ToDate: f.To, Q: f.Q,
		Scope: db.Scope(f.VehicleIDs), SkipNotes: boolInt(f.SkipNotes),
	})
	if err != nil {
		return nil, 0, err
	}
	out := make([]Log, 0, len(rows))
	if len(rows) == 0 {
		return out, total, nil
	}
	ids := make([]int64, len(rows))
	for i, r := range rows {
		ids[i] = r.ID
	}
	items, err := q.ListServiceLogItemsForLogs(ctx, ids)
	if err != nil {
		return nil, 0, err
	}
	byLog := map[int64][]store.ServiceLogItem{}
	for _, it := range items {
		byLog[it.ServiceLogID] = append(byLog[it.ServiceLogID], it)
	}
	readings, err := meterReadingsFor(ctx, q, ids)
	if err != nil {
		return nil, 0, err
	}
	for _, r := range rows {
		out = append(out, Log{ServiceLog: r, Items: byLog[r.ID], MeterReadings: readings[r.ID]})
	}
	return out, total, nil
}
