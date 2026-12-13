package fuel

import (
	"cmp"
	"slices"

	"github.com/app-torq/torq/internal/store"
)

// Segment is the economy measured at a full fill-up: the fuel added since the
// previous full fill-up (all fill-ups after it, this one included) over the
// distance between the two. Values are metric; clients convert them.
type Segment struct {
	DistanceKm int64
	VolumeMl   int64
}

// Summary sums a vehicle's fill-ups. The average economy is
// MeasuredVolumeMl over MeasuredDistanceKm, computed by the client in its
// unit.
type Summary struct {
	Count              int64
	TotalVolumeMl      int64
	TotalCostCents     int64
	MeasuredDistanceKm int64
	MeasuredVolumeMl   int64
}

// Economy computes the measured segments of a vehicle's fill-ups, keyed by
// the ID of the full fill-up that closes each one, and the summary.
//
// Fill-ups with an odometer are walked in odometer order (then date, then
// ID), so the order they were entered in doesn't matter. A segment runs from
// one full fill-up (the anchor) to the next and is measured only when nothing
// breaks it: no fill-up in it is marked missed_previous, no fill-up without an
// odometer is dated within it, the distance is positive and the dates don't
// run backwards. Partial fill-ups get no segment of their own; their volume
// counts toward the next full one.
func Economy(fills []store.FuelFillUp) (map[int64]Segment, Summary) {
	var sum Summary
	var withOdo []store.FuelFillUp
	var noOdoDates []string
	for _, f := range fills {
		sum.Count++
		sum.TotalVolumeMl += f.VolumeMl
		if f.TotalCostCents.Valid {
			sum.TotalCostCents += f.TotalCostCents.Int64
		}
		if f.OdometerKm.Valid {
			withOdo = append(withOdo, f)
		} else {
			noOdoDates = append(noOdoDates, f.FillDate)
		}
	}
	slices.SortFunc(withOdo, func(a, b store.FuelFillUp) int {
		return cmp.Or(cmp.Compare(a.OdometerKm.Int64, b.OdometerKm.Int64), cmp.Compare(a.FillDate, b.FillDate), cmp.Compare(a.ID, b.ID))
	})

	segments := map[int64]Segment{}
	var anchor *store.FuelFillUp
	var acc int64
	for i := range withOdo {
		f := &withOdo[i]
		if f.MissedPrevious == 1 {
			// A fill-up was not logged before this one: nothing is measured
			// across the gap.
			anchor, acc = nil, 0
		}
		acc += f.VolumeMl
		if f.FullTank != 1 {
			continue
		}
		if anchor != nil {
			dist := f.OdometerKm.Int64 - anchor.OdometerKm.Int64
			if dist > 0 && f.FillDate >= anchor.FillDate && !datedWithin(noOdoDates, anchor.FillDate, f.FillDate) {
				segments[f.ID] = Segment{DistanceKm: dist, VolumeMl: acc}
				sum.MeasuredDistanceKm += dist
				sum.MeasuredVolumeMl += acc
			}
		}
		anchor, acc = f, 0
	}
	return segments, sum
}

// datedWithin reports whether any of dates lies in [from, to]. The bounds are
// inclusive: a fill-up without an odometer on the same day as either end
// can't be placed, so the segment is not measured.
func datedWithin(dates []string, from, to string) bool {
	for _, d := range dates {
		if d >= from && d <= to {
			return true
		}
	}
	return false
}
