// Package fuel owns a vehicle's fuel fill-ups and the fuel economy derived
// from them (#184). Fill-ups are their own records, separate from service
// logs and repair projects (Constitution II); amounts are stored in mL,
// distances in km and money in cents.
package fuel

import (
	"context"
	"database/sql"
	"errors"
	"math"
	"strings"
	"unicode/utf8"

	"github.com/app-torq/torq/internal/apperr"
	"github.com/app-torq/torq/internal/clock"
	"github.com/app-torq/torq/internal/db"
	"github.com/app-torq/torq/internal/store"
	"github.com/app-torq/torq/internal/vehicles"
)

// Limits of a fill-up's values.
const (
	MaxVolumeMl       = 2_000_000
	MaxPricePerLCents = 100_000
	MaxTotalCostCents = 100_000_000
	MaxNotesLength    = 2000
)

// CodeLoggingOff is returned when a fill-up is written while the vehicle's
// fuel logging is switched off.
const CodeLoggingOff = "fuel.logging_off"

// Service owns fill-ups and the per-vehicle fuel logging switch.
type Service struct {
	DB       *db.DB
	Clock    clock.Clock
	Vehicles *vehicles.Service
}

// Input is a complete fill-up for create and replace. Price and total are
// both optional: given one, the other is derived; given both, both are
// stored as they are.
type Input struct {
	VehicleID      int64 // used by Create only; Replace keeps the stored vehicle
	FillDate       string
	OdometerKm     *int64
	VolumeMl       int64
	PricePerLCents *float64
	TotalCostCents *int64
	FullTank       bool
	MissedPrevious bool
	Notes          string
}

// FillUp is a stored fill-up with the economy segment it closes, if any.
type FillUp struct {
	store.FuelFillUp
	EconomyDistanceKm *int64
	EconomyVolumeMl   *int64
}

// validate checks and normalizes in, deriving the missing one of price and
// total.
func (s *Service) validate(in *Input) error {
	var v apperr.Validation
	in.FillDate = strings.TrimSpace(in.FillDate)
	if in.FillDate == "" {
		v.Add("fill_date", "validation.required")
	} else if _, ok := vehicles.ParseDate(in.FillDate); !ok {
		v.Add("fill_date", "validation.date")
	} else {
		v.Check(in.FillDate > s.Clock.Today(), "fill_date", "validation.future_date")
	}
	v.Check(in.OdometerKm != nil && *in.OdometerKm < 0, "odometer_km", "validation.non_negative")
	if in.VolumeMl <= 0 {
		v.Add("volume_ml", "validation.positive")
	} else {
		v.Check(in.VolumeMl > MaxVolumeMl, "volume_ml", "validation.range")
	}
	if p := in.PricePerLCents; p != nil {
		if math.IsNaN(*p) || math.IsInf(*p, 0) {
			v.Add("price_per_l_cents", "validation.range")
		} else if *p < 0 {
			v.Add("price_per_l_cents", "validation.non_negative")
		} else {
			v.Check(*p > MaxPricePerLCents, "price_per_l_cents", "validation.range")
		}
	}
	if t := in.TotalCostCents; t != nil {
		if *t < 0 {
			v.Add("total_cost_cents", "validation.non_negative")
		} else {
			v.Check(*t > MaxTotalCostCents, "total_cost_cents", "validation.range")
		}
	}
	in.Notes = strings.TrimSpace(in.Notes)
	v.Check(utf8.RuneCountInString(in.Notes) > MaxNotesLength, "notes", "validation.length")
	if err := v.Err(); err != nil {
		return err
	}

	switch {
	case in.PricePerLCents != nil && in.TotalCostCents == nil:
		total := TotalFromPrice(*in.PricePerLCents, in.VolumeMl)
		v.Check(total > MaxTotalCostCents, "price_per_l_cents", "validation.range")
		in.TotalCostCents = &total
	case in.PricePerLCents == nil && in.TotalCostCents != nil:
		price := PriceFromTotal(*in.TotalCostCents, in.VolumeMl)
		v.Check(price > MaxPricePerLCents, "total_cost_cents", "validation.range")
		in.PricePerLCents = &price
	}
	return v.Err()
}

// TotalFromPrice is the total in cents for volumeMl at pricePerLCents per
// litre, rounded half away from zero.
func TotalFromPrice(pricePerLCents float64, volumeMl int64) int64 {
	x := pricePerLCents * float64(volumeMl) / 1000
	// Drop floating-point noise first so that an exact half rounds up.
	x = math.Round(x*1e6) / 1e6
	return int64(math.Round(x))
}

// PriceFromTotal is the price per litre in cents for totalCents paid for
// volumeMl.
func PriceFromTotal(totalCents, volumeMl int64) float64 {
	return float64(totalCents) * 1000 / float64(volumeMl)
}

// vehicleForWrite returns the vehicle and refuses writes while its fuel
// logging is off.
func vehicleForWrite(ctx context.Context, q *store.Queries, vehicleID int64) (store.Vehicle, error) {
	veh, err := vehicles.Get(ctx, q, vehicleID)
	if err != nil {
		return store.Vehicle{}, err
	}
	if veh.FuelLogging != 1 {
		return store.Vehicle{}, apperr.Conflict(CodeLoggingOff, nil)
	}
	return veh, nil
}

// Create records a fill-up, raises the vehicle's odometer when the fill-up's
// is higher and re-evaluates its reminders in one transaction.
func (s *Service) Create(ctx context.Context, in Input, createdBy int64) (FillUp, error) {
	var out FillUp
	err := s.DB.WithTx(ctx, func(tx *sql.Tx) error {
		q := store.New(tx)
		veh, err := vehicleForWrite(ctx, q, in.VehicleID)
		if err != nil {
			return err
		}
		if err := s.validate(&in); err != nil {
			return err
		}
		ignoreOdometer(veh, &in)
		now := clock.Timestamp(s.Clock.Now())
		row, err := q.CreateFuelFillUp(ctx, store.CreateFuelFillUpParams{
			VehicleID: veh.ID, FillDate: in.FillDate, OdometerKm: nullInt(in.OdometerKm), VolumeMl: in.VolumeMl,
			PricePerLCents: nullFloat(in.PricePerLCents), TotalCostCents: nullInt(in.TotalCostCents),
			FullTank: boolInt(in.FullTank), MissedPrevious: boolInt(in.MissedPrevious), Notes: in.Notes,
			CreatedBy: sql.NullInt64{Int64: createdBy, Valid: createdBy > 0}, CreatedAt: now, UpdatedAt: now,
		})
		if err != nil {
			return err
		}
		if err := s.recordReading(ctx, tx, row); err != nil {
			return err
		}
		if err := s.Vehicles.AfterHistoryChange(ctx, tx, veh.ID); err != nil {
			return err
		}
		out, err = load(ctx, q, row.ID)
		return err
	})
	return out, err
}

// Replace overwrites a fill-up (PUT). It stays with its vehicle.
func (s *Service) Replace(ctx context.Context, id int64, in Input) (FillUp, error) {
	var out FillUp
	err := s.DB.WithTx(ctx, func(tx *sql.Tx) error {
		q := store.New(tx)
		cur, err := get(ctx, q, id)
		if err != nil {
			return err
		}
		veh, err := vehicleForWrite(ctx, q, cur.VehicleID)
		if err != nil {
			return err
		}
		in.VehicleID = cur.VehicleID
		if err := s.validate(&in); err != nil {
			return err
		}
		ignoreOdometer(veh, &in)
		row, err := q.UpdateFuelFillUp(ctx, store.UpdateFuelFillUpParams{
			FillDate: in.FillDate, OdometerKm: nullInt(in.OdometerKm), VolumeMl: in.VolumeMl,
			PricePerLCents: nullFloat(in.PricePerLCents), TotalCostCents: nullInt(in.TotalCostCents),
			FullTank: boolInt(in.FullTank), MissedPrevious: boolInt(in.MissedPrevious), Notes: in.Notes,
			UpdatedAt: clock.Timestamp(s.Clock.Now()), ID: id,
		})
		if err != nil {
			return err
		}
		if err := s.recordReading(ctx, tx, row); err != nil {
			return err
		}
		if err := s.Vehicles.AfterHistoryChange(ctx, tx, veh.ID); err != nil {
			return err
		}
		out, err = load(ctx, q, id)
		return err
	})
	return out, err
}

// Delete removes a fill-up; its odometer reading goes with it. The current
// odometer is not lowered.
func (s *Service) Delete(ctx context.Context, id int64) (vehicleID int64, err error) {
	err = s.DB.WithTx(ctx, func(tx *sql.Tx) error {
		q := store.New(tx)
		cur, err := get(ctx, q, id)
		if err != nil {
			return err
		}
		if _, err := vehicleForWrite(ctx, q, cur.VehicleID); err != nil {
			return err
		}
		vehicleID = cur.VehicleID
		if err := q.DeleteFuelFillUp(ctx, id); err != nil {
			return err
		}
		return s.Vehicles.AfterHistoryChange(ctx, tx, cur.VehicleID)
	})
	return vehicleID, err
}

// Get returns one fill-up with its economy segment, if it closes one.
func (s *Service) Get(ctx context.Context, id int64) (FillUp, error) {
	return load(ctx, store.New(s.DB.Reader), id)
}

// List returns a vehicle's fill-ups, newest first, with their economy and the
// summary. It works whether or not fuel logging is on.
func (s *Service) List(ctx context.Context, vehicleID int64) ([]FillUp, Summary, error) {
	q := store.New(s.DB.Reader)
	veh, err := vehicles.Get(ctx, q, vehicleID)
	if err != nil {
		return nil, Summary{}, err
	}
	rows, err := q.ListFuelFillUpsForVehicle(ctx, vehicleID)
	if err != nil {
		return nil, Summary{}, err
	}
	segments, sum := economyFor(veh, rows)
	out := make([]FillUp, 0, len(rows))
	for _, r := range rows {
		out = append(out, withSegment(r, segments))
	}
	return out, sum, nil
}

// SetLogging switches fuel logging for a vehicle. Fill-ups are kept when it
// is switched off.
func (s *Service) SetLogging(ctx context.Context, vehicleID int64, enabled bool) error {
	return s.DB.WithTx(ctx, func(tx *sql.Tx) error {
		q := store.New(tx)
		if _, err := vehicles.Get(ctx, q, vehicleID); err != nil {
			return err
		}
		return q.SetVehicleFuelLogging(ctx, store.SetVehicleFuelLoggingParams{
			FuelLogging: boolInt(enabled), UpdatedAt: clock.Timestamp(s.Clock.Now()), ID: vehicleID,
		})
	})
}

// recordReading replaces the fill-up's odometer reading; fill-ups without an
// odometer get none.
func (s *Service) recordReading(ctx context.Context, tx *sql.Tx, f store.FuelFillUp) error {
	q := store.New(tx)
	link := sql.NullInt64{Int64: f.ID, Valid: true}
	if err := q.DeleteFuelFillUpReading(ctx, link); err != nil {
		return err
	}
	if !f.OdometerKm.Valid {
		return nil
	}
	readingID, err := s.Vehicles.RecordReading(ctx, tx, f.VehicleID, f.FillDate, f.OdometerKm.Int64, vehicles.SourceFuelFillUp)
	if err != nil {
		return err
	}
	return q.LinkReadingToFuelFillUp(ctx, store.LinkReadingToFuelFillUpParams{FuelFillUpID: link, ID: readingID})
}

// ignoreOdometer drops the odometer of fill-ups for vehicles that measure
// hours instead; they track costs only.
func ignoreOdometer(veh store.Vehicle, in *Input) {
	if veh.HasOdometer != 1 {
		in.OdometerKm = nil
	}
}

func get(ctx context.Context, q *store.Queries, id int64) (store.FuelFillUp, error) {
	f, err := q.GetFuelFillUp(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return store.FuelFillUp{}, apperr.NotFound()
	}
	return f, err
}

// load returns one fill-up with the economy computed over its vehicle's
// fill-ups.
func load(ctx context.Context, q *store.Queries, id int64) (FillUp, error) {
	f, err := get(ctx, q, id)
	if err != nil {
		return FillUp{}, err
	}
	veh, err := vehicles.Get(ctx, q, f.VehicleID)
	if err != nil {
		return FillUp{}, err
	}
	rows, err := q.ListFuelFillUpsForVehicle(ctx, f.VehicleID)
	if err != nil {
		return FillUp{}, err
	}
	segments, _ := economyFor(veh, rows)
	return withSegment(f, segments), nil
}

// economyFor computes the economy; vehicles measured in hours get none.
func economyFor(veh store.Vehicle, rows []store.FuelFillUp) (map[int64]Segment, Summary) {
	segments, sum := Economy(rows)
	if veh.HasOdometer != 1 {
		segments = map[int64]Segment{}
		sum.MeasuredDistanceKm, sum.MeasuredVolumeMl = 0, 0
	}
	return segments, sum
}

func withSegment(f store.FuelFillUp, segments map[int64]Segment) FillUp {
	out := FillUp{FuelFillUp: f}
	if seg, ok := segments[f.ID]; ok {
		out.EconomyDistanceKm = &seg.DistanceKm
		out.EconomyVolumeMl = &seg.VolumeMl
	}
	return out
}

func boolInt(b bool) int64 {
	if b {
		return 1
	}
	return 0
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
