// Package tyres owns vehicle tyre and wheel sets, seasonal swap history, and
// per-wheel tread depth measurements (#104). They are separate from service
// logs and repair projects (Constitution II).
package tyres

import (
	"context"
	"database/sql"
	"errors"
	"math"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/app-torq/torq/internal/apperr"
	"github.com/app-torq/torq/internal/clock"
	"github.com/app-torq/torq/internal/db"
	"github.com/app-torq/torq/internal/store"
	"github.com/app-torq/torq/internal/vehicles"
)

// Tyre seasons stored on tyre_sets.season.
const (
	SeasonSummer    = "summer"
	SeasonWinter    = "winter"
	SeasonAllSeason = "all_season"
	SeasonOther     = "other"
)

// Seasons is the fixed set of allowed season values.
var Seasons = []string{SeasonSummer, SeasonWinter, SeasonAllSeason, SeasonOther}

// MaxTreadMM is the upper bound for a valid tread depth measurement (50 mm).
const MaxTreadMM = 50.0

// Service owns tyre sets, swaps, and tread measurements.
type Service struct {
	DB       *db.DB
	Clock    clock.Clock
	Vehicles *vehicles.Service
	// CollectFiles returns attachment storage keys of a tyre set before deletion.
	CollectFiles func(ctx context.Context, tx *sql.Tx, setID int64) ([]string, error)
	// RemoveFiles deletes collected files after commit.
	RemoveFiles func(keys []string)
}

// SetInput is the complete editable payload for creating or replacing a tyre set.
type SetInput struct {
	Name            string
	Season          string
	Brand           string
	Model           string
	SizeFront       string
	SizeRear        string
	DotFront        string
	DotRear         string
	WheelDetails    string
	StorageLocation string
	PurchaseDate    *string
	// PurchaseCostCents is the cost of the tyres, WheelsCostCents that of the
	// wheels (rims), each optional.
	PurchaseCostCents *int64
	WheelsCostCents   *int64
	Retired           bool
	Notes             string
}

// Set is a stored tyre set enriched with its derived mounted state, total
// distance driven, and latest tread measurement.
type Set struct {
	store.TyreSet
	Mounted     bool
	DistanceKm  *int64
	LatestTread *TreadMeasurement
	TreadCount  int
}

// TotalCents sums the tyres and wheels costs (0 when neither is set).
func (s Set) TotalCents() int64 {
	return s.PurchaseCostCents.Int64 + s.WheelsCostCents.Int64
}

// SwapInput is the payload for recording or updating a tyre mount/swap/unmount.
type SwapInput struct {
	MountedSetID   *int64
	UnmountedSetID *int64
	SwappedOn      string
	OdometerKm     *int64
	HourMeterID    *int64
	Hours          *float64
	// ServiceLogID optionally links the swap to the service log entry it was
	// done in; the entry must belong to the same vehicle.
	ServiceLogID *int64
	Notes        string
}

// Swap is a stored swap event with optional set names and hour helper.
type Swap struct {
	store.TyreSwap
	MountedSetName   string
	UnmountedSetName string
}

// Hours returns the hour meter reading at the swap, or nil if unset or if the
// hour meter was deleted.
func (s Swap) Hours() *float64 {
	return hoursFloat(s.HourMeterID, s.HoursTenths)
}

// TreadInput is the payload for logging or replacing a tread depth measurement.
type TreadInput struct {
	MeasuredOn   string
	OdometerKm   *int64
	HourMeterID  *int64
	Hours        *float64
	FrontLeftMM  *float64
	FrontRightMM *float64
	RearLeftMM   *float64
	RearRightMM  *float64
	FrontMM      *float64
	RearMM       *float64
	Notes        string
}

// TreadMeasurement is a stored tread depth measurement with its parent vehicle
// ID and convenience helpers.
type TreadMeasurement struct {
	store.TyreTreadMeasurement
	VehicleID int64
}

// Hours returns the hour meter reading at measurement, or nil if unset or if
// the hour meter was deleted.
func (m TreadMeasurement) Hours() *float64 {
	return hoursFloat(m.HourMeterID, m.HoursTenths)
}

// MinDepthMM returns the smallest recorded tread depth across all positions,
// or nil if no positions were recorded.
func (m TreadMeasurement) MinDepthMM() *float64 {
	var minVal *float64
	for _, c := range []sql.NullFloat64{
		m.FrontLeftMm, m.FrontRightMm, m.RearLeftMm, m.RearRightMm, m.FrontMm, m.RearMm,
	} {
		if !c.Valid {
			continue
		}
		if minVal == nil || c.Float64 < *minVal {
			v := c.Float64
			minVal = &v
		}
	}
	return minVal
}

func hoursFloat(meter, tenths sql.NullInt64) *float64 {
	if !meter.Valid || !tenths.Valid {
		return nil
	}
	h := vehicles.TenthsToHours(tenths.Int64)
	return &h
}

func boolInt(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

func nullStr(p *string) sql.NullString {
	if p == nil {
		return sql.NullString{}
	}
	return sql.NullString{String: *p, Valid: true}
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

func trimLen(v *apperr.Validation, s *string, field string, maxLen int) {
	*s = strings.TrimSpace(*s)
	v.Check(utf8.RuneCountInString(*s) > maxLen, field, "validation.length")
}

// optionalDate validates an optional YYYY-MM-DD date; empty strings become nil.
func (s *Service) optionalDate(v *apperr.Validation, d **string, field string) {
	if *d == nil {
		return
	}
	trimmed := strings.TrimSpace(**d)
	if trimmed == "" {
		*d = nil
		return
	}
	**d = trimmed
	if _, ok := vehicles.ParseDate(trimmed); !ok {
		v.Add(field, "validation.date")
		return
	}
	v.Check(trimmed > s.Clock.Today(), field, "validation.future_date")
}

// requiredDate validates a required YYYY-MM-DD date that may not lie in the future.
func (s *Service) requiredDate(v *apperr.Validation, d *string, field string) {
	*d = strings.TrimSpace(*d)
	if *d == "" {
		v.Add(field, "validation.required")
		return
	}
	if _, ok := vehicles.ParseDate(*d); !ok {
		v.Add(field, "validation.date")
		return
	}
	v.Check(*d > s.Clock.Today(), field, "validation.future_date")
}

// validDOT reports whether s is empty or a 4-digit ASCII WWYY DOT code with
// week 01..53.
func validDOT(s string) bool {
	if s == "" {
		return true
	}
	if len(s) != 4 {
		return false
	}
	for i := range 4 {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	week := int(s[0]-'0')*10 + int(s[1]-'0')
	return week >= 1 && week <= 53
}

func validateHours(ctx context.Context, q *store.Queries, vehicleID int64, meterID *int64, hours *float64, v *apperr.Validation) (sql.NullInt64, sql.NullInt64, error) {
	if meterID == nil && hours == nil {
		return sql.NullInt64{}, sql.NullInt64{}, nil
	}
	var tenths int64
	hoursOK := false
	if hours == nil {
		v.Add("hours", "validation.required")
	} else {
		tenths, hoursOK = vehicles.HoursToTenths(*hours)
		v.Check(!hoursOK, "hours", "validation.range")
	}
	if meterID == nil {
		v.Add("hour_meter_id", "validation.required")
		return sql.NullInt64{}, sql.NullInt64{}, nil
	}
	if err := vehicles.ValidateReadings(ctx, q, vehicleID, []vehicles.HoursReading{{MeterID: *meterID, HoursTenths: tenths}}, false, "hour_meter_id", v); err != nil {
		return sql.NullInt64{}, sql.NullInt64{}, err
	}
	if !hoursOK {
		return sql.NullInt64{}, sql.NullInt64{}, nil
	}
	return sql.NullInt64{Int64: *meterID, Valid: true}, sql.NullInt64{Int64: tenths, Valid: true}, nil
}

func (s *Service) validateSet(in *SetInput, currentlyMounted bool) error {
	var v apperr.Validation
	trimLen(&v, &in.Name, "name", 120)
	v.Check(in.Name == "", "name", "validation.required")

	in.Season = strings.TrimSpace(in.Season)
	v.Check(!slices.Contains(Seasons, in.Season), "season", "validation.invalid_choice")

	trimLen(&v, &in.Brand, "brand", 120)
	trimLen(&v, &in.Model, "model", 120)
	trimLen(&v, &in.SizeFront, "size_front", 64)
	trimLen(&v, &in.SizeRear, "size_rear", 64)

	in.DotFront = strings.TrimSpace(in.DotFront)
	v.Check(!validDOT(in.DotFront), "dot_front", "tyres.dot_invalid")
	in.DotRear = strings.TrimSpace(in.DotRear)
	v.Check(!validDOT(in.DotRear), "dot_rear", "tyres.dot_invalid")

	trimLen(&v, &in.WheelDetails, "wheel_details", 120)
	trimLen(&v, &in.StorageLocation, "storage_location", 120)
	trimLen(&v, &in.Notes, "notes", 10000)

	s.optionalDate(&v, &in.PurchaseDate, "purchase_date")
	v.Check(in.PurchaseCostCents != nil && *in.PurchaseCostCents < 0, "purchase_cost_cents", "validation.non_negative")
	v.Check(in.WheelsCostCents != nil && *in.WheelsCostCents < 0, "wheels_cost_cents", "validation.non_negative")
	v.Check(in.Retired && currentlyMounted, "retired", "tyres.cannot_retire_mounted")
	return v.Err()
}

func getSet(ctx context.Context, q *store.Queries, id int64) (store.TyreSet, error) {
	row, err := q.GetTyreSet(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return store.TyreSet{}, apperr.NotFound()
	}
	return row, err
}

func getSwap(ctx context.Context, q *store.Queries, id int64) (store.TyreSwap, error) {
	row, err := q.GetTyreSwap(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return store.TyreSwap{}, apperr.NotFound()
	}
	return row, err
}

func getTread(ctx context.Context, q *store.Queries, id int64) (store.TyreTreadMeasurement, error) {
	row, err := q.GetTyreTreadMeasurement(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return store.TyreTreadMeasurement{}, apperr.NotFound()
	}
	return row, err
}

// computeStats walks a vehicle's swaps in ascending chronological order
// (swapped_on ASC, id ASC) and computes the currently mounted set ID and total
// driven distance in km per tyre set. When veh.HasOdometer == 0, distances are
// omitted (returned map is nil).
func computeStats(veh store.Vehicle, swapsAsc []store.TyreSwap) (mountedSetID *int64, distanceBySet map[int64]int64) {
	var currentSetID *int64
	var stintStartKm *int64
	if veh.HasOdometer == 1 {
		distanceBySet = map[int64]int64{}
	}

	for _, sw := range swapsAsc {
		if currentSetID != nil && veh.HasOdometer == 1 && stintStartKm != nil && sw.OdometerKm.Valid && sw.OdometerKm.Int64 >= *stintStartKm {
			distanceBySet[*currentSetID] += sw.OdometerKm.Int64 - *stintStartKm
		}
		if sw.MountedSetID.Valid {
			id := sw.MountedSetID.Int64
			currentSetID = &id
			if sw.OdometerKm.Valid {
				km := sw.OdometerKm.Int64
				stintStartKm = &km
			} else {
				stintStartKm = nil
			}
		} else {
			currentSetID = nil
			stintStartKm = nil
		}
	}

	if veh.HasOdometer == 1 && currentSetID != nil && stintStartKm != nil && veh.CurrentOdometerKm >= *stintStartKm {
		distanceBySet[*currentSetID] += veh.CurrentOdometerKm - *stintStartKm
	}
	return currentSetID, distanceBySet
}

func buildSet(row store.TyreSet, veh store.Vehicle, mountedSetID *int64, distanceBySet map[int64]int64, latest *TreadMeasurement, treadCount int) Set {
	out := Set{
		TyreSet:     row,
		Mounted:     mountedSetID != nil && *mountedSetID == row.ID,
		LatestTread: latest,
		TreadCount:  treadCount,
	}
	if veh.HasOdometer == 1 {
		d := distanceBySet[row.ID]
		out.DistanceKm = &d
	}
	return out
}

func (s *Service) enrichSet(ctx context.Context, q *store.Queries, veh store.Vehicle, row store.TyreSet) (Set, error) {
	swaps, err := q.ListTyreSwapsForVehicleAsc(ctx, row.VehicleID)
	if err != nil {
		return Set{}, err
	}
	treads, err := q.ListTyreTreadForSet(ctx, row.ID)
	if err != nil {
		return Set{}, err
	}
	mountedSetID, distBySet := computeStats(veh, swaps)
	var latest *TreadMeasurement
	if len(treads) > 0 {
		m := TreadMeasurement{TyreTreadMeasurement: treads[0], VehicleID: row.VehicleID}
		latest = &m
	}
	return buildSet(row, veh, mountedSetID, distBySet, latest, len(treads)), nil
}

// CreateSet adds a new tyre set to the vehicle.
func (s *Service) CreateSet(ctx context.Context, vehicleID int64, in SetInput, createdBy int64) (Set, error) {
	var out Set
	err := s.DB.WithTx(ctx, func(tx *sql.Tx) error {
		q := store.New(tx)
		veh, err := vehicles.Get(ctx, q, vehicleID)
		if err != nil {
			return err
		}
		if err := s.validateSet(&in, false); err != nil {
			return err
		}
		now := clock.Timestamp(s.Clock.Now())
		row, err := q.CreateTyreSet(ctx, store.CreateTyreSetParams{
			VehicleID:         vehicleID,
			Name:              in.Name,
			Season:            in.Season,
			Brand:             in.Brand,
			Model:             in.Model,
			SizeFront:         in.SizeFront,
			SizeRear:          in.SizeRear,
			DotFront:          in.DotFront,
			DotRear:           in.DotRear,
			WheelDetails:      in.WheelDetails,
			StorageLocation:   in.StorageLocation,
			PurchaseDate:      nullStr(in.PurchaseDate),
			PurchaseCostCents: nullInt(in.PurchaseCostCents),
			WheelsCostCents:   nullInt(in.WheelsCostCents),
			Retired:           boolInt(in.Retired),
			Notes:             in.Notes,
			CreatedBy:         sql.NullInt64{Int64: createdBy, Valid: createdBy > 0},
			CreatedAt:         now,
			UpdatedAt:         now,
		})
		if err != nil {
			return err
		}
		out, err = s.enrichSet(ctx, q, veh, row)
		return err
	})
	return out, err
}

// GetSet returns one tyre set enriched with mounted state, distance, and latest tread.
func (s *Service) GetSet(ctx context.Context, id int64) (Set, error) {
	q := store.New(s.DB.Reader)
	row, err := getSet(ctx, q, id)
	if err != nil {
		return Set{}, err
	}
	veh, err := vehicles.Get(ctx, q, row.VehicleID)
	if err != nil {
		return Set{}, err
	}
	return s.enrichSet(ctx, q, veh, row)
}

// ReplaceSet overwrites a tyre set's editable fields (PUT).
func (s *Service) ReplaceSet(ctx context.Context, id int64, in SetInput) (Set, error) {
	var out Set
	err := s.DB.WithTx(ctx, func(tx *sql.Tx) error {
		q := store.New(tx)
		cur, err := getSet(ctx, q, id)
		if err != nil {
			return err
		}
		veh, err := vehicles.Get(ctx, q, cur.VehicleID)
		if err != nil {
			return err
		}
		currentlyMounted := false
		if in.Retired {
			swaps, err := q.ListTyreSwapsForVehicle(ctx, cur.VehicleID)
			if err != nil {
				return err
			}
			if len(swaps) > 0 && swaps[0].MountedSetID.Valid && swaps[0].MountedSetID.Int64 == id {
				currentlyMounted = true
			}
		}
		if err := s.validateSet(&in, currentlyMounted); err != nil {
			return err
		}
		row, err := q.UpdateTyreSet(ctx, store.UpdateTyreSetParams{
			Name:              in.Name,
			Season:            in.Season,
			Brand:             in.Brand,
			Model:             in.Model,
			SizeFront:         in.SizeFront,
			SizeRear:          in.SizeRear,
			DotFront:          in.DotFront,
			DotRear:           in.DotRear,
			WheelDetails:      in.WheelDetails,
			StorageLocation:   in.StorageLocation,
			PurchaseDate:      nullStr(in.PurchaseDate),
			PurchaseCostCents: nullInt(in.PurchaseCostCents),
			WheelsCostCents:   nullInt(in.WheelsCostCents),
			Retired:           boolInt(in.Retired),
			Notes:             in.Notes,
			UpdatedAt:         clock.Timestamp(s.Clock.Now()),
			ID:                id,
		})
		if err != nil {
			return err
		}
		out, err = s.enrichSet(ctx, q, veh, row)
		return err
	})
	return out, err
}

// DeleteSet deletes a tyre set (cascading tread measurements and
// attachments), cleans up any swaps left with neither a mounted nor an
// unmounted set, and removes the set's files after commit.
func (s *Service) DeleteSet(ctx context.Context, id int64) error {
	var files []string
	err := s.DB.WithTx(ctx, func(tx *sql.Tx) error {
		q := store.New(tx)
		cur, err := getSet(ctx, q, id)
		if err != nil {
			return err
		}
		if s.CollectFiles != nil {
			if files, err = s.CollectFiles(ctx, tx, id); err != nil {
				return err
			}
		}
		if err := q.DeleteTyreSet(ctx, id); err != nil {
			return err
		}
		return q.DeleteOrphanTyreSwapsForVehicle(ctx, cur.VehicleID)
	})
	if err == nil && s.RemoveFiles != nil && len(files) > 0 {
		s.RemoveFiles(files)
	}
	return err
}

// ListSets returns all tyre sets for a vehicle, enriched with mounted state,
// distance driven, and latest tread measurement.
func (s *Service) ListSets(ctx context.Context, vehicleID int64) ([]Set, error) {
	q := store.New(s.DB.Reader)
	veh, err := vehicles.Get(ctx, q, vehicleID)
	if err != nil {
		return nil, err
	}
	rows, err := q.ListTyreSetsForVehicle(ctx, vehicleID)
	if err != nil {
		return nil, err
	}
	swaps, err := q.ListTyreSwapsForVehicleAsc(ctx, vehicleID)
	if err != nil {
		return nil, err
	}
	treads, err := q.ListTyreTreadForVehicle(ctx, vehicleID)
	if err != nil {
		return nil, err
	}

	mountedSetID, distBySet := computeStats(veh, swaps)
	latestBySet := map[int64]*TreadMeasurement{}
	countBySet := map[int64]int{}
	for _, m := range treads {
		countBySet[m.TyreSetID]++
		if _, exists := latestBySet[m.TyreSetID]; !exists {
			tm := TreadMeasurement{TyreTreadMeasurement: m, VehicleID: vehicleID}
			latestBySet[m.TyreSetID] = &tm
		}
	}

	out := make([]Set, 0, len(rows))
	for _, r := range rows {
		out = append(out, buildSet(r, veh, mountedSetID, distBySet, latestBySet[r.ID], countBySet[r.ID]))
	}
	return out, nil
}

func (s *Service) validateSwap(ctx context.Context, q *store.Queries, veh store.Vehicle, in *SwapInput, alreadyMounted bool) (hourMeterID, hoursTenths sql.NullInt64, mountedName, unmountedName string, err error) {
	var v apperr.Validation
	s.requiredDate(&v, &in.SwappedOn, "swapped_on")
	trimLen(&v, &in.Notes, "notes", 10000)

	if alreadyMounted {
		v.Add("mounted_set_id", "tyres.already_mounted")
	}

	if in.MountedSetID == nil && in.UnmountedSetID == nil {
		v.Add("mounted_set_id", "validation.required")
	}
	if in.MountedSetID != nil && in.UnmountedSetID != nil && *in.MountedSetID == *in.UnmountedSetID && !alreadyMounted {
		v.Add("unmounted_set_id", "validation.invalid_choice")
	}

	if in.MountedSetID != nil && !alreadyMounted {
		mSet, gerr := getSet(ctx, q, *in.MountedSetID)
		if gerr != nil {
			if _, ok := apperr.As(gerr); ok {
				v.Add("mounted_set_id", "validation.invalid_choice")
			} else {
				return sql.NullInt64{}, sql.NullInt64{}, "", "", gerr
			}
		} else if mSet.VehicleID != veh.ID {
			v.Add("mounted_set_id", "validation.invalid_choice")
		} else {
			mountedName = mSet.Name
			v.Check(mSet.Retired == 1, "mounted_set_id", "tyres.cannot_mount_retired")
		}
	}

	if in.UnmountedSetID != nil {
		uSet, gerr := getSet(ctx, q, *in.UnmountedSetID)
		if gerr != nil {
			if _, ok := apperr.As(gerr); ok {
				v.Add("unmounted_set_id", "validation.invalid_choice")
			} else {
				return sql.NullInt64{}, sql.NullInt64{}, "", "", gerr
			}
		} else if uSet.VehicleID != veh.ID {
			v.Add("unmounted_set_id", "validation.invalid_choice")
		} else {
			unmountedName = uSet.Name
		}
	}

	if in.ServiceLogID != nil {
		entry, gerr := q.GetServiceLog(ctx, *in.ServiceLogID)
		if errors.Is(gerr, sql.ErrNoRows) || (gerr == nil && entry.VehicleID != veh.ID) {
			v.Add("service_log_id", "validation.invalid_choice")
		} else if gerr != nil {
			return sql.NullInt64{}, sql.NullInt64{}, "", "", gerr
		}
	}

	if veh.HasOdometer != 1 {
		in.OdometerKm = nil
	}
	v.Check(in.OdometerKm != nil && *in.OdometerKm < 0, "odometer_km", "validation.non_negative")

	meterCol, tenthsCol, herr := validateHours(ctx, q, veh.ID, in.HourMeterID, in.Hours, &v)
	if herr != nil {
		return sql.NullInt64{}, sql.NullInt64{}, "", "", herr
	}
	return meterCol, tenthsCol, mountedName, unmountedName, v.Err()
}

// CreateSwap records a mount, swap, or unmount event for a vehicle. When
// MountedSetID is provided without UnmountedSetID and SwappedOn is on or after
// the latest recorded swap date, any currently mounted set is automatically
// set as UnmountedSetID.
func (s *Service) CreateSwap(ctx context.Context, vehicleID int64, in SwapInput, createdBy int64) (Swap, error) {
	var out Swap
	err := s.DB.WithTx(ctx, func(tx *sql.Tx) error {
		q := store.New(tx)
		veh, err := vehicles.Get(ctx, q, vehicleID)
		if err != nil {
			return err
		}

		alreadyMounted := false
		swappedOnTrimmed := strings.TrimSpace(in.SwappedOn)
		if _, dateOK := vehicles.ParseDate(swappedOnTrimmed); dateOK && in.MountedSetID != nil && in.UnmountedSetID == nil {
			swaps, err := q.ListTyreSwapsForVehicle(ctx, vehicleID)
			if err != nil {
				return err
			}
			if len(swaps) > 0 && swaps[0].MountedSetID.Valid && swappedOnTrimmed >= swaps[0].SwappedOn {
				if swaps[0].MountedSetID.Int64 == *in.MountedSetID {
					alreadyMounted = true
				} else {
					id := swaps[0].MountedSetID.Int64
					in.UnmountedSetID = &id
				}
			}
		}

		meterCol, tenthsCol, mountedName, unmountedName, err := s.validateSwap(ctx, q, veh, &in, alreadyMounted)
		if err != nil {
			return err
		}
		now := clock.Timestamp(s.Clock.Now())
		row, err := q.CreateTyreSwap(ctx, store.CreateTyreSwapParams{
			VehicleID:      vehicleID,
			MountedSetID:   nullInt(in.MountedSetID),
			UnmountedSetID: nullInt(in.UnmountedSetID),
			SwappedOn:      in.SwappedOn,
			OdometerKm:     nullInt(in.OdometerKm),
			HourMeterID:    meterCol,
			HoursTenths:    tenthsCol,
			ServiceLogID:   nullInt(in.ServiceLogID),
			Notes:          in.Notes,
			CreatedBy:      sql.NullInt64{Int64: createdBy, Valid: createdBy > 0},
			CreatedAt:      now,
			UpdatedAt:      now,
		})
		if err != nil {
			return err
		}
		out = Swap{TyreSwap: row, MountedSetName: mountedName, UnmountedSetName: unmountedName}
		return nil
	})
	return out, err
}

func swapSetNames(ctx context.Context, q *store.Queries, row store.TyreSwap) (mountedName, unmountedName string, err error) {
	if row.MountedSetID.Valid {
		s, gerr := q.GetTyreSet(ctx, row.MountedSetID.Int64)
		if gerr != nil && !errors.Is(gerr, sql.ErrNoRows) {
			return "", "", gerr
		}
		mountedName = s.Name
	}
	if row.UnmountedSetID.Valid {
		s, gerr := q.GetTyreSet(ctx, row.UnmountedSetID.Int64)
		if gerr != nil && !errors.Is(gerr, sql.ErrNoRows) {
			return "", "", gerr
		}
		unmountedName = s.Name
	}
	return mountedName, unmountedName, nil
}

// GetSwap returns one tyre swap event.
func (s *Service) GetSwap(ctx context.Context, id int64) (Swap, error) {
	q := store.New(s.DB.Reader)
	row, err := getSwap(ctx, q, id)
	if err != nil {
		return Swap{}, err
	}
	mountedName, unmountedName, err := swapSetNames(ctx, q, row)
	if err != nil {
		return Swap{}, err
	}
	return Swap{TyreSwap: row, MountedSetName: mountedName, UnmountedSetName: unmountedName}, nil
}

// ReplaceSwap overwrites an existing tyre swap event (PUT).
func (s *Service) ReplaceSwap(ctx context.Context, id int64, in SwapInput) (Swap, error) {
	var out Swap
	err := s.DB.WithTx(ctx, func(tx *sql.Tx) error {
		q := store.New(tx)
		cur, err := getSwap(ctx, q, id)
		if err != nil {
			return err
		}
		veh, err := vehicles.Get(ctx, q, cur.VehicleID)
		if err != nil {
			return err
		}
		meterCol, tenthsCol, mountedName, unmountedName, err := s.validateSwap(ctx, q, veh, &in, false)
		if err != nil {
			return err
		}
		row, err := q.UpdateTyreSwap(ctx, store.UpdateTyreSwapParams{
			MountedSetID:   nullInt(in.MountedSetID),
			UnmountedSetID: nullInt(in.UnmountedSetID),
			SwappedOn:      in.SwappedOn,
			OdometerKm:     nullInt(in.OdometerKm),
			HourMeterID:    meterCol,
			HoursTenths:    tenthsCol,
			ServiceLogID:   nullInt(in.ServiceLogID),
			Notes:          in.Notes,
			UpdatedAt:      clock.Timestamp(s.Clock.Now()),
			ID:             id,
		})
		if err != nil {
			return err
		}
		out = Swap{TyreSwap: row, MountedSetName: mountedName, UnmountedSetName: unmountedName}
		return nil
	})
	return out, err
}

// DeleteSwap deletes a tyre swap event.
func (s *Service) DeleteSwap(ctx context.Context, id int64) error {
	return s.DB.WithTx(ctx, func(tx *sql.Tx) error {
		q := store.New(tx)
		if _, err := getSwap(ctx, q, id); err != nil {
			return err
		}
		return q.DeleteTyreSwap(ctx, id)
	})
}

// ListSwaps returns all tyre swap events for a vehicle, newest first.
func (s *Service) ListSwaps(ctx context.Context, vehicleID int64) ([]Swap, error) {
	q := store.New(s.DB.Reader)
	rows, err := q.ListTyreSwapsForVehicle(ctx, vehicleID)
	if err != nil {
		return nil, err
	}
	sets, err := q.ListTyreSetsForVehicle(ctx, vehicleID)
	if err != nil {
		return nil, err
	}
	names := make(map[int64]string, len(sets))
	for _, st := range sets {
		names[st.ID] = st.Name
	}
	out := make([]Swap, 0, len(rows))
	for _, r := range rows {
		sw := Swap{TyreSwap: r}
		if r.MountedSetID.Valid {
			sw.MountedSetName = names[r.MountedSetID.Int64]
		}
		if r.UnmountedSetID.Valid {
			sw.UnmountedSetName = names[r.UnmountedSetID.Int64]
		}
		out = append(out, sw)
	}
	return out, nil
}

func (s *Service) validateTread(ctx context.Context, q *store.Queries, veh store.Vehicle, in *TreadInput) (hourMeterID, hoursTenths sql.NullInt64, err error) {
	var v apperr.Validation
	s.requiredDate(&v, &in.MeasuredOn, "measured_on")
	trimLen(&v, &in.Notes, "notes", 10000)

	if veh.HasOdometer != 1 {
		in.OdometerKm = nil
	}
	v.Check(in.OdometerKm != nil && *in.OdometerKm < 0, "odometer_km", "validation.non_negative")

	meterCol, tenthsCol, herr := validateHours(ctx, q, veh.ID, in.HourMeterID, in.Hours, &v)
	if herr != nil {
		return sql.NullInt64{}, sql.NullInt64{}, herr
	}

	positions := []struct {
		field string
		val   *float64
	}{
		{"front_left_mm", in.FrontLeftMM},
		{"front_right_mm", in.FrontRightMM},
		{"rear_left_mm", in.RearLeftMM},
		{"rear_right_mm", in.RearRightMM},
		{"front_mm", in.FrontMM},
		{"rear_mm", in.RearMM},
	}
	anySet := false
	for _, p := range positions {
		if p.val == nil {
			continue
		}
		anySet = true
		if math.IsNaN(*p.val) || math.IsInf(*p.val, 0) || *p.val < 0 || *p.val > MaxTreadMM {
			v.Add(p.field, "validation.range")
		}
	}
	if !anySet {
		reqField := "front_left_mm"
		if veh.VehicleType == vehicles.TypeMotorcycle {
			reqField = "front_mm"
		}
		v.Add(reqField, "validation.required")
	}

	return meterCol, tenthsCol, v.Err()
}

// CreateTread adds a tread depth measurement to a tyre set.
func (s *Service) CreateTread(ctx context.Context, setID int64, in TreadInput, createdBy int64) (TreadMeasurement, error) {
	var out TreadMeasurement
	err := s.DB.WithTx(ctx, func(tx *sql.Tx) error {
		q := store.New(tx)
		set, err := getSet(ctx, q, setID)
		if err != nil {
			return err
		}
		veh, err := vehicles.Get(ctx, q, set.VehicleID)
		if err != nil {
			return err
		}
		meterCol, tenthsCol, err := s.validateTread(ctx, q, veh, &in)
		if err != nil {
			return err
		}
		now := clock.Timestamp(s.Clock.Now())
		row, err := q.CreateTyreTreadMeasurement(ctx, store.CreateTyreTreadMeasurementParams{
			TyreSetID:    setID,
			MeasuredOn:   in.MeasuredOn,
			OdometerKm:   nullInt(in.OdometerKm),
			HourMeterID:  meterCol,
			HoursTenths:  tenthsCol,
			FrontLeftMm:  nullFloat(in.FrontLeftMM),
			FrontRightMm: nullFloat(in.FrontRightMM),
			RearLeftMm:   nullFloat(in.RearLeftMM),
			RearRightMm:  nullFloat(in.RearRightMM),
			FrontMm:      nullFloat(in.FrontMM),
			RearMm:       nullFloat(in.RearMM),
			Notes:        in.Notes,
			CreatedBy:    sql.NullInt64{Int64: createdBy, Valid: createdBy > 0},
			CreatedAt:    now,
			UpdatedAt:    now,
		})
		if err != nil {
			return err
		}
		out = TreadMeasurement{TyreTreadMeasurement: row, VehicleID: set.VehicleID}
		return nil
	})
	return out, err
}

// GetTread returns one tread depth measurement along with its parent vehicle ID.
func (s *Service) GetTread(ctx context.Context, id int64) (TreadMeasurement, error) {
	q := store.New(s.DB.Reader)
	row, err := getTread(ctx, q, id)
	if err != nil {
		return TreadMeasurement{}, err
	}
	set, err := getSet(ctx, q, row.TyreSetID)
	if err != nil {
		return TreadMeasurement{}, err
	}
	return TreadMeasurement{TyreTreadMeasurement: row, VehicleID: set.VehicleID}, nil
}

// ReplaceTread overwrites a tread depth measurement (PUT).
func (s *Service) ReplaceTread(ctx context.Context, id int64, in TreadInput) (TreadMeasurement, error) {
	var out TreadMeasurement
	err := s.DB.WithTx(ctx, func(tx *sql.Tx) error {
		q := store.New(tx)
		cur, err := getTread(ctx, q, id)
		if err != nil {
			return err
		}
		set, err := getSet(ctx, q, cur.TyreSetID)
		if err != nil {
			return err
		}
		veh, err := vehicles.Get(ctx, q, set.VehicleID)
		if err != nil {
			return err
		}
		meterCol, tenthsCol, err := s.validateTread(ctx, q, veh, &in)
		if err != nil {
			return err
		}
		row, err := q.UpdateTyreTreadMeasurement(ctx, store.UpdateTyreTreadMeasurementParams{
			MeasuredOn:   in.MeasuredOn,
			OdometerKm:   nullInt(in.OdometerKm),
			HourMeterID:  meterCol,
			HoursTenths:  tenthsCol,
			FrontLeftMm:  nullFloat(in.FrontLeftMM),
			FrontRightMm: nullFloat(in.FrontRightMM),
			RearLeftMm:   nullFloat(in.RearLeftMM),
			RearRightMm:  nullFloat(in.RearRightMM),
			FrontMm:      nullFloat(in.FrontMM),
			RearMm:       nullFloat(in.RearMM),
			Notes:        in.Notes,
			UpdatedAt:    clock.Timestamp(s.Clock.Now()),
			ID:           id,
		})
		if err != nil {
			return err
		}
		out = TreadMeasurement{TyreTreadMeasurement: row, VehicleID: set.VehicleID}
		return nil
	})
	return out, err
}

// DeleteTread deletes a tread depth measurement.
func (s *Service) DeleteTread(ctx context.Context, id int64) error {
	return s.DB.WithTx(ctx, func(tx *sql.Tx) error {
		q := store.New(tx)
		if _, err := getTread(ctx, q, id); err != nil {
			return err
		}
		return q.DeleteTyreTreadMeasurement(ctx, id)
	})
}

// ListTread returns all tread measurements for a tyre set, newest first.
func (s *Service) ListTread(ctx context.Context, setID int64) ([]TreadMeasurement, error) {
	q := store.New(s.DB.Reader)
	set, err := getSet(ctx, q, setID)
	if err != nil {
		return nil, err
	}
	rows, err := q.ListTyreTreadForSet(ctx, setID)
	if err != nil {
		return nil, err
	}
	out := make([]TreadMeasurement, 0, len(rows))
	for _, r := range rows {
		out = append(out, TreadMeasurement{TyreTreadMeasurement: r, VehicleID: set.VehicleID})
	}
	return out, nil
}

// ListTreadForVehicle returns all tread measurements across all tyre sets of a
// vehicle, ordered by set ID and newest measurement first.
func (s *Service) ListTreadForVehicle(ctx context.Context, vehicleID int64) ([]TreadMeasurement, error) {
	q := store.New(s.DB.Reader)
	rows, err := q.ListTyreTreadForVehicle(ctx, vehicleID)
	if err != nil {
		return nil, err
	}
	out := make([]TreadMeasurement, 0, len(rows))
	for _, r := range rows {
		out = append(out, TreadMeasurement{TyreTreadMeasurement: r, VehicleID: vehicleID})
	}
	return out, nil
}
