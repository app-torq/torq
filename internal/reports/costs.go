// Package reports aggregates spending, builds the vehicle timeline and exports
// the vehicle history. It is the only package that reads both the Service
// Logbook and the Self-Repair Log (Constitution II), and it never writes.
package reports

import (
	"context"
	"slices"
	"sort"

	"github.com/app-torq/torq/internal/accessories"
	"github.com/app-torq/torq/internal/apperr"
	"github.com/app-torq/torq/internal/db"
	"github.com/app-torq/torq/internal/repairs"
	"github.com/app-torq/torq/internal/servicelog"
	"github.com/app-torq/torq/internal/store"
	"github.com/app-torq/torq/internal/tyres"
	"github.com/app-torq/torq/internal/vehicles"
)

// Service computes reports.
type Service struct {
	DB         *db.DB
	Vehicles   *vehicles.Service
	ServiceLog *servicelog.Service
	Repairs    *repairs.Service
	// Accessories are read for the cost report and the history (#56).
	Accessories *accessories.Service
	// Tyres are read for the timeline, cost report, and history (#104).
	Tyres *tyres.Service
}

// Range bounds; empty means open-ended.
const (
	minDate = "0000-01-01"
	maxDate = "9999-12-31"
)

func bounds(from, to string) (string, string, error) {
	var v apperr.Validation
	if from != "" {
		if _, ok := vehicles.ParseDate(from); !ok {
			v.Add("from", "validation.date")
		}
	} else {
		from = minDate
	}
	if to != "" {
		if _, ok := vehicles.ParseDate(to); !ok {
			v.Add("to", "validation.date")
		}
	} else {
		to = maxDate
	}
	if err := v.Err(); err != nil {
		return "", "", err
	}
	if from > to {
		return "", "", apperr.Unprocessable("report.invalid_range", nil)
	}
	return from, to, nil
}

// Costs is a spending breakdown in integer cents (FR-044, FR-045).
type Costs struct {
	TotalCents          int64
	RoutineServiceCents int64
	SelfRepairCents     int64
	// AccessoriesCents is the part and installation cost of accessories (#56),
	// less what was received back for those removed in the period (#79).
	AccessoriesCents int64
	// AccessoryRefundsCents is what was received back, already subtracted.
	AccessoryRefundsCents int64
	// TyresCents is the purchase cost of tyre and wheel sets (#104): tyres plus
	// wheels (#146), and of the spare wheel (#236).
	TyresCents int64
	// FuelCents is the fill-ups' total cost (#184); by cost type it counts
	// as other.
	FuelCents   int64
	PartsCents  int64
	FluidsCents int64
	OtherCents  int64
	// DistanceKm is nil when fewer than two readings exist or the distance is zero.
	DistanceKm *int64
	// HoursTenths is the operating hours of a vehicle tracked by hours only,
	// nil like DistanceKm; garage totals never add hours up.
	HoursTenths *int64
}

// CostPerHourCents returns fractional cents per operating hour, or nil without hours.
func (c Costs) CostPerHourCents() *float64 {
	if c.HoursTenths == nil {
		return nil
	}
	v := float64(c.TotalCents) * 10 / float64(*c.HoursTenths)
	return &v
}

// CostPerKmCents returns fractional cents per km, or nil without distance.
func (c Costs) CostPerKmCents() *float64 {
	if c.DistanceKm == nil {
		return nil
	}
	v := float64(c.TotalCents) / float64(*c.DistanceKm)
	return &v
}

// VehicleCosts is one vehicle's share of a garage-wide report.
type VehicleCosts struct {
	VehicleID int64
	Costs
}

// CostReport is the result for a vehicle or the whole garage.
type CostReport struct {
	From, To string
	Costs
	ByVehicle []VehicleCosts // garage-wide only
}

// CostReport sums Routine Service (items + extra costs), completed
// Self-Repair projects (quantity × unit cost) and accessories (part and
// installation cost, dated by purchase or installation) in [from, to]. vehicleID 0 means
// the whole garage, limited to visible vehicles (nil = all); its distance is
// the sum of per-vehicle distances.
func (s *Service) CostReport(ctx context.Context, vehicleID int64, from, to string, visible []int64) (CostReport, error) {
	return s.CostReportFrom(ctx, vehicleID, from, to, visible, AllSources)
}

// CostSources picks the areas a cost report adds up, so a role that doesn't
// see e.g. projects doesn't learn their costs from the totals (#49).
type CostSources struct {
	Services, Repairs, Accessories, Tyres bool
	// Fuel adds fill-ups (#184), whether or not fuel logging is on.
	Fuel bool
}

// AllSources adds up everything.
var AllSources = CostSources{Services: true, Repairs: true, Accessories: true, Tyres: true, Fuel: true}

// CostReportFrom is CostReport limited to the areas in src.
func (s *Service) CostReportFrom(ctx context.Context, vehicleID int64, from, to string, visible []int64, src CostSources) (CostReport, error) {
	lo, hi, err := bounds(from, to)
	if err != nil {
		return CostReport{}, err
	}
	if vehicleID != 0 {
		if _, err := s.Vehicles.Get(ctx, vehicleID); err != nil {
			return CostReport{}, err
		}
	}
	q := store.New(s.DB.Reader)
	per := map[int64]*Costs{}
	get := func(id int64) *Costs {
		if per[id] == nil {
			per[id] = &Costs{}
		}
		return per[id]
	}
	addType := func(c *Costs, costType string, cents int64) {
		if costType == "fluids" {
			c.FluidsCents += cents
		} else {
			c.PartsCents += cents
		}
	}

	if src.Services {
		svc, err := q.ServiceCostsByType(ctx, store.ServiceCostsByTypeParams{VehicleID: vehicleID, FromDate: lo, ToDate: hi})
		if err != nil {
			return CostReport{}, err
		}
		for _, r := range svc {
			c := get(r.VehicleID)
			c.RoutineServiceCents += r.Cents
			addType(c, r.CostType, r.Cents)
		}
		extra, err := q.ServiceExtraCosts(ctx, store.ServiceExtraCostsParams{VehicleID: vehicleID, FromDate: lo, ToDate: hi})
		if err != nil {
			return CostReport{}, err
		}
		for _, r := range extra {
			c := get(r.VehicleID)
			c.RoutineServiceCents += r.Cents
			c.OtherCents += r.Cents
		}
	}
	if src.Repairs {
		rep, err := q.RepairCostsByType(ctx, store.RepairCostsByTypeParams{VehicleID: vehicleID, FromDate: sqlStr(lo), ToDate: sqlStr(hi)})
		if err != nil {
			return CostReport{}, err
		}
		for _, r := range rep {
			c := get(r.VehicleID)
			c.SelfRepairCents += r.Cents
			addType(c, r.CostType, r.Cents)
		}
	}
	if src.Accessories {
		acc, err := q.AccessoryCosts(ctx, store.AccessoryCostsParams{VehicleID: vehicleID, FromDate: lo, ToDate: hi})
		if err != nil {
			return CostReport{}, err
		}
		for _, r := range acc {
			c := get(r.VehicleID)
			c.AccessoriesCents += r.PartCents + r.InstallationCents
			c.PartsCents += r.PartCents
			c.OtherCents += r.InstallationCents
		}
		refunds, err := q.AccessoryRefunds(ctx, store.AccessoryRefundsParams{VehicleID: vehicleID, FromDate: lo, ToDate: hi})
		if err != nil {
			return CostReport{}, err
		}
		for _, r := range refunds {
			c := get(r.VehicleID)
			c.AccessoriesCents -= r.RefundCents
			c.PartsCents -= r.RefundCents
			c.AccessoryRefundsCents += r.RefundCents
		}
	}
	if src.Tyres {
		tyr, err := q.TyreSetCosts(ctx, store.TyreSetCostsParams{VehicleID: vehicleID, FromDate: lo, ToDate: hi})
		if err != nil {
			return CostReport{}, err
		}
		for _, r := range tyr {
			c := get(r.VehicleID)
			c.TyresCents += r.PurchaseCents
			c.PartsCents += r.PurchaseCents
		}
		spares, err := q.TyreSpareWheelCosts(ctx, store.TyreSpareWheelCostsParams{VehicleID: vehicleID, FromDate: lo, ToDate: hi})
		if err != nil {
			return CostReport{}, err
		}
		for _, r := range spares {
			c := get(r.VehicleID)
			c.TyresCents += r.PurchaseCents
			c.PartsCents += r.PurchaseCents
		}
	}
	if src.Fuel {
		fuel, err := q.FuelCosts(ctx, store.FuelCostsParams{VehicleID: vehicleID, FromDate: lo, ToDate: hi})
		if err != nil {
			return CostReport{}, err
		}
		for _, r := range fuel {
			c := get(r.VehicleID)
			c.FuelCents += r.FuelCents
			c.OtherCents += r.FuelCents
		}
	}
	ranges, err := q.ReadingRange(ctx, store.ReadingRangeParams{VehicleID: vehicleID, FromDate: lo, ToDate: hi})
	if err != nil {
		return CostReport{}, err
	}
	for _, r := range ranges {
		if r.Readings >= 2 && r.MaxKm > r.MinKm {
			d := r.MaxKm - r.MinKm
			get(r.VehicleID).DistanceKm = &d
		}
	}

	hours, err := q.HourReadingRange(ctx, store.HourReadingRangeParams{VehicleID: vehicleID, FromDate: lo, ToDate: hi})
	if err != nil {
		return CostReport{}, err
	}
	for _, r := range hours {
		if r.Readings >= 2 && r.MaxTenths > r.MinTenths {
			h := r.MaxTenths - r.MinTenths
			get(r.VehicleID).HoursTenths = &h
		}
	}

	out := CostReport{From: from, To: to}
	ids := make([]int64, 0, len(per))
	for id := range per {
		if visible == nil || slices.Contains(visible, id) {
			ids = append(ids, id)
		}
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	var distance int64
	hasDistance := false
	for _, id := range ids {
		c := per[id]
		c.TotalCents = c.RoutineServiceCents + c.SelfRepairCents + c.AccessoriesCents + c.TyresCents + c.FuelCents
		out.TotalCents += c.TotalCents
		out.RoutineServiceCents += c.RoutineServiceCents
		out.SelfRepairCents += c.SelfRepairCents
		out.AccessoriesCents += c.AccessoriesCents
		out.AccessoryRefundsCents += c.AccessoryRefundsCents
		out.TyresCents += c.TyresCents
		out.FuelCents += c.FuelCents
		out.PartsCents += c.PartsCents
		out.FluidsCents += c.FluidsCents
		out.OtherCents += c.OtherCents
		if c.DistanceKm != nil {
			distance += *c.DistanceKm
			hasDistance = true
		}
		if vehicleID == 0 {
			out.ByVehicle = append(out.ByVehicle, VehicleCosts{VehicleID: id, Costs: *c})
		}
	}
	if hasDistance {
		out.DistanceKm = &distance
	}
	if vehicleID != 0 && per[vehicleID] != nil {
		out.HoursTenths = per[vehicleID].HoursTenths
	}
	return out, nil
}
