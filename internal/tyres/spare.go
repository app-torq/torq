package tyres

import (
	"context"
	"database/sql"
	"errors"
	"math"
	"slices"
	"strings"

	"github.com/app-torq/torq/internal/apperr"
	"github.com/app-torq/torq/internal/clock"
	"github.com/app-torq/torq/internal/store"
	"github.com/app-torq/torq/internal/vehicles"
)

// Spare wheel kinds stored on tyre_spare_wheels.kind (#236). SpareNone
// records that the vehicle carries no spare (repair kit, run-flat tyres).
const (
	SpareFullSize   = "full_size"
	SpareSpaceSaver = "space_saver"
	SpareNone       = "none"
)

// SpareKinds is the fixed set of allowed spare wheel kinds.
var SpareKinds = []string{SpareFullSize, SpareSpaceSaver, SpareNone}

// Spare wheel types stored on tyre_spare_wheels.wheel_type.
const (
	SpareWheelSteel = "steel"
	SpareWheelAlloy = "alloy"
	SpareWheelOther = "other"
)

// SpareWheelTypes is the fixed set of allowed spare wheel types.
var SpareWheelTypes = []string{SpareWheelSteel, SpareWheelAlloy, SpareWheelOther}

// Where the spare is stowed, stored on tyre_spare_wheels.location.
const (
	SpareLocationTrunk      = "trunk"
	SpareLocationUnderneath = "underneath"
	SpareLocationTailgate   = "tailgate"
	SpareLocationRoof       = "roof"
	SpareLocationOther      = "other"
)

// SpareLocations is the fixed set of allowed spare wheel locations.
var SpareLocations = []string{SpareLocationTrunk, SpareLocationUnderneath, SpareLocationTailgate, SpareLocationRoof, SpareLocationOther}

// Bounds for a spare wheel's pressure and a space saver's speed limit.
const (
	MaxSparePressureBar = 10.0
	MaxSpareSpeedKmh    = 400
)

// SpareInput is the complete editable payload for a vehicle's spare wheel.
type SpareInput struct {
	Kind              string
	Brand             string
	Model             string
	Size              string
	Dot               string
	TreadMM           *float64
	WheelType         *string
	WheelSize         string
	Location          *string
	PressureBar       *float64
	MaxSpeedKmh       *int64
	PurchaseDate      *string
	PurchaseCostCents *int64
	LastCheckedOn     *string
	Notes             string
}

// Spare is a vehicle's stored spare wheel.
type Spare struct {
	store.TyreSpareWheel
}

// optionalChoice trims an optional choice, turns "" into nil, and checks it
// against allowed.
func optionalChoice(v *apperr.Validation, p **string, allowed []string, field string) {
	if *p == nil {
		return
	}
	t := strings.TrimSpace(**p)
	if t == "" {
		*p = nil
		return
	}
	*p = &t
	v.Check(!slices.Contains(allowed, t), field, "validation.invalid_choice")
}

func (s *Service) validateSpare(in *SpareInput) error {
	var v apperr.Validation
	in.Kind = strings.TrimSpace(in.Kind)
	if in.Kind == "" {
		v.Add("kind", "validation.required")
	} else {
		v.Check(!slices.Contains(SpareKinds, in.Kind), "kind", "validation.invalid_choice")
	}

	// No spare: only the cost, check date and notes (of a repair kit) stay.
	if in.Kind == SpareNone {
		in.Brand, in.Model, in.Size, in.Dot, in.WheelSize = "", "", "", "", ""
		in.TreadMM, in.WheelType, in.Location, in.PressureBar = nil, nil, nil, nil
	}
	if in.Kind != SpareSpaceSaver {
		in.MaxSpeedKmh = nil
	}

	trimLen(&v, &in.Brand, "brand", 120)
	trimLen(&v, &in.Model, "model", 120)
	trimLen(&v, &in.Size, "size", 64)
	in.Dot = strings.TrimSpace(in.Dot)
	v.Check(!validDOT(in.Dot), "dot", "tyres.dot_invalid")
	trimLen(&v, &in.WheelSize, "wheel_size", 60)
	trimLen(&v, &in.Notes, "notes", 10000)

	v.Check(in.TreadMM != nil && (math.IsNaN(*in.TreadMM) || *in.TreadMM < 0 || *in.TreadMM > MaxTreadMM), "tread_mm", "validation.range")
	optionalChoice(&v, &in.WheelType, SpareWheelTypes, "wheel_type")
	optionalChoice(&v, &in.Location, SpareLocations, "location")
	v.Check(in.PressureBar != nil && (math.IsNaN(*in.PressureBar) || *in.PressureBar <= 0 || *in.PressureBar > MaxSparePressureBar), "pressure_bar", "validation.range")
	v.Check(in.MaxSpeedKmh != nil && (*in.MaxSpeedKmh < 1 || *in.MaxSpeedKmh > MaxSpareSpeedKmh), "max_speed_kmh", "validation.range")

	s.optionalDate(&v, &in.PurchaseDate, "purchase_date")
	v.Check(in.PurchaseCostCents != nil && *in.PurchaseCostCents < 0, "purchase_cost_cents", "validation.non_negative")
	s.optionalDate(&v, &in.LastCheckedOn, "last_checked_on")
	return v.Err()
}

// GetSpare returns the vehicle's spare wheel, or nil when none is recorded.
func (s *Service) GetSpare(ctx context.Context, vehicleID int64) (*Spare, error) {
	q := store.New(s.DB.Reader)
	if _, err := vehicles.Get(ctx, q, vehicleID); err != nil {
		return nil, err
	}
	row, err := q.GetTyreSpareWheel(ctx, vehicleID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &Spare{row}, nil
}

// PutSpare records the vehicle's spare wheel or replaces all its editable
// fields; created reports whether there was none before.
func (s *Service) PutSpare(ctx context.Context, vehicleID int64, in SpareInput, createdBy int64) (out Spare, created bool, err error) {
	err = s.DB.WithTx(ctx, func(tx *sql.Tx) error {
		q := store.New(tx)
		if _, err := vehicles.Get(ctx, q, vehicleID); err != nil {
			return err
		}
		if err := s.validateSpare(&in); err != nil {
			return err
		}
		_, err := q.GetTyreSpareWheel(ctx, vehicleID)
		switch {
		case errors.Is(err, sql.ErrNoRows):
			created = true
		case err != nil:
			return err
		}
		now := clock.Timestamp(s.Clock.Now())
		var row store.TyreSpareWheel
		if created {
			row, err = q.CreateTyreSpareWheel(ctx, store.CreateTyreSpareWheelParams{
				VehicleID:         vehicleID,
				Kind:              in.Kind,
				Brand:             in.Brand,
				Model:             in.Model,
				Size:              in.Size,
				Dot:               in.Dot,
				TreadMm:           nullFloat(in.TreadMM),
				WheelType:         nullStr(in.WheelType),
				WheelSize:         in.WheelSize,
				Location:          nullStr(in.Location),
				PressureBar:       nullFloat(in.PressureBar),
				MaxSpeedKmh:       nullInt(in.MaxSpeedKmh),
				PurchaseDate:      nullStr(in.PurchaseDate),
				PurchaseCostCents: nullInt(in.PurchaseCostCents),
				LastCheckedOn:     nullStr(in.LastCheckedOn),
				Notes:             in.Notes,
				CreatedBy:         sql.NullInt64{Int64: createdBy, Valid: createdBy > 0},
				CreatedAt:         now,
				UpdatedAt:         now,
			})
		} else {
			row, err = q.UpdateTyreSpareWheel(ctx, store.UpdateTyreSpareWheelParams{
				Kind:              in.Kind,
				Brand:             in.Brand,
				Model:             in.Model,
				Size:              in.Size,
				Dot:               in.Dot,
				TreadMm:           nullFloat(in.TreadMM),
				WheelType:         nullStr(in.WheelType),
				WheelSize:         in.WheelSize,
				Location:          nullStr(in.Location),
				PressureBar:       nullFloat(in.PressureBar),
				MaxSpeedKmh:       nullInt(in.MaxSpeedKmh),
				PurchaseDate:      nullStr(in.PurchaseDate),
				PurchaseCostCents: nullInt(in.PurchaseCostCents),
				LastCheckedOn:     nullStr(in.LastCheckedOn),
				Notes:             in.Notes,
				UpdatedAt:         now,
				VehicleID:         vehicleID,
			})
		}
		out = Spare{row}
		return err
	})
	return out, created, err
}

// DeleteSpare removes the vehicle's spare wheel record.
func (s *Service) DeleteSpare(ctx context.Context, vehicleID int64) error {
	return s.DB.WithTx(ctx, func(tx *sql.Tx) error {
		q := store.New(tx)
		if _, err := vehicles.Get(ctx, q, vehicleID); err != nil {
			return err
		}
		n, err := q.DeleteTyreSpareWheel(ctx, vehicleID)
		if err != nil {
			return err
		}
		if n == 0 {
			return apperr.NotFound()
		}
		return nil
	})
}
