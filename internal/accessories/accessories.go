// Package accessories records parts and extensions fitted to a vehicle after
// purchase (#56): a tow bar, a winch, a set of wheels. They are neither
// service entries nor projects (Constitution II).
package accessories

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/app-torq/torq/internal/apperr"
	"github.com/app-torq/torq/internal/clock"
	"github.com/app-torq/torq/internal/db"
	"github.com/app-torq/torq/internal/store"
	"github.com/app-torq/torq/internal/vehicles"
)

// Service owns accessories.
type Service struct {
	DB       *db.DB
	Clock    clock.Clock
	Vehicles *vehicles.Service
	// CollectFiles returns attachment storage keys of an accessory before deletion.
	CollectFiles func(ctx context.Context, tx *sql.Tx, accessoryID int64) ([]string, error)
	// RemoveFiles deletes collected files after commit.
	RemoveFiles func(keys []string)
}

// Input is a complete accessory; the vehicle comes from the route on create
// and never changes.
type Input struct {
	Name, Manufacturer, Model, PartNumber, Supplier, Notes string
	InstalledOn                                            string
	PurchasedOn, RemovedOn, WarrantyUntil                  *string
	InstalledOdometerKm                                    *int64
	// InstalledHours is the reading of the vehicle's hour meter at installation.
	InstalledHours                       *vehicles.HoursReading
	PartCostCents, InstallationCostCents *int64
	// RefundCents is what was received back on removal (#79); the removal
	// readings mirror the installation ones. All need RemovedOn.
	RefundCents       *int64
	RemovedOdometerKm *int64
	RemovedHours      *vehicles.HoursReading
}

// Accessory is a stored accessory.
type Accessory struct {
	store.Accessory
}

// TotalCents sums the part and installation costs.
func (a Accessory) TotalCents() int64 {
	return a.PartCostCents.Int64 + a.InstallationCostCents.Int64
}

// WarrantyExpired reports whether the warranty ended before today.
func (a Accessory) WarrantyExpired(today string) bool {
	return a.WarrantyUntil.Valid && a.WarrantyUntil.String < today
}

// Hours returns the reading at installation, or nil without one or when its
// hour meter was deleted.
func (a Accessory) Hours() *vehicles.HoursReading {
	return hoursOf(a.InstalledHourMeterID, a.InstalledHoursTenths)
}

// RemovedHours returns the reading at removal, like Hours.
func (a Accessory) RemovedHours() *vehicles.HoursReading {
	return hoursOf(a.RemovedHourMeterID, a.RemovedHoursTenths)
}

func hoursOf(meter, tenths sql.NullInt64) *vehicles.HoursReading {
	if !meter.Valid || !tenths.Valid {
		return nil
	}
	return &vehicles.HoursReading{MeterID: meter.Int64, HoursTenths: tenths.Int64}
}

func trimLen(v *apperr.Validation, s *string, field string, maxLen int) {
	*s = strings.TrimSpace(*s)
	v.Check(utf8.RuneCountInString(*s) > maxLen, field, "validation.length")
}

// date checks an optional date: valid, and not after today unless future is
// allowed. Empty strings count as unset.
func (s *Service) date(v *apperr.Validation, d **string, field string, future bool) {
	if *d == nil {
		return
	}
	if strings.TrimSpace(**d) == "" {
		*d = nil
		return
	}
	if _, ok := vehicles.ParseDate(**d); !ok {
		v.Add(field, "validation.date")
		return
	}
	v.Check(!future && **d > s.Clock.Today(), field, "validation.future_date")
}

func (s *Service) validate(ctx context.Context, q *store.Queries, vehicleID int64, in *Input) error {
	veh, err := vehicles.Get(ctx, q, vehicleID)
	if err != nil {
		return err
	}
	var v apperr.Validation
	trimLen(&v, &in.Name, "name", 120)
	v.Check(in.Name == "", "name", "validation.required")
	trimLen(&v, &in.Manufacturer, "manufacturer", 120)
	trimLen(&v, &in.Model, "model", 120)
	trimLen(&v, &in.PartNumber, "part_number", 64)
	trimLen(&v, &in.Supplier, "supplier", 120)
	trimLen(&v, &in.Notes, "notes", 10000)

	installed := &in.InstalledOn
	s.date(&v, &installed, "installed_on", false)
	if installed == nil {
		v.Add("installed_on", "validation.required")
	}
	s.date(&v, &in.PurchasedOn, "purchased_on", false)
	s.date(&v, &in.RemovedOn, "removed_on", false)
	s.date(&v, &in.WarrantyUntil, "warranty_until", true)
	if _, ok := vehicles.ParseDate(in.InstalledOn); ok {
		v.Check(in.PurchasedOn != nil && *in.PurchasedOn > in.InstalledOn, "purchased_on", "validation.range")
		v.Check(in.RemovedOn != nil && *in.RemovedOn < in.InstalledOn, "removed_on", "validation.range")
	}

	if veh.HasOdometer != 1 {
		in.InstalledOdometerKm, in.RemovedOdometerKm = nil, nil
	}
	v.Check(in.InstalledOdometerKm != nil && *in.InstalledOdometerKm < 0, "installed_odometer_km", "validation.non_negative")
	v.Check(in.RemovedOdometerKm != nil && *in.RemovedOdometerKm < 0, "removed_odometer_km", "validation.non_negative")
	for field, r := range map[string]*vehicles.HoursReading{"installed_hours": in.InstalledHours, "removed_hours": in.RemovedHours} {
		if r == nil {
			continue
		}
		if err := vehicles.ValidateReadings(ctx, q, vehicleID, []vehicles.HoursReading{*r}, false, field, &v); err != nil {
			return err
		}
	}
	v.Check(in.RefundCents != nil && *in.RefundCents < 0, "refund_cents", "validation.non_negative")
	// What happened at removal needs the removal date.
	v.Check(in.RemovedOn == nil && (in.RefundCents != nil || in.RemovedOdometerKm != nil || in.RemovedHours != nil), "removed_on", "validation.required")
	v.Check(in.PartCostCents != nil && *in.PartCostCents < 0, "part_cost_cents", "validation.non_negative")
	v.Check(in.InstallationCostCents != nil && *in.InstallationCostCents < 0, "installation_cost_cents", "validation.non_negative")
	return v.Err()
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

func hoursCols(r *vehicles.HoursReading) (meter, tenths sql.NullInt64) {
	if r == nil {
		return sql.NullInt64{}, sql.NullInt64{}
	}
	return sql.NullInt64{Int64: r.MeterID, Valid: true}, sql.NullInt64{Int64: r.HoursTenths, Valid: true}
}

// Create adds an accessory to the vehicle.
func (s *Service) Create(ctx context.Context, vehicleID int64, in Input, createdBy int64) (Accessory, error) {
	var out Accessory
	err := s.DB.WithTx(ctx, func(tx *sql.Tx) error {
		q := store.New(tx)
		if err := s.validate(ctx, q, vehicleID, &in); err != nil {
			return err
		}
		now := clock.Timestamp(s.Clock.Now())
		meter, tenths := hoursCols(in.InstalledHours)
		rMeter, rTenths := hoursCols(in.RemovedHours)
		a, err := q.CreateAccessory(ctx, store.CreateAccessoryParams{
			VehicleID: vehicleID, Name: in.Name, Manufacturer: in.Manufacturer, Model: in.Model, PartNumber: in.PartNumber,
			Supplier: in.Supplier, PurchasedOn: nullStr(in.PurchasedOn), InstalledOn: in.InstalledOn, RemovedOn: nullStr(in.RemovedOn),
			WarrantyUntil: nullStr(in.WarrantyUntil), InstalledOdometerKm: nullInt(in.InstalledOdometerKm),
			InstalledHourMeterID: meter, InstalledHoursTenths: tenths, PartCostCents: nullInt(in.PartCostCents),
			InstallationCostCents: nullInt(in.InstallationCostCents), Notes: in.Notes,
			CreatedBy: sql.NullInt64{Int64: createdBy, Valid: createdBy > 0}, CreatedAt: now, UpdatedAt: now,
			RefundCents: nullInt(in.RefundCents), RemovedOdometerKm: nullInt(in.RemovedOdometerKm),
			RemovedHourMeterID: rMeter, RemovedHoursTenths: rTenths,
		})
		out = Accessory{a}
		return err
	})
	return out, err
}

// Get returns one accessory.
func (s *Service) Get(ctx context.Context, id int64) (Accessory, error) {
	return get(ctx, store.New(s.DB.Reader), id)
}

func get(ctx context.Context, q *store.Queries, id int64) (Accessory, error) {
	a, err := q.GetAccessory(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return Accessory{}, apperr.NotFound()
	}
	return Accessory{a}, err
}

// Replace overwrites an accessory (PUT).
func (s *Service) Replace(ctx context.Context, id int64, in Input) (Accessory, error) {
	var out Accessory
	err := s.DB.WithTx(ctx, func(tx *sql.Tx) error {
		q := store.New(tx)
		cur, err := get(ctx, q, id)
		if err != nil {
			return err
		}
		if err := s.validate(ctx, q, cur.VehicleID, &in); err != nil {
			return err
		}
		meter, tenths := hoursCols(in.InstalledHours)
		rMeter, rTenths := hoursCols(in.RemovedHours)
		a, err := q.UpdateAccessory(ctx, store.UpdateAccessoryParams{
			Name: in.Name, Manufacturer: in.Manufacturer, Model: in.Model, PartNumber: in.PartNumber,
			Supplier: in.Supplier, PurchasedOn: nullStr(in.PurchasedOn), InstalledOn: in.InstalledOn, RemovedOn: nullStr(in.RemovedOn),
			WarrantyUntil: nullStr(in.WarrantyUntil), InstalledOdometerKm: nullInt(in.InstalledOdometerKm),
			InstalledHourMeterID: meter, InstalledHoursTenths: tenths, PartCostCents: nullInt(in.PartCostCents),
			InstallationCostCents: nullInt(in.InstallationCostCents), Notes: in.Notes,
			UpdatedAt: clock.Timestamp(s.Clock.Now()), RefundCents: nullInt(in.RefundCents),
			RemovedOdometerKm: nullInt(in.RemovedOdometerKm), RemovedHourMeterID: rMeter, RemovedHoursTenths: rTenths, ID: id,
		})
		out = Accessory{a}
		return err
	})
	return out, err
}

// Delete removes an accessory and its files.
func (s *Service) Delete(ctx context.Context, id int64) error {
	var files []string
	err := s.DB.WithTx(ctx, func(tx *sql.Tx) error {
		q := store.New(tx)
		if _, err := get(ctx, q, id); err != nil {
			return err
		}
		if s.CollectFiles != nil {
			var err error
			if files, err = s.CollectFiles(ctx, tx, id); err != nil {
				return err
			}
		}
		return q.DeleteAccessory(ctx, id)
	})
	if err == nil && s.RemoveFiles != nil && len(files) > 0 {
		s.RemoveFiles(files)
	}
	return err
}

// List returns the vehicle's accessories, newest installation first.
func (s *Service) List(ctx context.Context, vehicleID int64) ([]Accessory, error) {
	rows, err := store.New(s.DB.Reader).ListAccessoriesForVehicle(ctx, vehicleID)
	if err != nil {
		return nil, err
	}
	out := make([]Accessory, 0, len(rows))
	for _, r := range rows {
		out = append(out, Accessory{r})
	}
	return out, nil
}

// Filter narrows the garage-wide list.
type Filter struct {
	// VehicleID limits the list to one vehicle; 0 means all.
	VehicleID int64
	// VehicleIDs limits the result to these vehicles; nil means all.
	VehicleIDs []int64
}

// ListAll returns the accessories of every vehicle the filter allows, newest
// installation first (#120).
func (s *Service) ListAll(ctx context.Context, f Filter) ([]Accessory, error) {
	rows, err := store.New(s.DB.Reader).ListAccessories(ctx, store.ListAccessoriesParams{
		VehicleID: f.VehicleID, Scope: db.Scope(f.VehicleIDs),
	})
	if err != nil {
		return nil, err
	}
	out := make([]Accessory, 0, len(rows))
	for _, r := range rows {
		out = append(out, Accessory{r})
	}
	return out, nil
}
