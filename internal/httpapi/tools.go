package httpapi

import (
	"context"
	"net/http"

	"github.com/app-torq/torq/internal/apperr"
	"github.com/app-torq/torq/internal/auth"
	"github.com/app-torq/torq/internal/tools"
)

// The garage's tool inventory (#185): storage locations, units with a grid
// of compartments, and the tools filed there. All routes are garage-wide; the
// links to repair projects are joined here, since internal/repairs doesn't
// know the inventory (Constitution II).

type toolRefJSON struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

type toolKindRefJSON struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	Kind string `json:"kind"`
}

type toolPlaceJSON struct {
	Location    *toolRefJSON     `json:"location"`
	Unit        *toolKindRefJSON `json:"unit"`
	Compartment *toolKindRefJSON `json:"compartment"`
}

func toToolPlaceJSON(p tools.Place) toolPlaceJSON {
	var out toolPlaceJSON
	if p.Location != nil {
		out.Location = &toolRefJSON{ID: p.Location.ID, Name: p.Location.Name}
	}
	if p.Unit != nil {
		out.Unit = &toolKindRefJSON{ID: p.Unit.ID, Name: p.Unit.Name, Kind: p.Unit.Kind}
	}
	if p.Compartment != nil {
		out.Compartment = &toolKindRefJSON{ID: p.Compartment.ID, Name: p.Compartment.Name, Kind: p.Compartment.Kind}
	}
	return out
}

type toolLocationJSON struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	Notes     string `json:"notes"`
	Position  int64  `json:"position"`
	UnitCount int64  `json:"unit_count"`
	ToolCount int64  `json:"tool_count"`
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
}

func toToolLocationJSON(l tools.Location) toolLocationJSON {
	return toolLocationJSON{
		ID: l.ID, Name: l.Name, Notes: l.Notes, Position: l.Position, UnitCount: l.UnitCount, ToolCount: l.ToolCount,
		CreatedAt: l.CreatedAt, UpdatedAt: l.UpdatedAt,
	}
}

type toolUnitJSON struct {
	ID               int64  `json:"id"`
	LocationID       int64  `json:"location_id"`
	Kind             string `json:"kind"`
	Name             string `json:"name"`
	Notes            string `json:"notes"`
	Columns          int64  `json:"columns"`
	Rows             int64  `json:"rows"`
	Position         int64  `json:"position"`
	CompartmentCount int64  `json:"compartment_count"`
	ToolCount        int64  `json:"tool_count"`
	CreatedAt        string `json:"created_at"`
	UpdatedAt        string `json:"updated_at"`
}

func toToolUnitJSON(u tools.Unit) toolUnitJSON {
	return toolUnitJSON{
		ID: u.ID, LocationID: u.LocationID, Kind: u.Kind, Name: u.Name, Notes: u.Notes, Columns: u.Columns, Rows: u.Rows,
		Position: u.Position, CompartmentCount: u.CompartmentCount, ToolCount: u.ToolCount, CreatedAt: u.CreatedAt, UpdatedAt: u.UpdatedAt,
	}
}

type toolCompartmentJSON struct {
	ID        int64  `json:"id"`
	UnitID    int64  `json:"unit_id"`
	Kind      string `json:"kind"`
	Name      string `json:"name"`
	Notes     string `json:"notes"`
	Col       int64  `json:"col"`
	Row       int64  `json:"row"`
	ColSpan   int64  `json:"col_span"`
	RowSpan   int64  `json:"row_span"`
	ToolCount int64  `json:"tool_count"`
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
}

func toToolCompartmentJSON(c tools.Compartment) toolCompartmentJSON {
	return toolCompartmentJSON{
		ID: c.ID, UnitID: c.UnitID, Kind: c.Kind, Name: c.Name, Notes: c.Notes, Col: c.Col, Row: c.Row,
		ColSpan: c.ColSpan, RowSpan: c.RowSpan, ToolCount: c.ToolCount, CreatedAt: c.CreatedAt, UpdatedAt: c.UpdatedAt,
	}
}

func toToolCompartmentsJSON(cs []tools.Compartment) []toolCompartmentJSON {
	out := make([]toolCompartmentJSON, 0, len(cs))
	for _, c := range cs {
		out = append(out, toToolCompartmentJSON(c))
	}
	return out
}

type toolJSON struct {
	ID            int64         `json:"id"`
	Name          string        `json:"name"`
	Category      string        `json:"category"`
	PowerSource   string        `json:"power_source"`
	SizeMm        *float64      `json:"size_mm"`
	Standard      string        `json:"standard"`
	Brand         string        `json:"brand"`
	ModelNumber   string        `json:"model_number"`
	VoltageV      *float64      `json:"voltage_v"`
	Material      string        `json:"material"`
	Notes         string        `json:"notes"`
	UnitID        *int64        `json:"unit_id"`
	CompartmentID *int64        `json:"compartment_id"`
	Place         toolPlaceJSON `json:"place"`
	Status        string        `json:"status"`
	StatusPerson  string        `json:"status_person"`
	StatusDate    *string       `json:"status_date"`
	CreatedAt     string        `json:"created_at"`
	UpdatedAt     string        `json:"updated_at"`
}

func toToolJSON(t tools.Tool) toolJSON {
	return toolJSON{
		ID: t.ID, Name: t.Name, Category: t.Category, PowerSource: t.PowerSource, SizeMm: floatPtr(t.SizeMm),
		Standard: t.Standard, Brand: t.Brand, ModelNumber: t.ModelNumber, VoltageV: floatPtr(t.VoltageV),
		Material: t.Material, Notes: t.Notes, UnitID: intPtr(t.UnitID), CompartmentID: intPtr(t.CompartmentID),
		Place: toToolPlaceJSON(t.Place), Status: t.Status, StatusPerson: t.StatusPerson, StatusDate: strPtr(t.StatusDate),
		CreatedAt: t.CreatedAt, UpdatedAt: t.UpdatedAt,
	}
}

// toolSummaryJSON is a tool in lists of other records (storage pages,
// repair projects).
type toolSummaryJSON struct {
	ID           int64         `json:"id"`
	Name         string        `json:"name"`
	Category     string        `json:"category"`
	SizeMm       *float64      `json:"size_mm"`
	Standard     string        `json:"standard"`
	Status       string        `json:"status"`
	StatusPerson string        `json:"status_person"`
	Place        toolPlaceJSON `json:"place"`
}

func toToolSummaries(ts []tools.Tool) []toolSummaryJSON {
	out := make([]toolSummaryJSON, 0, len(ts))
	for _, t := range ts {
		out = append(out, toolSummaryJSON{
			ID: t.ID, Name: t.Name, Category: t.Category, SizeMm: floatPtr(t.SizeMm), Standard: t.Standard,
			Status: t.Status, StatusPerson: t.StatusPerson, Place: toToolPlaceJSON(t.Place),
		})
	}
	return out
}

// --- Storage tree ---

type toolUnitTreeJSON struct {
	toolUnitJSON
	Compartments []toolCompartmentJSON `json:"compartments"`
}

type toolLocationTreeJSON struct {
	toolLocationJSON
	Units []toolUnitTreeJSON `json:"units"`
}

func (s *Server) getToolStorage(w http.ResponseWriter, r *http.Request) error {
	st, err := s.tools.Storage(r.Context())
	if err != nil {
		return err
	}
	locs := make([]toolLocationTreeJSON, 0, len(st.Locations))
	for _, l := range st.Locations {
		units := make([]toolUnitTreeJSON, 0, len(l.Units))
		for _, u := range l.Units {
			units = append(units, toolUnitTreeJSON{toToolUnitJSON(u.Unit), toToolCompartmentsJSON(u.Compartments)})
		}
		locs = append(locs, toolLocationTreeJSON{toToolLocationJSON(l.Location), units})
	}
	writeJSON(w, http.StatusOK, map[string]any{"locations": locs, "unstored_count": st.UnstoredCount})
	return nil
}

// idsRequest is the body of the order routes.
type idsRequest struct {
	IDs []int64 `json:"ids"`
}

// --- Locations ---

type toolLocationRequest struct {
	Name  *string `json:"name"`
	Notes *string `json:"notes"`
}

func orZero[T any](p *T) T {
	var zero T
	if p == nil {
		return zero
	}
	return *p
}

func (s *Server) createToolLocation(w http.ResponseWriter, r *http.Request) error {
	var in toolLocationRequest
	if err := decodeJSON(w, r, &in); err != nil {
		return err
	}
	l, err := s.tools.CreateLocation(r.Context(), tools.LocationInput{Name: orZero(in.Name), Notes: orZero(in.Notes)})
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusCreated, map[string]any{"location": toToolLocationJSON(l)})
	return nil
}

func (s *Server) getToolLocation(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	l, err := s.tools.GetLocation(r.Context(), id)
	if err != nil {
		return err
	}
	units, err := s.tools.LocationUnits(r.Context(), id)
	if err != nil {
		return err
	}
	out := make([]toolUnitJSON, 0, len(units))
	for _, u := range units {
		out = append(out, toToolUnitJSON(u))
	}
	writeJSON(w, http.StatusOK, map[string]any{"location": toToolLocationJSON(l), "units": out})
	return nil
}

func (s *Server) updateToolLocation(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	var in toolLocationRequest
	if err := decodeJSON(w, r, &in); err != nil {
		return err
	}
	l, err := s.tools.UpdateLocation(r.Context(), id, tools.LocationPatch{Name: in.Name, Notes: in.Notes})
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"location": toToolLocationJSON(l)})
	return nil
}

func (s *Server) deleteToolLocation(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	if err := s.tools.DeleteLocation(r.Context(), id); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Server) reorderToolLocations(w http.ResponseWriter, r *http.Request) error {
	var in idsRequest
	if err := decodeJSON(w, r, &in); err != nil {
		return err
	}
	if err := s.tools.ReorderLocations(r.Context(), in.IDs); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Server) reorderToolUnits(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	var in idsRequest
	if err := decodeJSON(w, r, &in); err != nil {
		return err
	}
	if err := s.tools.ReorderUnits(r.Context(), id, in.IDs); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// --- Units ---

type toolUnitRequest struct {
	LocationID *int64  `json:"location_id"`
	Kind       *string `json:"kind"`
	Name       *string `json:"name"`
	Notes      *string `json:"notes"`
	Columns    *int64  `json:"columns"`
	Rows       *int64  `json:"rows"`
}

func (s *Server) createToolUnit(w http.ResponseWriter, r *http.Request) error {
	var in toolUnitRequest
	if err := decodeJSON(w, r, &in); err != nil {
		return err
	}
	u, err := s.tools.CreateUnit(r.Context(), tools.UnitInput{
		LocationID: orZero(in.LocationID), Kind: orZero(in.Kind), Name: orZero(in.Name), Notes: orZero(in.Notes),
		Columns: orZero(in.Columns), Rows: orZero(in.Rows),
	})
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusCreated, map[string]any{"unit": toToolUnitJSON(u)})
	return nil
}

func (s *Server) getToolUnit(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	ctx := r.Context()
	u, err := s.tools.GetUnit(ctx, id)
	if err != nil {
		return err
	}
	l, err := s.tools.GetLocation(ctx, u.LocationID)
	if err != nil {
		return err
	}
	comps, err := s.tools.UnitCompartments(ctx, id)
	if err != nil {
		return err
	}
	ts, err := s.tools.ToolsInUnit(ctx, id)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"unit": toToolUnitJSON(u), "location": toolRefJSON{ID: l.ID, Name: l.Name},
		"compartments": toToolCompartmentsJSON(comps), "tools": toToolSummaries(ts),
	})
	return nil
}

func (s *Server) updateToolUnit(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	var in toolUnitRequest
	if err := decodeJSON(w, r, &in); err != nil {
		return err
	}
	u, err := s.tools.UpdateUnit(r.Context(), id, tools.UnitPatch{
		LocationID: in.LocationID, Kind: in.Kind, Name: in.Name, Notes: in.Notes, Columns: in.Columns, Rows: in.Rows,
	})
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"unit": toToolUnitJSON(u)})
	return nil
}

func (s *Server) deleteToolUnit(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	if err := s.tools.DeleteUnit(r.Context(), id); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// --- Compartments ---

type toolCompartmentRequest struct {
	UnitID  *int64  `json:"unit_id"`
	Kind    *string `json:"kind"`
	Name    *string `json:"name"`
	Notes   *string `json:"notes"`
	Col     *int64  `json:"col"`
	Row     *int64  `json:"row"`
	ColSpan *int64  `json:"col_span"`
	RowSpan *int64  `json:"row_span"`
}

func (s *Server) createToolCompartment(w http.ResponseWriter, r *http.Request) error {
	var in toolCompartmentRequest
	if err := decodeJSON(w, r, &in); err != nil {
		return err
	}
	colSpan, rowSpan := int64(1), int64(1)
	if in.ColSpan != nil {
		colSpan = *in.ColSpan
	}
	if in.RowSpan != nil {
		rowSpan = *in.RowSpan
	}
	c, err := s.tools.CreateCompartment(r.Context(), tools.CompartmentInput{
		UnitID: orZero(in.UnitID), Kind: orZero(in.Kind), Name: orZero(in.Name), Notes: orZero(in.Notes),
		Col: orZero(in.Col), Row: orZero(in.Row), ColSpan: colSpan, RowSpan: rowSpan,
	})
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusCreated, map[string]any{"compartment": toToolCompartmentJSON(c)})
	return nil
}

func (s *Server) getToolCompartment(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	ctx := r.Context()
	c, err := s.tools.GetCompartment(ctx, id)
	if err != nil {
		return err
	}
	u, err := s.tools.GetUnit(ctx, c.UnitID)
	if err != nil {
		return err
	}
	l, err := s.tools.GetLocation(ctx, u.LocationID)
	if err != nil {
		return err
	}
	ts, err := s.tools.ToolsInCompartment(ctx, id)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"compartment": toToolCompartmentJSON(c), "location": toolRefJSON{ID: l.ID, Name: l.Name},
		"unit": toolKindRefJSON{ID: u.ID, Name: u.Name, Kind: u.Kind}, "tools": toToolSummaries(ts),
	})
	return nil
}

func (s *Server) updateToolCompartment(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	var in toolCompartmentRequest
	if err := decodeJSON(w, r, &in); err != nil {
		return err
	}
	c, err := s.tools.UpdateCompartment(r.Context(), id, tools.CompartmentPatch{
		UnitID: in.UnitID, Kind: in.Kind, Name: in.Name, Notes: in.Notes,
		Col: in.Col, Row: in.Row, ColSpan: in.ColSpan, RowSpan: in.RowSpan,
	})
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"compartment": toToolCompartmentJSON(c)})
	return nil
}

func (s *Server) deleteToolCompartment(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	if err := s.tools.DeleteCompartment(r.Context(), id); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// --- Tools ---

type toolRequest struct {
	Name          string   `json:"name"`
	Category      string   `json:"category"`
	PowerSource   string   `json:"power_source"`
	SizeMm        *float64 `json:"size_mm"`
	Standard      string   `json:"standard"`
	Brand         string   `json:"brand"`
	ModelNumber   string   `json:"model_number"`
	VoltageV      *float64 `json:"voltage_v"`
	Material      string   `json:"material"`
	Notes         string   `json:"notes"`
	UnitID        *int64   `json:"unit_id"`
	CompartmentID *int64   `json:"compartment_id"`
	Status        string   `json:"status"`
	StatusPerson  string   `json:"status_person"`
	StatusDate    *string  `json:"status_date"`
}

func (in toolRequest) domain() tools.Input {
	return tools.Input{
		Name: in.Name, Category: in.Category, PowerSource: in.PowerSource, SizeMm: in.SizeMm, Standard: in.Standard,
		Brand: in.Brand, ModelNumber: in.ModelNumber, Material: in.Material, VoltageV: in.VoltageV, Notes: in.Notes,
		UnitID: in.UnitID, CompartmentID: in.CompartmentID, Status: in.Status, StatusPerson: in.StatusPerson, StatusDate: in.StatusDate,
	}
}

func (s *Server) listTools(w http.ResponseWriter, r *http.Request) error {
	q := r.URL.Query()
	f := tools.Filter{Q: q.Get("q"), Status: q.Get("status")}
	switch q.Get("stored") {
	case "":
	case "false":
		f.UnstoredOnly = true
	default:
		return badQuery()
	}
	ts, err := s.tools.Search(r.Context(), f)
	if err != nil {
		return err
	}
	out := make([]toolJSON, 0, len(ts))
	for _, t := range ts {
		out = append(out, toToolJSON(t))
	}
	writeJSON(w, http.StatusOK, map[string]any{"tools": out})
	return nil
}

func (s *Server) listToolCategories(w http.ResponseWriter, r *http.Request) error {
	cats, err := s.tools.Categories(r.Context())
	if err != nil {
		return err
	}
	if cats == nil {
		cats = []string{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"categories": cats})
	return nil
}

func (s *Server) createTool(w http.ResponseWriter, r *http.Request) error {
	var in toolRequest
	if err := decodeJSON(w, r, &in); err != nil {
		return err
	}
	t, err := s.tools.Create(r.Context(), in.domain(), currentUser(r).ID)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusCreated, map[string]any{"tool": toToolJSON(t)})
	return nil
}

// toolRepairJSON is a repair project that needs a tool.
type toolRepairJSON struct {
	ID        int64  `json:"id"`
	Title     string `json:"title"`
	Status    string `json:"status"`
	VehicleID int64  `json:"vehicle_id"`
}

// getTool answers with the tool and the repair projects that need it, as
// far as the caller sees them: projects of visible vehicles, none without
// repairs.view.
func (s *Server) getTool(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	t, err := s.tools.Get(r.Context(), id)
	if err != nil {
		return err
	}
	repairsOut := []toolRepairJSON{}
	if currentUser(r).Access.Can(auth.PermRepairsView) {
		refs, err := s.tools.ToolRepairs(r.Context(), id, visibleVehicles(r))
		if err != nil {
			return err
		}
		for _, ref := range refs {
			repairsOut = append(repairsOut, toolRepairJSON{ID: ref.ID, Title: ref.Title, Status: ref.Status, VehicleID: ref.VehicleID})
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"tool": toToolJSON(t), "repairs": repairsOut})
	return nil
}

func (s *Server) replaceTool(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	var in toolRequest
	if err := decodeJSON(w, r, &in); err != nil {
		return err
	}
	t, err := s.tools.Replace(r.Context(), id, in.domain())
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"tool": toToolJSON(t)})
	return nil
}

func (s *Server) deleteTool(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	if err := s.tools.Delete(r.Context(), id); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// --- Repair projects ---

// repairToolsFor returns the inventory tools a repair project needs, empty
// when the caller doesn't see the inventory.
func (s *Server) repairToolsFor(ctx context.Context, repairID int64) ([]toolSummaryJSON, error) {
	u, ok := auth.UserFrom(ctx)
	if !ok || !u.Access.Can(auth.PermToolsView) {
		return []toolSummaryJSON{}, nil
	}
	ts, err := s.tools.RepairTools(ctx, repairID)
	if err != nil {
		return nil, err
	}
	return toToolSummaries(ts), nil
}

// putRepairTools replaces the inventory tools a repair project needs. Besides
// repairs.write on the vehicle it needs tools.view: choosing tools means
// seeing the inventory.
func (s *Server) putRepairTools(w http.ResponseWriter, r *http.Request) error {
	id, err := s.pathRepair(r)
	if err != nil {
		return err
	}
	if !currentUser(r).Access.Can(auth.PermToolsView) {
		return apperr.Forbidden("auth.forbidden")
	}
	var in struct {
		ToolIDs []int64 `json:"tool_ids"`
	}
	if err := decodeJSON(w, r, &in); err != nil {
		return err
	}
	if in.ToolIDs == nil {
		var v apperr.Validation
		v.Add("tool_ids", "validation.required")
		return v.Err()
	}
	ts, err := s.tools.ReplaceRepairTools(r.Context(), id, in.ToolIDs)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"tools": toToolSummaries(ts)})
	return nil
}
