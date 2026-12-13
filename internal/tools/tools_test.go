package tools

import (
	"context"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/app-torq/torq/internal/apperr"
	"github.com/app-torq/torq/internal/testutil"
)

func setup(t *testing.T) (*Service, context.Context) {
	t.Helper()
	return &Service{DB: testutil.NewDB(t), Clock: testutil.FixedClock(t, "2026-12-13")}, context.Background()
}

func i64(v int64) *int64     { return &v }
func f64(v float64) *float64 { return &v }
func str(v string) *string   { return &v }

func fields(t *testing.T, err error) map[string]string {
	t.Helper()
	e, ok := apperr.As(err)
	if !ok || e.Code != "validation.failed" {
		t.Fatalf("want validation.failed, got %v", err)
	}
	return e.Fields
}

func must[T any](t *testing.T) func(T, error) T {
	return func(v T, err error) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
}

// fixture creates a location with a 4×3 toolbox holding a 2×1 drawer at
// (0,0).
func fixture(t *testing.T, s *Service, ctx context.Context) (Location, Unit, Compartment) {
	t.Helper()
	loc := must[Location](t)(s.CreateLocation(ctx, LocationInput{Name: " Garage ", Notes: "back wall"}))
	unit := must[Unit](t)(s.CreateUnit(ctx, UnitInput{LocationID: loc.ID, Kind: "toolbox", Name: "Red box", Columns: 4, Rows: 3}))
	comp := must[Compartment](t)(s.CreateCompartment(ctx, CompartmentInput{UnitID: unit.ID, Kind: "drawer", Name: "Top drawer", ColSpan: 2, RowSpan: 1}))
	return loc, unit, comp
}

func TestLocationsCreateUpdateReorder(t *testing.T) {
	s, ctx := setup(t)
	a := must[Location](t)(s.CreateLocation(ctx, LocationInput{Name: " Garage "}))
	b := must[Location](t)(s.CreateLocation(ctx, LocationInput{Name: "Basement"}))
	if a.Name != "Garage" || a.Position != 1 || b.Position != 2 {
		t.Fatalf("created %+v %+v", a, b)
	}
	if f := fields(t, mustErr(s.CreateLocation(ctx, LocationInput{Name: " ", Notes: strings.Repeat("x", 2001)}))); f["name"] != "validation.required" || f["notes"] != "validation.length" {
		t.Fatalf("fields %v", f)
	}
	u := must[Location](t)(s.UpdateLocation(ctx, a.ID, LocationPatch{Notes: str("shelf")}))
	if u.Name != "Garage" || u.Notes != "shelf" {
		t.Fatalf("updated %+v", u)
	}
	if _, err := s.UpdateLocation(ctx, 999, LocationPatch{}); !isNotFound(err) {
		t.Fatalf("update unknown: %v", err)
	}

	for _, ids := range [][]int64{{a.ID}, {a.ID, a.ID}, {a.ID, b.ID, 99}, {a.ID, 99}} {
		if f := fields(t, s.ReorderLocations(ctx, ids)); f["ids"] == "" {
			t.Fatalf("reorder %v: %v", ids, f)
		}
	}
	if err := s.ReorderLocations(ctx, []int64{b.ID, a.ID}); err != nil {
		t.Fatal(err)
	}
	st := must[Storage](t)(s.Storage(ctx))
	if len(st.Locations) != 2 || st.Locations[0].ID != b.ID || st.Locations[1].ID != a.ID {
		t.Fatalf("order %+v", st.Locations)
	}
	c := must[Location](t)(s.CreateLocation(ctx, LocationInput{Name: "Shed"}))
	if c.Position != 3 {
		t.Fatalf("new location position %d", c.Position)
	}
}

func mustErr[T any](_ T, err error) error { return err }

func TestUnitsMoveAndReorder(t *testing.T) {
	s, ctx := setup(t)
	loc, unit, _ := fixture(t, s, ctx)
	other := must[Location](t)(s.CreateLocation(ctx, LocationInput{Name: "Shed"}))
	second := must[Unit](t)(s.CreateUnit(ctx, UnitInput{LocationID: loc.ID, Kind: "cabinet", Name: "Cabinet", Columns: 1, Rows: 5}))
	if unit.Position != 1 || second.Position != 2 {
		t.Fatalf("positions %d %d", unit.Position, second.Position)
	}

	f := fields(t, mustErr(s.CreateUnit(ctx, UnitInput{LocationID: 999, Kind: "box", Name: "x", Columns: 0, Rows: 51})))
	want := map[string]string{"kind": "validation.invalid_choice", "columns": "validation.range", "rows": "validation.range"}
	if !reflect.DeepEqual(f, want) {
		t.Fatalf("fields %v", f)
	}
	if f := fields(t, mustErr(s.CreateUnit(ctx, UnitInput{LocationID: 999, Kind: "box", Name: "x", Columns: 1, Rows: 1}))); f["kind"] == "" {
		t.Fatalf("fields %v", f)
	}
	if f := fields(t, mustErr(s.CreateUnit(ctx, UnitInput{LocationID: 999, Kind: "wall", Name: "x", Columns: 1, Rows: 1}))); f["location_id"] != "validation.invalid_choice" {
		t.Fatalf("fields %v", f)
	}

	if f := fields(t, s.ReorderUnits(ctx, loc.ID, []int64{unit.ID})); f["ids"] == "" {
		t.Fatalf("reorder %v", f)
	}
	if err := s.ReorderUnits(ctx, 999, nil); !isNotFound(err) {
		t.Fatalf("reorder unknown location: %v", err)
	}
	if err := s.ReorderUnits(ctx, loc.ID, []int64{second.ID, unit.ID}); err != nil {
		t.Fatal(err)
	}
	units := must[[]Unit](t)(s.LocationUnits(ctx, loc.ID))
	if len(units) != 2 || units[0].ID != second.ID || units[1].ID != unit.ID || units[1].CompartmentCount != 1 {
		t.Fatalf("units %+v", units)
	}

	must[Unit](t)(s.CreateUnit(ctx, UnitInput{LocationID: other.ID, Kind: "shelving", Name: "Rack", Columns: 2, Rows: 2}))
	moved := must[Unit](t)(s.UpdateUnit(ctx, second.ID, UnitPatch{LocationID: &other.ID, Name: str("Moved")}))
	if moved.LocationID != other.ID || moved.Position != 2 || moved.Name != "Moved" || moved.Columns != 1 {
		t.Fatalf("moved %+v", moved)
	}
	if f := fields(t, mustErr(s.UpdateUnit(ctx, second.ID, UnitPatch{LocationID: i64(999)}))); f["location_id"] != "validation.invalid_choice" {
		t.Fatalf("fields %v", f)
	}
}

func TestUnitShrinkRefusedWhenCompartmentsDontFit(t *testing.T) {
	s, ctx := setup(t)
	_, unit, _ := fixture(t, s, ctx)
	must[Compartment](t)(s.CreateCompartment(ctx, CompartmentInput{UnitID: unit.ID, Kind: "bin", Name: "Bottom bin", Col: 3, Row: 2, ColSpan: 1, RowSpan: 1}))

	_, err := s.UpdateUnit(ctx, unit.ID, UnitPatch{Columns: i64(1), Rows: i64(2)})
	e, ok := apperr.As(err)
	if !ok || e.Code != CodeLayoutTooSmall || e.Status != 409 {
		t.Fatalf("shrink: %v", err)
	}
	if got := e.Params["compartments"]; !reflect.DeepEqual(got, []string{"Top drawer", "Bottom bin"}) {
		t.Fatalf("compartments %v", got)
	}
	// Shrinking to exactly what's used is fine, so is growing.
	if _, err := s.UpdateUnit(ctx, unit.ID, UnitPatch{Rows: i64(3), Columns: i64(4)}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpdateUnit(ctx, unit.ID, UnitPatch{Columns: i64(10)}); err != nil {
		t.Fatal(err)
	}
}

func TestCompartmentGrid(t *testing.T) {
	s, ctx := setup(t)
	loc, unit, top := fixture(t, s, ctx)
	in := func(col, row, cs, rs int64) CompartmentInput {
		return CompartmentInput{UnitID: unit.ID, Kind: "drawer", Name: "D", Col: col, Row: row, ColSpan: cs, RowSpan: rs}
	}
	for _, c := range []struct {
		in    CompartmentInput
		field string
		code  string
	}{
		{in(-1, 0, 1, 1), "col", CodeOutOfBounds},
		{in(0, -1, 1, 1), "row", CodeOutOfBounds},
		{in(0, 1, 0, 1), "col", CodeOutOfBounds},
		{in(0, 1, 1, 0), "row", CodeOutOfBounds},
		{in(3, 1, 2, 1), "col", CodeOutOfBounds},
		{in(0, 2, 1, 2), "row", CodeOutOfBounds},
		{in(4, 1, 1, 1), "col", CodeOutOfBounds},
		{in(1, 0, 1, 1), "col", CodeCellsTaken},
		{in(1, 0, 2, 2), "col", CodeCellsTaken},
		{CompartmentInput{UnitID: 999, Kind: "drawer", Name: "D", ColSpan: 1, RowSpan: 1}, "unit_id", "validation.invalid_choice"},
		{CompartmentInput{UnitID: unit.ID, Kind: "box", Name: "D", Row: 1, ColSpan: 1, RowSpan: 1}, "kind", "validation.invalid_choice"},
	} {
		f := fields(t, mustErr(s.CreateCompartment(ctx, c.in)))
		if f[c.field] != c.code {
			t.Errorf("%+v: fields %v, want %s=%s", c.in, f, c.field, c.code)
		}
	}
	// Next to the drawer and below it is free.
	right := must[Compartment](t)(s.CreateCompartment(ctx, in(2, 0, 2, 1)))
	must[Compartment](t)(s.CreateCompartment(ctx, in(0, 1, 4, 2)))

	// A compartment doesn't overlap itself, but may not grow into another.
	if _, err := s.UpdateCompartment(ctx, top.ID, CompartmentPatch{Name: str("Top")}); err != nil {
		t.Fatal(err)
	}
	if f := fields(t, mustErr(s.UpdateCompartment(ctx, top.ID, CompartmentPatch{ColSpan: i64(3)}))); f["col"] != CodeCellsTaken {
		t.Fatalf("fields %v", f)
	}

	// Moving to another unit checks the target's grid and takes the tools.
	other := must[Unit](t)(s.CreateUnit(ctx, UnitInput{LocationID: loc.ID, Kind: "wall", Name: "Pegboard", Columns: 1, Rows: 1}))
	tool := must[Tool](t)(s.Create(ctx, Input{Name: "Ratchet", CompartmentID: &right.ID}, 0))
	if f := fields(t, mustErr(s.UpdateCompartment(ctx, right.ID, CompartmentPatch{UnitID: &other.ID}))); f["col"] != CodeOutOfBounds {
		t.Fatalf("fields %v", f)
	}
	moved := must[Compartment](t)(s.UpdateCompartment(ctx, right.ID, CompartmentPatch{UnitID: &other.ID, Col: i64(0), ColSpan: i64(1)}))
	if moved.UnitID != other.ID || moved.ToolCount != 1 {
		t.Fatalf("moved %+v", moved)
	}
	got := must[Tool](t)(s.Get(ctx, tool.ID))
	if got.Place.Unit == nil || got.Place.Unit.ID != other.ID || got.Place.Unit.Kind != "wall" {
		t.Fatalf("place after move %+v", got.Place)
	}
}

func TestToolPlacesAndDeletesKeepToolsUnstored(t *testing.T) {
	s, ctx := setup(t)
	loc, unit, comp := fixture(t, s, ctx)
	inComp := must[Tool](t)(s.Create(ctx, Input{Name: "10 mm socket", CompartmentID: &comp.ID, SizeMm: f64(10), Standard: "metric"}, 0))
	onUnit := must[Tool](t)(s.Create(ctx, Input{Name: "Breaker bar", UnitID: &unit.ID}, 0))
	loose := must[Tool](t)(s.Create(ctx, Input{Name: "Torque wrench"}, 0))

	p := inComp.Place
	if p.Location == nil || p.Location.ID != loc.ID || p.Location.Name != "Garage" || p.Unit == nil || p.Unit.ID != unit.ID ||
		p.Unit.Kind != "toolbox" || p.Compartment == nil || p.Compartment.ID != comp.ID || p.Compartment.Kind != "drawer" || p.Compartment.Name != "Top drawer" {
		t.Fatalf("place in compartment %+v", p)
	}
	p = onUnit.Place
	if p.Location == nil || p.Unit == nil || p.Unit.Name != "Red box" || p.Compartment != nil {
		t.Fatalf("place on unit %+v", p)
	}
	if p := loose.Place; p.Location != nil || p.Unit != nil || p.Compartment != nil {
		t.Fatalf("loose place %+v", p)
	}

	st := must[Storage](t)(s.Storage(ctx))
	l := st.Locations[0]
	if st.UnstoredCount != 1 || l.ToolCount != 2 || l.UnitCount != 1 || l.Units[0].ToolCount != 2 ||
		l.Units[0].CompartmentCount != 1 || l.Units[0].Compartments[0].ToolCount != 1 {
		t.Fatalf("storage %+v", st)
	}
	if ts := must[[]Tool](t)(s.ToolsInUnit(ctx, unit.ID)); len(ts) != 1 || ts[0].ID != onUnit.ID {
		t.Fatalf("tools on unit %+v", ts)
	}
	if ts := must[[]Tool](t)(s.ToolsInCompartment(ctx, comp.ID)); len(ts) != 1 || ts[0].ID != inComp.ID {
		t.Fatalf("tools in compartment %+v", ts)
	}

	if err := s.DeleteCompartment(ctx, comp.ID); err != nil {
		t.Fatal(err)
	}
	if got := must[Tool](t)(s.Get(ctx, inComp.ID)); got.CompartmentID.Valid || got.Place.Unit != nil {
		t.Fatalf("after compartment delete %+v", got)
	}
	if err := s.DeleteLocation(ctx, loc.ID); err != nil {
		t.Fatal(err)
	}
	if got := must[Tool](t)(s.Get(ctx, onUnit.ID)); got.UnitID.Valid || got.Place.Location != nil {
		t.Fatalf("after location delete %+v", got)
	}
	if _, err := s.GetUnit(ctx, unit.ID); !isNotFound(err) {
		t.Fatalf("unit survived its location: %v", err)
	}
	st = must[Storage](t)(s.Storage(ctx))
	if st.UnstoredCount != 3 || len(st.Locations) != 0 {
		t.Fatalf("storage after deletes %+v", st)
	}
	if ts := must[[]Tool](t)(s.Search(ctx, Filter{UnstoredOnly: true})); len(ts) != 3 {
		t.Fatalf("unstored %d", len(ts))
	}
	if err := s.DeleteUnit(ctx, unit.ID); !isNotFound(err) {
		t.Fatalf("delete deleted unit: %v", err)
	}
}

func TestToolValidationAndStatus(t *testing.T) {
	s, ctx := setup(t)
	_, unit, comp := fixture(t, s, ctx)

	f := fields(t, mustErr(s.Create(ctx, Input{
		Name: "", Category: strings.Repeat("c", 101), PowerSource: "steam", SizeMm: f64(0), Standard: "imperial",
		Brand: strings.Repeat("b", 201), VoltageV: f64(1001), UnitID: &unit.ID, CompartmentID: &comp.ID, Status: "stolen",
	}, 0)))
	want := map[string]string{
		"name": "validation.required", "category": "validation.length", "power_source": "validation.invalid_choice",
		"size_mm": "validation.positive", "standard": "validation.invalid_choice", "brand": "validation.length",
		"voltage_v": "validation.range", "compartment_id": "validation.invalid_choice", "status": "validation.invalid_choice",
	}
	if !reflect.DeepEqual(f, want) {
		t.Fatalf("fields %v", f)
	}
	f = fields(t, mustErr(s.Create(ctx, Input{Name: "x", SizeMm: f64(100001), UnitID: i64(999)}, 0)))
	if f["size_mm"] != "validation.range" || f["unit_id"] != "validation.invalid_choice" {
		t.Fatalf("fields %v", f)
	}
	f = fields(t, mustErr(s.Create(ctx, Input{Name: "x", CompartmentID: i64(999), Status: StatusLent, StatusDate: str("2026-13-01")}, 0)))
	if f["compartment_id"] != "validation.invalid_choice" || f["status_person"] != "validation.required" || f["status_date"] != "validation.date" {
		t.Fatalf("fields %v", f)
	}

	tool := must[Tool](t)(s.Create(ctx, Input{Name: " Puller ", StatusPerson: "ignored", StatusDate: str("2026-12-01")}, 0))
	if tool.Name != "Puller" || tool.Status != StatusAvailable || tool.StatusPerson != "" || tool.StatusDate.Valid {
		t.Fatalf("created %+v", tool.Tool)
	}
	lent := must[Tool](t)(s.Replace(ctx, tool.ID, Input{Name: "Puller", Status: StatusLent, StatusPerson: " Anna ", StatusDate: str("2026-12-01")}))
	if lent.StatusPerson != "Anna" || lent.StatusDate.String != "2026-12-01" {
		t.Fatalf("lent %+v", lent.Tool)
	}
	missing := must[Tool](t)(s.Replace(ctx, tool.ID, Input{Name: "Puller", Status: StatusMissing, StatusPerson: "Anna", StatusDate: str("2026-12-01")}))
	if missing.StatusPerson != "" || missing.StatusDate.Valid {
		t.Fatalf("missing %+v", missing.Tool)
	}
	borrowed := must[Tool](t)(s.Replace(ctx, tool.ID, Input{Name: "Puller", Status: StatusBorrowed, StatusPerson: "Ben", StatusDate: str("")}))
	if borrowed.StatusPerson != "Ben" || borrowed.StatusDate.Valid {
		t.Fatalf("borrowed %+v", borrowed.Tool)
	}
	if _, err := s.Replace(ctx, 999, Input{Name: "x"}); !isNotFound(err) {
		t.Fatalf("replace unknown: %v", err)
	}
	if err := s.Delete(ctx, tool.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get(ctx, tool.ID); !isNotFound(err) {
		t.Fatalf("get deleted: %v", err)
	}
}

func TestSearchAndCategories(t *testing.T) {
	s, ctx := setup(t)
	for _, in := range []Input{
		{Name: "Socket 10", Category: "Sockets", SizeMm: f64(10), Standard: "metric"},
		{Name: "socket 3/8", Category: "sockets", SizeMm: f64(9.525), Standard: "sae"},
		{Name: "Impact driver", Category: "Power tools", Brand: "Makita", PowerSource: "battery", VoltageV: f64(18)},
		{Name: "Feeler gauge", Material: "Stainless", Notes: "in the glovebox", Status: StatusLent, StatusPerson: "Anna"},
		{Name: "Pliers"},
	} {
		must[Tool](t)(s.Create(ctx, in, 0))
	}
	names := func(f Filter) []string {
		t.Helper()
		var out []string
		for _, tl := range must[[]Tool](t)(s.Search(ctx, f)) {
			out = append(out, tl.Name)
		}
		return out
	}
	for _, c := range []struct {
		f    Filter
		want []string
	}{
		{Filter{}, []string{"Feeler gauge", "Impact driver", "Pliers", "Socket 10", "socket 3/8"}},
		{Filter{Q: "SOCKET"}, []string{"Socket 10", "socket 3/8"}},
		{Filter{Q: "makita"}, []string{"Impact driver"}},
		{Filter{Q: "stainless"}, []string{"Feeler gauge"}},
		{Filter{Q: "glovebox"}, []string{"Feeler gauge"}},
		{Filter{Q: "power"}, []string{"Impact driver"}},
		{Filter{Q: "10mm"}, []string{"Socket 10"}},
		{Filter{Q: "3/8\""}, []string{"socket 3/8"}},
		{Filter{Q: "0.375 in"}, []string{"socket 3/8"}},
		{Filter{Q: "1 cm"}, []string{"Socket 10"}},
		{Filter{Q: "10"}, []string{"Socket 10"}},
		{Filter{Status: StatusLent}, []string{"Feeler gauge"}},
		{Filter{Q: "socket", Status: StatusLent}, nil},
	} {
		if got := names(c.f); !slices.Equal(got, c.want) {
			t.Errorf("%+v: %v, want %v", c.f, got, c.want)
		}
	}
	if _, err := s.Search(ctx, Filter{Status: "gone"}); fields(t, err)["status"] != "validation.invalid_choice" {
		t.Fatalf("bad status: %v", err)
	}
	cats := must[[]string](t)(s.Categories(ctx))
	if !slices.Equal(cats, []string{"Power tools", "Sockets", "sockets"}) {
		t.Fatalf("categories %v", cats)
	}
}

func TestRepairTools(t *testing.T) {
	s, ctx := setup(t)
	for _, stmt := range []string{
		`INSERT INTO vehicles (id, make, model, current_odometer_km, created_at, updated_at) VALUES (1, 'VW', 'Golf', 1000, 'x', 'x'), (2, 'BMW', 'E30', 1000, 'x', 'x')`,
		`INSERT INTO repair_logs (id, vehicle_id, title, created_at, updated_at) VALUES (7, 1, 'Clutch', 'x', 'a'), (8, 2, 'Brakes', 'x', 'b')`,
	} {
		if _, err := s.DB.Writer.ExecContext(ctx, stmt); err != nil {
			t.Fatal(err)
		}
	}
	a := must[Tool](t)(s.Create(ctx, Input{Name: "Clutch alignment tool"}, 0))
	b := must[Tool](t)(s.Create(ctx, Input{Name: "Flywheel lock"}, 0))

	got := must[[]Tool](t)(s.ReplaceRepairTools(ctx, 7, []int64{b.ID, a.ID, b.ID}))
	if len(got) != 2 || got[0].ID != b.ID || got[1].ID != a.ID {
		t.Fatalf("replaced %+v", got)
	}
	if f := fields(t, mustErr(s.ReplaceRepairTools(ctx, 7, []int64{a.ID, 999}))); f["tool_ids"] != "validation.invalid_choice" {
		t.Fatalf("fields %v", f)
	}
	if got := must[[]Tool](t)(s.RepairTools(ctx, 7)); len(got) != 2 {
		t.Fatalf("unknown id changed the list: %+v", got)
	}
	if _, err := s.ReplaceRepairTools(ctx, 999, nil); !isNotFound(err) {
		t.Fatalf("unknown repair: %v", err)
	}
	must[[]Tool](t)(s.ReplaceRepairTools(ctx, 8, []int64{a.ID}))

	repairs := must[[]RepairRef](t)(s.ToolRepairs(ctx, a.ID, nil))
	if len(repairs) != 2 || repairs[0].ID != 8 || repairs[0].Title != "Brakes" || repairs[0].VehicleID != 2 || repairs[1].ID != 7 {
		t.Fatalf("tool repairs %+v", repairs)
	}
	if repairs := must[[]RepairRef](t)(s.ToolRepairs(ctx, a.ID, []int64{1})); len(repairs) != 1 || repairs[0].ID != 7 {
		t.Fatalf("visible repairs %+v", repairs)
	}
	if repairs := must[[]RepairRef](t)(s.ToolRepairs(ctx, a.ID, []int64{})); len(repairs) != 0 {
		t.Fatalf("no visible vehicles %+v", repairs)
	}

	if err := s.Delete(ctx, b.ID); err != nil {
		t.Fatal(err)
	}
	if got := must[[]Tool](t)(s.RepairTools(ctx, 7)); len(got) != 1 || got[0].ID != a.ID {
		t.Fatalf("after tool delete %+v", got)
	}
	if _, err := s.DB.Writer.ExecContext(ctx, `DELETE FROM repair_logs WHERE id = 7`); err != nil {
		t.Fatal(err)
	}
	if repairs := must[[]RepairRef](t)(s.ToolRepairs(ctx, a.ID, nil)); len(repairs) != 1 {
		t.Fatalf("after repair delete %+v", repairs)
	}
	must[[]Tool](t)(s.ReplaceRepairTools(ctx, 8, nil))
	if got := must[[]Tool](t)(s.RepairTools(ctx, 8)); len(got) != 0 {
		t.Fatalf("cleared %+v", got)
	}
}
