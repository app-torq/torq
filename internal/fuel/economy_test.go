package fuel

import (
	"database/sql"
	"maps"
	"testing"

	"github.com/app-torq/torq/internal/store"
)

// fill builds a fill-up; km < 0 means no odometer.
func fill(id int64, date string, km, ml int64, full bool) store.FuelFillUp {
	f := store.FuelFillUp{ID: id, FillDate: date, VolumeMl: ml, FullTank: boolInt(full)}
	if km >= 0 {
		f.OdometerKm = sql.NullInt64{Int64: km, Valid: true}
	}
	return f
}

func missed(f store.FuelFillUp) store.FuelFillUp {
	f.MissedPrevious = 1
	return f
}

func cost(f store.FuelFillUp, cents int64) store.FuelFillUp {
	f.TotalCostCents = sql.NullInt64{Int64: cents, Valid: true}
	return f
}

func TestEconomy(t *testing.T) {
	tests := []struct {
		name  string
		fills []store.FuelFillUp
		want  map[int64]Segment
	}{
		{
			name:  "full to full",
			fills: []store.FuelFillUp{fill(1, "2026-10-01", 10000, 40000, true), fill(2, "2026-10-10", 10500, 35000, true)},
			want:  map[int64]Segment{2: {DistanceKm: 500, VolumeMl: 35000}},
		},
		{
			name: "full, partial, full",
			fills: []store.FuelFillUp{
				fill(1, "2026-10-01", 10000, 40000, true),
				fill(2, "2026-10-05", 10200, 20000, false),
				fill(3, "2026-10-10", 10500, 15000, true),
			},
			want: map[int64]Segment{3: {DistanceKm: 500, VolumeMl: 35000}},
		},
		{
			name:  "first full has nothing before it",
			fills: []store.FuelFillUp{fill(1, "2026-10-01", 10000, 40000, true)},
			want:  map[int64]Segment{},
		},
		{
			name:  "partial before the first full counts toward nothing",
			fills: []store.FuelFillUp{fill(1, "2026-10-01", 9800, 10000, false), fill(2, "2026-10-02", 10000, 40000, true)},
			want:  map[int64]Segment{},
		},
		{
			name: "missed fill-up starts a new segment",
			fills: []store.FuelFillUp{
				fill(1, "2026-10-01", 10000, 40000, true),
				missed(fill(2, "2026-10-10", 10900, 45000, true)),
				fill(3, "2026-10-20", 11400, 30000, true),
			},
			want: map[int64]Segment{3: {DistanceKm: 500, VolumeMl: 30000}},
		},
		{
			name: "missed on a partial breaks the segment it is in",
			fills: []store.FuelFillUp{
				fill(1, "2026-10-01", 10000, 40000, true),
				missed(fill(2, "2026-10-05", 10400, 20000, false)),
				fill(3, "2026-10-10", 10600, 15000, true),
				fill(4, "2026-10-20", 11100, 30000, true),
			},
			want: map[int64]Segment{4: {DistanceKm: 500, VolumeMl: 30000}},
		},
		{
			name: "entered out of order",
			fills: []store.FuelFillUp{
				fill(3, "2026-10-10", 10500, 15000, true),
				fill(1, "2026-10-01", 10000, 40000, true),
				fill(2, "2026-10-05", 10200, 20000, false),
			},
			want: map[int64]Segment{3: {DistanceKm: 500, VolumeMl: 35000}},
		},
		{
			name:  "equal odometer",
			fills: []store.FuelFillUp{fill(1, "2026-10-01", 10000, 40000, true), fill(2, "2026-10-02", 10000, 5000, true)},
			want:  map[int64]Segment{},
		},
		{
			name:  "later date with a lower odometer",
			fills: []store.FuelFillUp{fill(1, "2026-10-01", 10500, 40000, true), fill(2, "2026-10-10", 10000, 35000, true)},
			want:  map[int64]Segment{},
		},
		{
			name: "fill-up without odometer inside a segment",
			fills: []store.FuelFillUp{
				fill(1, "2026-10-01", 10000, 40000, true),
				fill(2, "2026-10-05", -1, 20000, false),
				fill(3, "2026-10-10", 10500, 15000, true),
				fill(4, "2026-10-20", 11000, 30000, true),
			},
			want: map[int64]Segment{4: {DistanceKm: 500, VolumeMl: 30000}},
		},
		{
			name: "fill-up without odometer outside every segment",
			fills: []store.FuelFillUp{
				fill(1, "2026-09-01", -1, 20000, true),
				fill(2, "2026-10-01", 10000, 40000, true),
				fill(3, "2026-10-10", 10500, 35000, true),
			},
			want: map[int64]Segment{3: {DistanceKm: 500, VolumeMl: 35000}},
		},
		{
			name: "several segments",
			fills: []store.FuelFillUp{
				fill(1, "2026-10-01", 10000, 40000, true),
				fill(2, "2026-10-10", 10500, 35000, true),
				fill(3, "2026-10-20", 11100, 42000, true),
			},
			want: map[int64]Segment{2: {DistanceKm: 500, VolumeMl: 35000}, 3: {DistanceKm: 600, VolumeMl: 42000}},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, sum := Economy(tc.fills)
			if !maps.Equal(got, tc.want) {
				t.Fatalf("segments = %v, want %v", got, tc.want)
			}
			var dist, vol int64
			for _, s := range tc.want {
				dist += s.DistanceKm
				vol += s.VolumeMl
			}
			if sum.MeasuredDistanceKm != dist || sum.MeasuredVolumeMl != vol {
				t.Fatalf("measured = %d km / %d mL, want %d / %d", sum.MeasuredDistanceKm, sum.MeasuredVolumeMl, dist, vol)
			}
		})
	}
}

func TestEconomySummary(t *testing.T) {
	_, sum := Economy([]store.FuelFillUp{
		cost(fill(1, "2026-10-01", 10000, 40000, true), 7200),
		fill(2, "2026-10-05", 10200, 20000, false),
		cost(fill(3, "2026-10-10", 10500, 15000, true), 2700),
		cost(fill(4, "2026-10-12", -1, 5000, false), 900),
	})
	// The fill-up without odometer on 2026-10-12 lies after the last full
	// one, so the 1→3 segment is still measured.
	want := Summary{Count: 4, TotalVolumeMl: 80000, TotalCostCents: 10800, MeasuredDistanceKm: 500, MeasuredVolumeMl: 35000}
	if sum != want {
		t.Fatalf("summary = %+v, want %+v", sum, want)
	}

	if _, empty := Economy(nil); empty != (Summary{}) {
		t.Fatalf("empty summary = %+v", empty)
	}
}
