package httpapi

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"
)

type toolLocationResp struct {
	Location toolLocationJSON `json:"location"`
}

type toolUnitResp struct {
	Unit toolUnitJSON `json:"unit"`
}

type toolCompartmentResp struct {
	Compartment toolCompartmentJSON `json:"compartment"`
}

type toolResp struct {
	Tool toolJSON `json:"tool"`
}

type toolListResp struct {
	Tools []toolJSON `json:"tools"`
}

type toolStorageResp struct {
	Locations []struct {
		toolLocationJSON
		Units []struct {
			toolUnitJSON
			Compartments []toolCompartmentJSON `json:"compartments"`
		} `json:"units"`
	} `json:"locations"`
	UnstoredCount int64 `json:"unstored_count"`
}

type toolDetailResp struct {
	Tool    toolJSON         `json:"tool"`
	Repairs []toolRepairJSON `json:"repairs"`
}

func newToolLocation(t *testing.T, c *client, name string) toolLocationJSON {
	t.Helper()
	var out toolLocationResp
	c.call(http.MethodPost, "/tool-locations", map[string]any{"name": name}, http.StatusCreated, &out)
	return out.Location
}

func newToolUnit(t *testing.T, c *client, locationID int64, name string, cols, rows int) toolUnitJSON {
	t.Helper()
	var out toolUnitResp
	c.call(http.MethodPost, "/tool-units", map[string]any{
		"location_id": locationID, "kind": "toolbox", "name": name, "columns": cols, "rows": rows,
	}, http.StatusCreated, &out)
	return out.Unit
}

func newToolCompartment(t *testing.T, c *client, unitID int64, name string, col, row, colSpan, rowSpan int) toolCompartmentJSON {
	t.Helper()
	var out toolCompartmentResp
	c.call(http.MethodPost, "/tool-compartments", map[string]any{
		"unit_id": unitID, "kind": "drawer", "name": name, "col": col, "row": row, "col_span": colSpan, "row_span": rowSpan,
	}, http.StatusCreated, &out)
	return out.Compartment
}

func newTool(t *testing.T, c *client, body map[string]any) toolJSON {
	t.Helper()
	var out toolResp
	c.call(http.MethodPost, "/tools", body, http.StatusCreated, &out)
	return out.Tool
}

func toolNames(ts []toolJSON) []string {
	out := []string{}
	for _, t := range ts {
		out = append(out, t.Name)
	}
	return out
}

// fieldError performs a request expecting 422 validation.failed and returns
// the code of field.
func fieldError(t *testing.T, c *client, method, path string, body any, field string) string {
	t.Helper()
	var out validationResp
	c.call(method, path, body, http.StatusUnprocessableEntity, &out)
	if out.Error.Code != "validation.failed" {
		t.Fatalf("%s %s: code %q", method, path, out.Error.Code)
	}
	return out.Error.Fields[field]
}

func TestToolStorageCRUD(t *testing.T) {
	e := newEnv(t)
	adm := e.admin()

	var st toolStorageResp
	adm.call(http.MethodGet, "/tool-storage", nil, http.StatusOK, &st)
	if len(st.Locations) != 0 || st.UnstoredCount != 0 {
		t.Fatalf("empty storage %+v", st)
	}

	garage := newToolLocation(t, adm, "  Garage ")
	shed := newToolLocation(t, adm, "Shed")
	if garage.Name != "Garage" || garage.Position != 1 || shed.Position != 2 || garage.UnitCount != 0 || garage.ToolCount != 0 {
		t.Fatalf("locations %+v %+v", garage, shed)
	}
	if code := fieldError(t, adm, http.MethodPost, "/tool-locations", map[string]any{"name": " "}, "name"); code != "validation.required" {
		t.Errorf("empty name: %q", code)
	}
	var loc toolLocationResp
	adm.call(http.MethodPatch, "/tool-locations/"+itoa(garage.ID), map[string]any{"notes": "Left wall"}, http.StatusOK, &loc)
	if loc.Location.Name != "Garage" || loc.Location.Notes != "Left wall" {
		t.Errorf("patched location %+v", loc.Location)
	}

	box := newToolUnit(t, adm, garage.ID, "Toolbox", 2, 3)
	cabinet := newToolUnit(t, adm, garage.ID, "Cabinet", 1, 1)
	if box.Position != 1 || cabinet.Position != 2 || box.LocationID != garage.ID || box.Columns != 2 || box.Rows != 3 {
		t.Fatalf("units %+v %+v", box, cabinet)
	}
	if code := fieldError(t, adm, http.MethodPost, "/tool-units", map[string]any{
		"location_id": garage.ID, "kind": "toolbox", "name": "Huge", "columns": 51, "rows": 1,
	}, "columns"); code != "validation.range" {
		t.Errorf("too many columns: %q", code)
	}
	if code := fieldError(t, adm, http.MethodPost, "/tool-units", map[string]any{
		"location_id": 999, "kind": "toolbox", "name": "Lost", "columns": 1, "rows": 1,
	}, "location_id"); code != "validation.invalid_choice" {
		t.Errorf("unknown location: %q", code)
	}
	if code := fieldError(t, adm, http.MethodPost, "/tool-units", map[string]any{
		"location_id": garage.ID, "kind": "crate", "name": "Crate", "columns": 1, "rows": 1,
	}, "kind"); code != "validation.invalid_choice" {
		t.Errorf("unknown kind: %q", code)
	}

	top := newToolCompartment(t, adm, box.ID, "Top drawer", 0, 0, 2, 1)
	mid := newToolCompartment(t, adm, box.ID, "Middle left", 0, 1, 1, 1)
	// Spans default to 1.
	var c toolCompartmentResp
	adm.call(http.MethodPost, "/tool-compartments", map[string]any{"unit_id": box.ID, "kind": "bin", "name": "Middle right", "col": 1, "row": 1}, http.StatusCreated, &c)
	if c.Compartment.ColSpan != 1 || c.Compartment.RowSpan != 1 || c.Compartment.UnitID != box.ID {
		t.Fatalf("default spans %+v", c.Compartment)
	}
	right := c.Compartment
	// Overlapping and out-of-bounds compartments are refused.
	if code := fieldError(t, adm, http.MethodPost, "/tool-compartments", map[string]any{
		"unit_id": box.ID, "kind": "drawer", "name": "Overlap", "col": 1, "row": 0,
	}, "col"); code != "tools.cells_taken" {
		t.Errorf("overlap: %q", code)
	}
	if code := fieldError(t, adm, http.MethodPost, "/tool-compartments", map[string]any{
		"unit_id": box.ID, "kind": "drawer", "name": "Outside", "col": 0, "row": 2, "row_span": 2,
	}, "row"); code != "validation.out_of_bounds" {
		t.Errorf("out of bounds: %q", code)
	}
	if code := fieldError(t, adm, http.MethodPatch, "/tool-compartments/"+itoa(mid.ID), map[string]any{"col": 1}, "col"); code != "tools.cells_taken" {
		t.Errorf("move onto another: %q", code)
	}

	// Tools: one in a compartment, one on the unit, one without a place.
	socket := newTool(t, adm, map[string]any{"name": "Socket", "compartment_id": top.ID, "size_mm": 9.525, "standard": "sae"})
	newTool(t, adm, map[string]any{"name": "Torque wrench", "unit_id": box.ID})
	newTool(t, adm, map[string]any{"name": "Loose hammer"})
	if p := socket.Place; p.Location == nil || p.Location.ID != garage.ID || p.Unit == nil || p.Unit.ID != box.ID || p.Unit.Kind != "toolbox" ||
		p.Compartment == nil || p.Compartment.ID != top.ID || p.Compartment.Kind != "drawer" {
		t.Fatalf("socket place %+v", p)
	}

	adm.call(http.MethodGet, "/tool-storage", nil, http.StatusOK, &st)
	if len(st.Locations) != 2 || st.UnstoredCount != 1 {
		t.Fatalf("storage %+v", st)
	}
	g := st.Locations[0]
	if g.ID != garage.ID || g.UnitCount != 2 || g.ToolCount != 2 || len(g.Units) != 2 || st.Locations[1].ID != shed.ID ||
		len(st.Locations[1].Units) != 0 {
		t.Fatalf("garage %+v", g)
	}
	if u := g.Units[0]; u.ID != box.ID || u.CompartmentCount != 3 || u.ToolCount != 2 || len(u.Compartments) != 3 {
		t.Fatalf("toolbox %+v", u)
	}
	if comps := g.Units[0].Compartments; comps[0].ID != top.ID || comps[0].ToolCount != 1 || comps[1].ID != mid.ID || comps[1].ToolCount != 0 {
		t.Errorf("compartments %+v", comps)
	}

	var locDetail struct {
		Location toolLocationJSON `json:"location"`
		Units    []toolUnitJSON   `json:"units"`
	}
	adm.call(http.MethodGet, "/tool-locations/"+itoa(garage.ID), nil, http.StatusOK, &locDetail)
	if locDetail.Location.ToolCount != 2 || len(locDetail.Units) != 2 || locDetail.Units[0].ID != box.ID || locDetail.Units[0].CompartmentCount != 3 {
		t.Errorf("location detail %+v", locDetail)
	}
	var unitDetail struct {
		Unit         toolUnitJSON          `json:"unit"`
		Location     toolRefJSON           `json:"location"`
		Compartments []toolCompartmentJSON `json:"compartments"`
		Tools        []toolSummaryJSON     `json:"tools"`
	}
	adm.call(http.MethodGet, "/tool-units/"+itoa(box.ID), nil, http.StatusOK, &unitDetail)
	if unitDetail.Location != (toolRefJSON{garage.ID, "Garage"}) || len(unitDetail.Compartments) != 3 ||
		len(unitDetail.Tools) != 1 || unitDetail.Tools[0].Name != "Torque wrench" {
		t.Errorf("unit detail %+v", unitDetail)
	}
	var compDetail struct {
		Compartment toolCompartmentJSON `json:"compartment"`
		Location    toolRefJSON         `json:"location"`
		Unit        toolKindRefJSON     `json:"unit"`
		Tools       []toolSummaryJSON   `json:"tools"`
	}
	adm.call(http.MethodGet, "/tool-compartments/"+itoa(top.ID), nil, http.StatusOK, &compDetail)
	if compDetail.Location.ID != garage.ID || compDetail.Unit != (toolKindRefJSON{box.ID, "Toolbox", "toolbox"}) ||
		len(compDetail.Tools) != 1 || compDetail.Tools[0].ID != socket.ID || compDetail.Tools[0].SizeMm == nil || compDetail.Tools[0].Standard != "sae" {
		t.Errorf("compartment detail %+v", compDetail)
	}
	for _, p := range []string{"/tool-locations/999", "/tool-units/999", "/tool-compartments/999", "/tools/999"} {
		if code := adm.errorCode(http.MethodGet, p, nil, http.StatusNotFound); code != "not_found" {
			t.Errorf("%s: %q", p, code)
		}
	}

	// Shrinking the unit under its compartments is refused with their names.
	var conflict struct {
		Error struct {
			Code   string `json:"code"`
			Params struct {
				Compartments []string `json:"compartments"`
			} `json:"params"`
		} `json:"error"`
	}
	adm.call(http.MethodPatch, "/tool-units/"+itoa(box.ID), map[string]any{"columns": 1, "rows": 1}, http.StatusConflict, &conflict)
	if conflict.Error.Code != "tools.layout_too_small" || !slices.Equal(conflict.Error.Params.Compartments, []string{"Top drawer", "Middle left", "Middle right"}) {
		t.Errorf("shrink: %+v", conflict.Error)
	}
	// Growing is fine.
	var unit toolUnitResp
	adm.call(http.MethodPatch, "/tool-units/"+itoa(box.ID), map[string]any{"rows": 4, "name": "Red toolbox"}, http.StatusOK, &unit)
	if unit.Unit.Rows != 4 || unit.Unit.Columns != 2 || unit.Unit.Name != "Red toolbox" {
		t.Errorf("grown unit %+v", unit.Unit)
	}

	// Moving the compartment to the cabinet takes its tool along.
	adm.call(http.MethodPatch, "/tool-compartments/"+itoa(top.ID), map[string]any{"unit_id": cabinet.ID, "col_span": 1}, http.StatusOK, &c)
	if c.Compartment.UnitID != cabinet.ID {
		t.Fatalf("moved compartment %+v", c.Compartment)
	}
	var tool toolDetailResp
	adm.call(http.MethodGet, "/tools/"+itoa(socket.ID), nil, http.StatusOK, &tool)
	if tool.Tool.Place.Unit == nil || tool.Tool.Place.Unit.ID != cabinet.ID || tool.Tool.Place.Compartment.ID != top.ID {
		t.Errorf("socket after the move %+v", tool.Tool.Place)
	}
	// Moving the cabinet to the shed puts it last there and moves its tools.
	adm.call(http.MethodPatch, "/tool-units/"+itoa(cabinet.ID), map[string]any{"location_id": shed.ID}, http.StatusOK, &unit)
	if unit.Unit.LocationID != shed.ID || unit.Unit.Position != 1 {
		t.Errorf("moved unit %+v", unit.Unit)
	}
	adm.call(http.MethodGet, "/tools/"+itoa(socket.ID), nil, http.StatusOK, &tool)
	if tool.Tool.Place.Location == nil || tool.Tool.Place.Location.ID != shed.ID {
		t.Errorf("socket after moving the unit %+v", tool.Tool.Place)
	}

	// Reordering needs every id exactly once.
	adm.call(http.MethodPut, "/tool-locations/order", map[string]any{"ids": []int64{shed.ID, garage.ID}}, http.StatusNoContent, nil)
	adm.call(http.MethodGet, "/tool-storage", nil, http.StatusOK, &st)
	if st.Locations[0].ID != shed.ID || st.Locations[1].ID != garage.ID {
		t.Errorf("order %d, %d", st.Locations[0].ID, st.Locations[1].ID)
	}
	if code := fieldError(t, adm, http.MethodPut, "/tool-locations/order", map[string]any{"ids": []int64{shed.ID}}, "ids"); code != "validation.invalid_choice" {
		t.Errorf("incomplete order: %q", code)
	}
	second := newToolUnit(t, adm, garage.ID, "Wall", 1, 1)
	adm.call(http.MethodPut, "/tool-locations/"+itoa(garage.ID)+"/units/order", map[string]any{"ids": []int64{second.ID, box.ID}}, http.StatusNoContent, nil)
	adm.call(http.MethodGet, "/tool-locations/"+itoa(garage.ID), nil, http.StatusOK, &locDetail)
	if len(locDetail.Units) != 2 || locDetail.Units[0].ID != second.ID || locDetail.Units[1].ID != box.ID {
		t.Errorf("unit order %+v", locDetail.Units)
	}
	if code := fieldError(t, adm, http.MethodPut, "/tool-locations/"+itoa(garage.ID)+"/units/order", map[string]any{"ids": []int64{box.ID, box.ID}}, "ids"); code != "validation.invalid_choice" {
		t.Errorf("duplicate unit order: %q", code)
	}

	// Deleting a compartment, a unit and a location keeps their tools unstored.
	adm.call(http.MethodDelete, "/tool-compartments/"+itoa(right.ID), nil, http.StatusNoContent, nil)
	adm.call(http.MethodDelete, "/tool-units/"+itoa(second.ID), nil, http.StatusNoContent, nil)
	adm.call(http.MethodDelete, "/tool-locations/"+itoa(shed.ID), nil, http.StatusNoContent, nil)
	adm.call(http.MethodGet, "/tools/"+itoa(socket.ID), nil, http.StatusOK, &tool)
	if tool.Tool.CompartmentID != nil || tool.Tool.UnitID != nil || tool.Tool.Place != (toolPlaceJSON{}) {
		t.Errorf("socket after deleting its location %+v", tool.Tool)
	}
	var list toolListResp
	adm.call(http.MethodGet, "/tools?stored=false", nil, http.StatusOK, &list)
	if names := toolNames(list.Tools); !slices.Equal(names, []string{"Loose hammer", "Socket"}) {
		t.Errorf("unstored %v", names)
	}
	adm.call(http.MethodGet, "/tool-storage", nil, http.StatusOK, &st)
	if len(st.Locations) != 1 || st.UnstoredCount != 2 {
		t.Errorf("storage after deletes %+v", st)
	}
	adm.call(http.MethodGet, "/tool-units/"+itoa(cabinet.ID), nil, http.StatusNotFound, nil)
	adm.call(http.MethodGet, "/tool-compartments/"+itoa(top.ID), nil, http.StatusNotFound, nil)
	adm.call(http.MethodDelete, "/tool-locations/"+itoa(shed.ID), nil, http.StatusNotFound, nil)
}

func TestToolsCRUDAndSearch(t *testing.T) {
	e := newEnv(t)
	adm := e.admin()
	garage := newToolLocation(t, adm, "Garage")
	box := newToolUnit(t, adm, garage.ID, "Toolbox", 1, 1)
	drawer := newToolCompartment(t, adm, box.ID, "Drawer", 0, 0, 1, 1)

	ratchet := newTool(t, adm, map[string]any{
		"name": "Ratchet", "category": "Ratchet", "power_source": "manual", "size_mm": 9.525, "standard": "sae",
		"brand": "Hazet", "model_number": "863", "material": "Chrome vanadium", "notes": "Fine tooth", "compartment_id": drawer.ID,
	})
	if ratchet.Status != "available" || ratchet.StatusPerson != "" || ratchet.StatusDate != nil || ratchet.VoltageV != nil ||
		ratchet.SizeMm == nil || *ratchet.SizeMm != 9.525 || ratchet.CompartmentID == nil || ratchet.UnitID != nil || ratchet.Brand != "Hazet" {
		t.Fatalf("ratchet %+v", ratchet)
	}
	socket := newTool(t, adm, map[string]any{"name": "10 mm socket", "category": "socket", "size_mm": 10, "standard": "metric", "unit_id": box.ID})
	newTool(t, adm, map[string]any{"name": "Impact driver", "category": "Driver", "power_source": "battery", "voltage_v": 18})

	// Validation.
	for _, tc := range []struct {
		body  map[string]any
		field string
		code  string
	}{
		{map[string]any{"name": ""}, "name", "validation.required"},
		{map[string]any{"name": strings.Repeat("x", 201)}, "name", "validation.length"},
		{map[string]any{"name": "X", "size_mm": 0}, "size_mm", "validation.positive"},
		{map[string]any{"name": "X", "size_mm": 100001}, "size_mm", "validation.range"},
		{map[string]any{"name": "X", "voltage_v": 1001}, "voltage_v", "validation.range"},
		{map[string]any{"name": "X", "standard": "imperial"}, "standard", "validation.invalid_choice"},
		{map[string]any{"name": "X", "power_source": "steam"}, "power_source", "validation.invalid_choice"},
		{map[string]any{"name": "X", "status": "broken"}, "status", "validation.invalid_choice"},
		{map[string]any{"name": "X", "status": "lent"}, "status_person", "validation.required"},
		{map[string]any{"name": "X", "status": "borrowed", "status_person": "Jan", "status_date": "13.12.2026"}, "status_date", "validation.date"},
		{map[string]any{"name": "X", "unit_id": box.ID, "compartment_id": drawer.ID}, "compartment_id", "validation.invalid_choice"},
		{map[string]any{"name": "X", "unit_id": 999}, "unit_id", "validation.invalid_choice"},
		{map[string]any{"name": "X", "compartment_id": 999}, "compartment_id", "validation.invalid_choice"},
	} {
		if code := fieldError(t, adm, http.MethodPost, "/tools", tc.body, tc.field); code != tc.code {
			t.Errorf("%v: %s = %q, want %q", tc.body, tc.field, code, tc.code)
		}
	}

	// Status: lent needs a person; available clears person and date.
	var got toolResp
	adm.call(http.MethodPut, "/tools/"+itoa(socket.ID), map[string]any{
		"name": "10 mm socket", "category": "socket", "size_mm": 10, "standard": "metric", "unit_id": box.ID,
		"status": "lent", "status_person": "Jan", "status_date": "2026-12-01",
	}, http.StatusOK, &got)
	if got.Tool.Status != "lent" || got.Tool.StatusPerson != "Jan" || got.Tool.StatusDate == nil || *got.Tool.StatusDate != "2026-12-01" {
		t.Fatalf("lent socket %+v", got.Tool)
	}
	adm.call(http.MethodPut, "/tools/"+itoa(ratchet.ID), map[string]any{
		"name": "Ratchet", "status": "missing", "status_person": "Jan", "status_date": "2026-12-01",
	}, http.StatusOK, &got)
	if got.Tool.Status != "missing" || got.Tool.StatusPerson != "" || got.Tool.StatusDate != nil ||
		got.Tool.CompartmentID != nil || got.Tool.SizeMm != nil || got.Tool.Brand != "" || got.Tool.Place != (toolPlaceJSON{}) {
		t.Fatalf("replaced ratchet %+v", got.Tool)
	}
	adm.call(http.MethodPut, "/tools/"+itoa(ratchet.ID), map[string]any{
		"name": "Ratchet", "category": "Ratchet", "size_mm": 9.525, "standard": "sae", "compartment_id": drawer.ID,
	}, http.StatusOK, &got)
	if got.Tool.Status != "available" || got.Tool.Place.Compartment == nil {
		t.Fatalf("restored ratchet %+v", got.Tool)
	}

	search := func(query string) []string {
		t.Helper()
		var out toolListResp
		adm.call(http.MethodGet, "/tools"+query, nil, http.StatusOK, &out)
		return toolNames(out.Tools)
	}
	for q, want := range map[string][]string{
		"":                         {"10 mm socket", "Impact driver", "Ratchet"},
		"?q=hazet":                 {}, // the brand was cleared on replace
		"?q=RATCH":                 {"Ratchet"},
		"?q=driver":                {"Impact driver"},
		"?q=3%2F8":                 {"Ratchet"},
		"?q=3%2F8%22":              {"Ratchet"},
		"?q=10+mm":                 {"10 mm socket"},
		"?q=10mm":                  {"10 mm socket"},
		"?q=1+cm":                  {"10 mm socket"},
		"?status=lent":             {"10 mm socket"},
		"?status=available":        {"Impact driver", "Ratchet"},
		"?stored=false":            {"Impact driver"},
		"?q=socket&status=lent":    {"10 mm socket"},
		"?q=socket&status=missing": {},
	} {
		if got := search(q); !slices.Equal(got, want) {
			t.Errorf("search %q = %v, want %v", q, got, want)
		}
	}
	if code := fieldError(t, adm, http.MethodGet, "/tools?status=broken", nil, "status"); code != "validation.invalid_choice" {
		t.Errorf("unknown status filter: %q", code)
	}
	if code := adm.errorCode(http.MethodGet, "/tools?stored=maybe", nil, http.StatusBadRequest); code != "request.malformed" {
		t.Errorf("stored=maybe: %q", code)
	}

	var cats struct {
		Categories []string `json:"categories"`
	}
	adm.call(http.MethodGet, "/tool-categories", nil, http.StatusOK, &cats)
	if !slices.Equal(cats.Categories, []string{"Driver", "Ratchet", "socket"}) {
		t.Errorf("categories %v", cats.Categories)
	}

	adm.call(http.MethodDelete, "/tools/"+itoa(socket.ID), nil, http.StatusNoContent, nil)
	adm.call(http.MethodGet, "/tools/"+itoa(socket.ID), nil, http.StatusNotFound, nil)
	adm.call(http.MethodDelete, "/tools/"+itoa(socket.ID), nil, http.StatusNotFound, nil)
	adm.call(http.MethodPut, "/tools/"+itoa(socket.ID), map[string]any{"name": "Gone"}, http.StatusNotFound, nil)
}

// toolRoleUser signs in a new user whose role holds perms; with vehicles
// set, the role sees only those vehicles (edit access).
func toolRoleUser(t *testing.T, e *env, adm *client, name string, perms []string, vehicles ...int64) *client {
	t.Helper()
	var role struct {
		Role roleJSON `json:"role"`
	}
	adm.call(http.MethodPost, "/roles", map[string]any{"name": name, "all_vehicles": len(vehicles) == 0, "permissions": perms}, http.StatusCreated, &role)
	var u struct {
		User userJSON `json:"user"`
	}
	username := strings.ToLower(name)
	adm.call(http.MethodPost, "/users", map[string]any{"username": username, "display_name": name, "password": testPassword, "role_id": role.Role.ID}, http.StatusCreated, &u)
	if len(vehicles) > 0 {
		items := []map[string]any{}
		for _, v := range vehicles {
			items = append(items, map[string]any{"vehicle_id": v, "level": "edit"})
		}
		adm.call(http.MethodPut, "/users/"+itoa(u.User.ID)+"/vehicle-access", map[string]any{"items": items}, http.StatusOK, nil)
	}
	return e.login(username, testPassword)
}

func TestToolPermissions(t *testing.T) {
	e := newEnv(t)
	adm := e.admin()
	loc := newToolLocation(t, adm, "Garage")
	tool := newTool(t, adm, map[string]any{"name": "Hammer"})

	blind := toolRoleUser(t, e, adm, "Blind", []string{"repairs.view"})
	for _, p := range []string{"/tool-storage", "/tools", "/tools/" + itoa(tool.ID), "/tool-categories", "/tool-locations/" + itoa(loc.ID)} {
		if code := blind.errorCode(http.MethodGet, p, nil, http.StatusForbidden); code != "auth.forbidden" {
			t.Errorf("GET %s without tools.view: %q", p, code)
		}
	}

	viewer := toolRoleUser(t, e, adm, "Looker", []string{"tools.view"})
	viewer.call(http.MethodGet, "/tool-storage", nil, http.StatusOK, nil)
	viewer.call(http.MethodGet, "/tools/"+itoa(tool.ID), nil, http.StatusOK, nil)
	for _, req := range []struct{ method, path string }{
		{http.MethodPost, "/tool-locations"}, {http.MethodPatch, "/tool-locations/" + itoa(loc.ID)}, {http.MethodPost, "/tools"},
		{http.MethodPut, "/tools/" + itoa(tool.ID)}, {http.MethodPut, "/tool-locations/order"},
	} {
		if code := viewer.errorCode(req.method, req.path, map[string]any{"name": "X"}, http.StatusForbidden); code != "auth.forbidden" {
			t.Errorf("%s %s without tools.write: %q", req.method, req.path, code)
		}
	}

	writer := toolRoleUser(t, e, adm, "Writer", []string{"tools.view", "tools.write"})
	writer.call(http.MethodPost, "/tools", map[string]any{"name": "Pliers"}, http.StatusCreated, nil)
	writer.call(http.MethodPatch, "/tool-locations/"+itoa(loc.ID), map[string]any{"name": "Workshop"}, http.StatusOK, nil)
	for _, p := range []string{"/tools/" + itoa(tool.ID), "/tool-locations/" + itoa(loc.ID)} {
		if code := writer.errorCode(http.MethodDelete, p, nil, http.StatusForbidden); code != "auth.forbidden" {
			t.Errorf("DELETE %s without tools.delete: %q", p, code)
		}
	}

	deleter := toolRoleUser(t, e, adm, "Deleter", []string{"tools.view", "tools.delete"})
	deleter.call(http.MethodDelete, "/tools/"+itoa(tool.ID), nil, http.StatusNoContent, nil)
}

func TestRepairTools(t *testing.T) {
	e := newEnv(t)
	adm := e.admin()
	va := createVehicle(t, adm, 1000)
	vb := createVehicle(t, adm, 2000)
	var ra, rb repairResp
	adm.call(http.MethodPost, "/repairs", map[string]any{"vehicle_id": va.ID, "title": "Brake pads"}, http.StatusCreated, &ra)
	adm.call(http.MethodPost, "/repairs", map[string]any{"vehicle_id": vb.ID, "title": "Timing belt"}, http.StatusCreated, &rb)
	if ra.Repair.Tools == nil || len(ra.Repair.Tools) != 0 {
		t.Fatalf("new repair tools %+v", ra.Repair.Tools)
	}

	loc := newToolLocation(t, adm, "Garage")
	box := newToolUnit(t, adm, loc.ID, "Toolbox", 1, 1)
	drawer := newToolCompartment(t, adm, box.ID, "Drawer", 0, 0, 1, 1)
	wrench := newTool(t, adm, map[string]any{"name": "Torque wrench", "compartment_id": drawer.ID, "size_mm": 12.7, "standard": "sae"})
	press := newTool(t, adm, map[string]any{"name": "Caliper press"})

	apath := "/repairs/" + itoa(ra.Repair.ID)
	var put struct {
		Tools []toolSummaryJSON `json:"tools"`
	}
	adm.call(http.MethodPut, apath+"/tools", map[string]any{"tool_ids": []int64{press.ID, wrench.ID, press.ID}}, http.StatusOK, &put)
	if len(put.Tools) != 2 || put.Tools[0].ID != press.ID || put.Tools[1].ID != wrench.ID {
		t.Fatalf("put tools %+v", put.Tools)
	}
	if code := fieldError(t, adm, http.MethodPut, apath+"/tools", map[string]any{"tool_ids": []int64{999}}, "tool_ids"); code != "validation.invalid_choice" {
		t.Errorf("unknown tool: %q", code)
	}
	if code := fieldError(t, adm, http.MethodPut, apath+"/tools", map[string]any{}, "tool_ids"); code != "validation.required" {
		t.Errorf("missing tool_ids: %q", code)
	}
	adm.call(http.MethodPut, "/repairs/"+itoa(rb.Repair.ID)+"/tools", map[string]any{"tool_ids": []int64{wrench.ID}}, http.StatusOK, nil)

	var rep repairResp
	adm.call(http.MethodGet, apath, nil, http.StatusOK, &rep)
	tl := rep.Repair.Tools
	if len(tl) != 2 || tl[1].ID != wrench.ID || tl[1].Place.Compartment == nil || tl[1].Place.Compartment.ID != drawer.ID ||
		tl[1].Place.Location == nil || tl[1].Place.Location.Name != "Garage" || tl[1].SizeMm == nil || tl[1].Standard != "sae" {
		t.Fatalf("repair tools %+v", tl)
	}

	// The tool lists both projects for the administrator.
	var detail toolDetailResp
	adm.call(http.MethodGet, "/tools/"+itoa(wrench.ID), nil, http.StatusOK, &detail)
	if len(detail.Repairs) != 2 {
		t.Fatalf("tool repairs %+v", detail.Repairs)
	}
	ids := []int64{detail.Repairs[0].ID, detail.Repairs[1].ID}
	if !slices.Contains(ids, ra.Repair.ID) || !slices.Contains(ids, rb.Repair.ID) {
		t.Errorf("tool repairs %+v", detail.Repairs)
	}

	// A user seeing only vehicle A sees only its project; one without
	// repairs.view sees none.
	scoped := toolRoleUser(t, e, adm, "Scoped", []string{"tools.view", "repairs.view", "repairs.write"}, va.ID)
	scoped.call(http.MethodGet, "/tools/"+itoa(wrench.ID), nil, http.StatusOK, &detail)
	if len(detail.Repairs) != 1 || detail.Repairs[0] != (toolRepairJSON{ra.Repair.ID, "Brake pads", "planned", va.ID}) {
		t.Errorf("scoped tool repairs %+v", detail.Repairs)
	}
	noRepairs := toolRoleUser(t, e, adm, "Toolkeeper", []string{"tools.view"})
	noRepairs.call(http.MethodGet, "/tools/"+itoa(wrench.ID), nil, http.StatusOK, &detail)
	if detail.Repairs == nil || len(detail.Repairs) != 0 {
		t.Errorf("tool repairs without repairs.view %+v", detail.Repairs)
	}
	// The scoped user may change A's tools.
	scoped.call(http.MethodPut, apath+"/tools", map[string]any{"tool_ids": []int64{wrench.ID, press.ID}}, http.StatusOK, &put)
	if len(put.Tools) != 2 || put.Tools[0].ID != wrench.ID {
		t.Errorf("scoped put %+v", put.Tools)
	}

	// Without tools.view the project shows no tools and they can't be set.
	mechanic := toolRoleUser(t, e, adm, "Mechanic", []string{"repairs.view", "repairs.write"})
	mechanic.call(http.MethodGet, apath, nil, http.StatusOK, &rep)
	if rep.Repair.Tools == nil || len(rep.Repair.Tools) != 0 {
		t.Errorf("tools without tools.view %+v", rep.Repair.Tools)
	}
	rec := mechanic.do(http.MethodGet, apath, nil)
	if strings.Contains(rec.Body.String(), "Torque wrench") {
		t.Errorf("repair shows a tool without tools.view: %s", rec.Body)
	}
	if code := mechanic.errorCode(http.MethodPut, apath+"/tools", map[string]any{"tool_ids": []int64{}}, http.StatusForbidden); code != "auth.forbidden" {
		t.Errorf("put without tools.view: %q", code)
	}
	adm.call(http.MethodGet, apath, nil, http.StatusOK, &rep)
	if len(rep.Repair.Tools) != 2 {
		t.Errorf("tools after a refused put %+v", rep.Repair.Tools)
	}

	// Deleting a tool removes it from the projects.
	adm.call(http.MethodDelete, "/tools/"+itoa(wrench.ID), nil, http.StatusNoContent, nil)
	adm.call(http.MethodGet, apath, nil, http.StatusOK, &rep)
	if len(rep.Repair.Tools) != 1 || rep.Repair.Tools[0].ID != press.ID {
		t.Errorf("tools after deleting one %+v", rep.Repair.Tools)
	}
	var raw map[string]map[string]json.RawMessage
	adm.call(http.MethodGet, "/repairs/"+itoa(rb.Repair.ID), nil, http.StatusOK, &raw)
	if string(raw["repair"]["tools"]) != "[]" {
		t.Errorf("B's tools after deleting the wrench: %s", raw["repair"]["tools"])
	}
}
