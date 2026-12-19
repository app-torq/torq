package reports

import (
	"context"
	"database/sql"
	"slices"
	"sort"

	"github.com/app-torq/torq/internal/store"
	"github.com/app-torq/torq/internal/vehicles"
)

// Timeline kinds.
const (
	KindService = "service"
	KindRepair  = "repair"
	// An accessory appears when fitted and, once removed, again (#79).
	KindAccessoryInstalled = "accessory_installed"
	KindAccessoryRemoved   = "accessory_removed"
	// A tyre swap appears on its swap date (#104).
	KindTyreSwap = "tyre_swap"
)

// TimelineItem is one read-only entry: a service session, a completed repair
// (FR-046), an accessory fitted or removed (#79), or a tyre swap (#104).
type TimelineItem struct {
	Kind        string
	ID          int64 // the service entry, repair, accessory, or tyre swap
	Date        string
	OdometerKm  int64
	Title       string  // repairs, accessories, and tyre swaps
	Subtitle    string  // tyre swaps: unmounted set name when both sets are recorded
	EntityID    *int64  // tyre swaps: mounted set ID if present, else unmounted set ID
	Axle        string  // tyre swaps: tyres.AxleAll, AxleFront or AxleRear (#237)
	CategoryIDs []int64 // services
	TotalCents  int64
	// OdometerRecorded is false for entries of a vehicle without an odometer.
	OdometerRecorded bool
	MeterReadings    []vehicles.HoursReading
}

// Timeline merges service logs (by service_date), completed repairs (by
// completed_on) and accessories (by installed_on and removed_on), newest first.
//
// Kinds the reader's role doesn't see are left out before paging (#49).
func (s *Service) Timeline(ctx context.Context, vehicleID int64, from, to string, limit, offset int64, kinds TimelineKinds) ([]TimelineItem, int64, error) {
	lo, hi, err := bounds(from, to)
	if err != nil {
		return nil, 0, err
	}
	if _, err := s.Vehicles.Get(ctx, vehicleID); err != nil {
		return nil, 0, err
	}
	q := store.New(s.DB.Reader)
	logs, err := q.TimelineServiceLogs(ctx, store.TimelineServiceLogsParams{VehicleID: vehicleID, FromDate: lo, ToDate: hi})
	if err != nil {
		return nil, 0, err
	}
	reps, err := q.TimelineRepairs(ctx, store.TimelineRepairsParams{VehicleID: vehicleID, FromDate: sqlStr(lo), ToDate: sqlStr(hi)})
	if err != nil {
		return nil, 0, err
	}
	if !kinds.Services {
		logs = nil
	}
	if !kinds.Repairs {
		reps = nil
	}

	services := make([]TimelineItem, 0, len(logs))
	if len(logs) > 0 {
		ids := make([]int64, len(logs))
		for i, l := range logs {
			ids[i] = l.ID
		}
		items, err := q.ListServiceLogItemsForLogs(ctx, ids)
		if err != nil {
			return nil, 0, err
		}
		cats := map[int64][]int64{}
		totals := map[int64]int64{}
		for _, it := range items {
			cats[it.ServiceLogID] = append(cats[it.ServiceLogID], it.CategoryID)
			if it.CostCents.Valid {
				totals[it.ServiceLogID] += it.CostCents.Int64
			}
		}
		for _, l := range logs {
			services = append(services, TimelineItem{Kind: KindService, ID: l.ID, Date: l.ServiceDate, OdometerKm: l.OdometerKm,
				CategoryIDs: cats[l.ID], TotalCents: totals[l.ID] + l.ExtraCostCents, OdometerRecorded: l.OdometerRecorded == 1})
		}
	}
	repairsOut := make([]TimelineItem, 0, len(reps))
	if len(reps) > 0 {
		ids := make([]int64, len(reps))
		for i, r := range reps {
			ids[i] = r.ID
		}
		totals, err := q.RepairTotals(ctx, ids)
		if err != nil {
			return nil, 0, err
		}
		byID := map[int64]int64{}
		for _, t := range totals {
			byID[t.RepairLogID] = t.TotalCents
		}
		for _, r := range reps {
			repairsOut = append(repairsOut, TimelineItem{Kind: KindRepair, ID: r.ID, Date: r.CompletedOn.String,
				OdometerKm: r.CompletionOdometerKm.Int64, Title: r.Title, TotalCents: byID[r.ID], OdometerRecorded: r.CompletionOdometerRecorded == 1})
		}
	}

	if err := attachTimelineReadings(ctx, q, services, repairsOut); err != nil {
		return nil, 0, err
	}
	var acc []TimelineItem
	if kinds.Accessories && s.Accessories != nil {
		if acc, err = s.accessoryItems(ctx, vehicleID, lo, hi); err != nil {
			return nil, 0, err
		}
	}
	var tyr []TimelineItem
	if kinds.Tyres && s.Tyres != nil {
		if tyr, err = s.tyreSwapItems(ctx, vehicleID, lo, hi); err != nil {
			return nil, 0, err
		}
	}
	// On equal dates and readings, services come before repairs, accessories, and tyre swaps.
	merged := slices.Concat(services, repairsOut, acc, tyr)
	sort.SliceStable(merged, func(i, j int) bool { return before(merged[i], merged[j]) })
	total := int64(len(merged))
	if offset >= total {
		return []TimelineItem{}, total, nil
	}
	end := min(offset+limit, total)
	return merged[offset:end], total, nil
}

// TimelineKinds says which kinds of entries the timeline contains.
type TimelineKinds struct{ Services, Repairs, Accessories, Tyres bool }

// AllKinds is a timeline with every kind of entry.
var AllKinds = TimelineKinds{Services: true, Repairs: true, Accessories: true, Tyres: true}

// before orders entries newest first: by date, then by reading.
func before(a, b TimelineItem) bool {
	if a.Date != b.Date {
		return a.Date > b.Date
	}
	return a.OdometerKm > b.OdometerKm
}

// accessoryItems lists the fitting and removal of the vehicle's accessories
// within [lo, hi]. A removal counts what was received back as a negative sum.
func (s *Service) accessoryItems(ctx context.Context, vehicleID int64, lo, hi string) ([]TimelineItem, error) {
	list, err := s.Accessories.List(ctx, vehicleID)
	if err != nil {
		return nil, err
	}
	in := func(d string) bool { return d >= lo && d <= hi }
	readings := func(r *vehicles.HoursReading) []vehicles.HoursReading {
		if r == nil {
			return nil
		}
		return []vehicles.HoursReading{*r}
	}
	var out []TimelineItem
	for _, a := range list {
		if in(a.InstalledOn) {
			out = append(out, TimelineItem{Kind: KindAccessoryInstalled, ID: a.ID, Date: a.InstalledOn, Title: a.Name,
				OdometerKm: a.InstalledOdometerKm.Int64, OdometerRecorded: a.InstalledOdometerKm.Valid,
				TotalCents: a.TotalCents(), MeterReadings: readings(a.Hours())})
		}
		if a.RemovedOn.Valid && in(a.RemovedOn.String) {
			out = append(out, TimelineItem{Kind: KindAccessoryRemoved, ID: a.ID, Date: a.RemovedOn.String, Title: a.Name,
				OdometerKm: a.RemovedOdometerKm.Int64, OdometerRecorded: a.RemovedOdometerKm.Valid,
				TotalCents: -a.RefundCents.Int64, MeterReadings: readings(a.RemovedHours())})
		}
	}
	return out, nil
}

// tyreSwapItems lists the vehicle's tyre swaps within [lo, hi].
func (s *Service) tyreSwapItems(ctx context.Context, vehicleID int64, lo, hi string) ([]TimelineItem, error) {
	list, err := s.Tyres.ListSwaps(ctx, vehicleID)
	if err != nil {
		return nil, err
	}
	var out []TimelineItem
	for _, sw := range list {
		if sw.SwappedOn < lo || sw.SwappedOn > hi {
			continue
		}
		title := sw.MountedSetName
		subtitle := ""
		if title == "" {
			title = sw.UnmountedSetName
		} else if sw.UnmountedSetName != "" {
			subtitle = sw.UnmountedSetName
		}
		var entityID *int64
		if sw.MountedSetID.Valid {
			id := sw.MountedSetID.Int64
			entityID = &id
		} else if sw.UnmountedSetID.Valid {
			id := sw.UnmountedSetID.Int64
			entityID = &id
		}
		var readings []vehicles.HoursReading
		if sw.HourMeterID.Valid && sw.HoursTenths.Valid {
			readings = []vehicles.HoursReading{{MeterID: sw.HourMeterID.Int64, HoursTenths: sw.HoursTenths.Int64}}
		}
		out = append(out, TimelineItem{
			Kind:             KindTyreSwap,
			ID:               sw.ID,
			Date:             sw.SwappedOn,
			OdometerKm:       sw.OdometerKm.Int64,
			OdometerRecorded: sw.OdometerKm.Valid,
			Title:            title,
			Subtitle:         subtitle,
			EntityID:         entityID,
			Axle:             sw.Axle,
			MeterReadings:    readings,
		})
	}
	return out, nil
}

// attachTimelineReadings adds the hour meter readings of the entries.
func attachTimelineReadings(ctx context.Context, q *store.Queries, services, repairs []TimelineItem) error {
	ids := func(items []TimelineItem) []sql.NullInt64 {
		out := make([]sql.NullInt64, len(items))
		for i, it := range items {
			out[i] = sql.NullInt64{Int64: it.ID, Valid: true}
		}
		return out
	}
	if len(services) > 0 {
		rows, err := q.ListServiceLogMeterReadings(ctx, ids(services))
		if err != nil {
			return err
		}
		by := map[int64][]vehicles.HoursReading{}
		for _, r := range rows {
			by[r.ServiceLogID.Int64] = append(by[r.ServiceLogID.Int64], vehicles.HoursReading{MeterID: r.HourMeterID, HoursTenths: r.HoursTenths})
		}
		for i := range services {
			services[i].MeterReadings = by[services[i].ID]
		}
	}
	if len(repairs) > 0 {
		rows, err := q.ListRepairMeterReadings(ctx, ids(repairs))
		if err != nil {
			return err
		}
		by := map[int64][]vehicles.HoursReading{}
		for _, r := range rows {
			by[r.RepairLogID.Int64] = append(by[r.RepairLogID.Int64], vehicles.HoursReading{MeterID: r.HourMeterID, HoursTenths: r.HoursTenths})
		}
		for i := range repairs {
			repairs[i].MeterReadings = by[repairs[i].ID]
		}
	}
	return nil
}
