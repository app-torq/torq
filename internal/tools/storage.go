package tools

import (
	"context"
	"database/sql"

	"github.com/app-torq/torq/internal/apperr"
	"github.com/app-torq/torq/internal/store"
)

// Location is a storage location with the number of units in it and of the
// tools stored anywhere below it.
type Location struct {
	store.ToolLocation
	UnitCount int64
	ToolCount int64
}

// Unit is a storage unit with its number of compartments and of the tools
// stored in it or its compartments.
type Unit struct {
	store.ToolUnit
	CompartmentCount int64
	ToolCount        int64
}

// Compartment is a compartment of a unit with the number of tools in it.
type Compartment struct {
	store.ToolCompartment
	ToolCount int64
}

// LocationTree is a location with its units in order.
type LocationTree struct {
	Location
	Units []UnitTree
}

// UnitTree is a unit with its compartments.
type UnitTree struct {
	Unit
	Compartments []Compartment
}

// Storage is the whole storage tree and the number of tools without a place.
type Storage struct {
	Locations     []LocationTree
	UnstoredCount int64
}

// LocationInput creates a location.
type LocationInput struct {
	Name  string
	Notes string
}

// LocationPatch changes a location; nil fields stay as they are.
type LocationPatch struct {
	Name  *string
	Notes *string
}

// UnitInput creates a unit.
type UnitInput struct {
	LocationID int64
	Kind       string
	Name       string
	Notes      string
	Columns    int64
	Rows       int64
}

// UnitPatch changes a unit; nil fields stay as they are. A new LocationID
// moves the unit, last in its new location.
type UnitPatch struct {
	LocationID *int64
	Kind       *string
	Name       *string
	Notes      *string
	Columns    *int64
	Rows       *int64
}

// CompartmentInput creates a compartment. Col and Row are 0-based; spans are
// at least 1.
type CompartmentInput struct {
	UnitID  int64
	Kind    string
	Name    string
	Notes   string
	Col     int64
	Row     int64
	ColSpan int64
	RowSpan int64
}

// CompartmentPatch changes a compartment; nil fields stay as they are. A new
// UnitID moves it with its tools.
type CompartmentPatch struct {
	UnitID  *int64
	Kind    *string
	Name    *string
	Notes   *string
	Col     *int64
	Row     *int64
	ColSpan *int64
	RowSpan *int64
}

// counts holds the stored tools per location, unit and compartment.
type counts struct {
	location, unit, compartment map[int64]int64
}

func loadCounts(ctx context.Context, q *store.Queries) (counts, error) {
	c := counts{location: map[int64]int64{}, unit: map[int64]int64{}, compartment: map[int64]int64{}}
	rows, err := q.CountStoredTools(ctx)
	if err != nil {
		return c, err
	}
	for _, r := range rows {
		c.location[r.LocationID] += r.ToolCount
		c.unit[r.UnitID] += r.ToolCount
		if r.CompartmentID.Valid {
			c.compartment[r.CompartmentID.Int64] += r.ToolCount
		}
	}
	return c, nil
}

// Storage returns every location in order with its units and compartments,
// each with its tool count, and the number of tools without a place.
func (s *Service) Storage(ctx context.Context) (Storage, error) {
	q := store.New(s.DB.Reader)
	locs, err := q.ListToolLocations(ctx)
	if err != nil {
		return Storage{}, err
	}
	units, err := q.ListToolUnits(ctx)
	if err != nil {
		return Storage{}, err
	}
	comps, err := q.ListToolCompartments(ctx)
	if err != nil {
		return Storage{}, err
	}
	c, err := loadCounts(ctx, q)
	if err != nil {
		return Storage{}, err
	}
	unstored, err := q.CountUnstoredTools(ctx)
	if err != nil {
		return Storage{}, err
	}
	compsByUnit := map[int64][]Compartment{}
	for _, comp := range comps {
		compsByUnit[comp.UnitID] = append(compsByUnit[comp.UnitID], Compartment{comp, c.compartment[comp.ID]})
	}
	unitsByLoc := map[int64][]UnitTree{}
	for _, u := range units {
		cs := compsByUnit[u.ID]
		if cs == nil {
			cs = []Compartment{}
		}
		unitsByLoc[u.LocationID] = append(unitsByLoc[u.LocationID], UnitTree{Unit{u, int64(len(cs)), c.unit[u.ID]}, cs})
	}
	out := Storage{Locations: make([]LocationTree, 0, len(locs)), UnstoredCount: unstored}
	for _, l := range locs {
		us := unitsByLoc[l.ID]
		if us == nil {
			us = []UnitTree{}
		}
		out.Locations = append(out.Locations, LocationTree{Location{l, int64(len(us)), c.location[l.ID]}, us})
	}
	return out, nil
}

// --- Locations ---

func validateLocation(name, notes *string) error {
	var v apperr.Validation
	checkName(&v, "name", name)
	checkText(&v, "notes", notes, MaxNotesLength)
	return v.Err()
}

// CreateLocation adds a location after the existing ones.
func (s *Service) CreateLocation(ctx context.Context, in LocationInput) (Location, error) {
	if err := validateLocation(&in.Name, &in.Notes); err != nil {
		return Location{}, err
	}
	var out Location
	err := s.DB.WithTx(ctx, func(tx *sql.Tx) error {
		q := store.New(tx)
		now := s.now()
		row, err := q.CreateToolLocation(ctx, store.CreateToolLocationParams{Name: in.Name, Notes: in.Notes, CreatedAt: now, UpdatedAt: now})
		if err != nil {
			return err
		}
		out, err = loadLocation(ctx, q, row.ID)
		return err
	})
	return out, err
}

// GetLocation returns a location with its counts.
func (s *Service) GetLocation(ctx context.Context, id int64) (Location, error) {
	return loadLocation(ctx, store.New(s.DB.Reader), id)
}

// UpdateLocation changes a location's name and notes.
func (s *Service) UpdateLocation(ctx context.Context, id int64, p LocationPatch) (Location, error) {
	var out Location
	err := s.DB.WithTx(ctx, func(tx *sql.Tx) error {
		q := store.New(tx)
		cur, err := q.GetToolLocation(ctx, id)
		if err != nil {
			return notFound(err)
		}
		name, notes := cur.Name, cur.Notes
		if p.Name != nil {
			name = *p.Name
		}
		if p.Notes != nil {
			notes = *p.Notes
		}
		if err := validateLocation(&name, &notes); err != nil {
			return err
		}
		if _, err := q.UpdateToolLocation(ctx, store.UpdateToolLocationParams{Name: name, Notes: notes, UpdatedAt: s.now(), ID: id}); err != nil {
			return err
		}
		out, err = loadLocation(ctx, q, id)
		return err
	})
	return out, err
}

// DeleteLocation removes a location with its units and compartments; the
// tools stored there are kept without a place.
func (s *Service) DeleteLocation(ctx context.Context, id int64) error {
	return s.DB.WithTx(ctx, func(tx *sql.Tx) error {
		q := store.New(tx)
		if _, err := q.GetToolLocation(ctx, id); err != nil {
			return notFound(err)
		}
		return q.DeleteToolLocation(ctx, id)
	})
}

// ReorderLocations sets the order of the locations; ids must list every
// location exactly once.
func (s *Service) ReorderLocations(ctx context.Context, ids []int64) error {
	return s.DB.WithTx(ctx, func(tx *sql.Tx) error {
		q := store.New(tx)
		locs, err := q.ListToolLocations(ctx)
		if err != nil {
			return err
		}
		want := make([]int64, 0, len(locs))
		for _, l := range locs {
			want = append(want, l.ID)
		}
		if !sameIDs(ids, want) {
			return orderMismatch()
		}
		for i, id := range ids {
			if err := q.SetToolLocationPosition(ctx, store.SetToolLocationPositionParams{Position: int64(i + 1), ID: id}); err != nil {
				return err
			}
		}
		return nil
	})
}

func loadLocation(ctx context.Context, q *store.Queries, id int64) (Location, error) {
	l, err := q.GetToolLocation(ctx, id)
	if err != nil {
		return Location{}, notFound(err)
	}
	units, err := q.ListToolUnitsInLocation(ctx, id)
	if err != nil {
		return Location{}, err
	}
	c, err := loadCounts(ctx, q)
	if err != nil {
		return Location{}, err
	}
	return Location{l, int64(len(units)), c.location[id]}, nil
}

// --- Units ---

func validateUnit(in *UnitInput) error {
	var v apperr.Validation
	checkChoice(&v, "kind", in.Kind, UnitKinds)
	checkName(&v, "name", &in.Name)
	checkText(&v, "notes", &in.Notes, MaxNotesLength)
	v.Check(in.Columns < 1 || in.Columns > MaxGridSize, "columns", "validation.range")
	v.Check(in.Rows < 1 || in.Rows > MaxGridSize, "rows", "validation.range")
	return v.Err()
}

// requireLocation returns a field error on location_id when it doesn't exist.
func requireLocation(ctx context.Context, q *store.Queries, id int64) error {
	if _, err := q.GetToolLocation(ctx, id); err != nil {
		if err = notFound(err); isNotFound(err) {
			var v apperr.Validation
			v.Add("location_id", "validation.invalid_choice")
			return v.Err()
		}
		return err
	}
	return nil
}

func isNotFound(err error) bool {
	e, ok := apperr.As(err)
	return ok && e.Code == "not_found"
}

// CreateUnit adds a unit last in its location.
func (s *Service) CreateUnit(ctx context.Context, in UnitInput) (Unit, error) {
	if err := validateUnit(&in); err != nil {
		return Unit{}, err
	}
	var out Unit
	err := s.DB.WithTx(ctx, func(tx *sql.Tx) error {
		q := store.New(tx)
		if err := requireLocation(ctx, q, in.LocationID); err != nil {
			return err
		}
		now := s.now()
		row, err := q.CreateToolUnit(ctx, store.CreateToolUnitParams{
			LocationID: in.LocationID, Kind: in.Kind, Name: in.Name, Notes: in.Notes,
			Columns: in.Columns, Rows: in.Rows, CreatedAt: now, UpdatedAt: now,
		})
		if err != nil {
			return err
		}
		out, err = loadUnit(ctx, q, row.ID)
		return err
	})
	return out, err
}

// GetUnit returns a unit with its counts.
func (s *Service) GetUnit(ctx context.Context, id int64) (Unit, error) {
	return loadUnit(ctx, store.New(s.DB.Reader), id)
}

// LocationUnits returns a location's units in order with their counts.
func (s *Service) LocationUnits(ctx context.Context, locationID int64) ([]Unit, error) {
	q := store.New(s.DB.Reader)
	if _, err := q.GetToolLocation(ctx, locationID); err != nil {
		return nil, notFound(err)
	}
	units, err := q.ListToolUnitsInLocation(ctx, locationID)
	if err != nil {
		return nil, err
	}
	comps, err := q.ListToolCompartments(ctx)
	if err != nil {
		return nil, err
	}
	perUnit := map[int64]int64{}
	for _, c := range comps {
		perUnit[c.UnitID]++
	}
	c, err := loadCounts(ctx, q)
	if err != nil {
		return nil, err
	}
	out := make([]Unit, 0, len(units))
	for _, u := range units {
		out = append(out, Unit{u, perUnit[u.ID], c.unit[u.ID]})
	}
	return out, nil
}

// UpdateUnit changes a unit. Moving it to another location puts it last
// there; a grid too small for its compartments is refused with
// tools.layout_too_small listing their names in params.compartments.
func (s *Service) UpdateUnit(ctx context.Context, id int64, p UnitPatch) (Unit, error) {
	var out Unit
	err := s.DB.WithTx(ctx, func(tx *sql.Tx) error {
		q := store.New(tx)
		cur, err := q.GetToolUnit(ctx, id)
		if err != nil {
			return notFound(err)
		}
		in := UnitInput{LocationID: cur.LocationID, Kind: cur.Kind, Name: cur.Name, Notes: cur.Notes, Columns: cur.Columns, Rows: cur.Rows}
		if p.LocationID != nil {
			in.LocationID = *p.LocationID
		}
		if p.Kind != nil {
			in.Kind = *p.Kind
		}
		if p.Name != nil {
			in.Name = *p.Name
		}
		if p.Notes != nil {
			in.Notes = *p.Notes
		}
		if p.Columns != nil {
			in.Columns = *p.Columns
		}
		if p.Rows != nil {
			in.Rows = *p.Rows
		}
		if err := validateUnit(&in); err != nil {
			return err
		}
		position := cur.Position
		if in.LocationID != cur.LocationID {
			if err := requireLocation(ctx, q, in.LocationID); err != nil {
				return err
			}
			if position, err = q.NextToolUnitPosition(ctx, in.LocationID); err != nil {
				return err
			}
		}
		if in.Columns < cur.Columns || in.Rows < cur.Rows {
			comps, err := q.ListToolCompartmentsInUnit(ctx, id)
			if err != nil {
				return err
			}
			var outside []string
			for _, c := range comps {
				if c.Col+c.ColSpan > in.Columns || c.Row+c.RowSpan > in.Rows {
					outside = append(outside, c.Name)
				}
			}
			if len(outside) > 0 {
				return apperr.Conflict(CodeLayoutTooSmall, map[string]any{"compartments": outside})
			}
		}
		if _, err := q.UpdateToolUnit(ctx, store.UpdateToolUnitParams{
			LocationID: in.LocationID, Kind: in.Kind, Name: in.Name, Notes: in.Notes,
			Columns: in.Columns, Rows: in.Rows, Position: position, UpdatedAt: s.now(), ID: id,
		}); err != nil {
			return err
		}
		out, err = loadUnit(ctx, q, id)
		return err
	})
	return out, err
}

// DeleteUnit removes a unit with its compartments; the tools stored there
// are kept without a place.
func (s *Service) DeleteUnit(ctx context.Context, id int64) error {
	return s.DB.WithTx(ctx, func(tx *sql.Tx) error {
		q := store.New(tx)
		if _, err := q.GetToolUnit(ctx, id); err != nil {
			return notFound(err)
		}
		return q.DeleteToolUnit(ctx, id)
	})
}

// ReorderUnits sets the order of a location's units; ids must list every
// unit of the location exactly once.
func (s *Service) ReorderUnits(ctx context.Context, locationID int64, ids []int64) error {
	return s.DB.WithTx(ctx, func(tx *sql.Tx) error {
		q := store.New(tx)
		if _, err := q.GetToolLocation(ctx, locationID); err != nil {
			return notFound(err)
		}
		units, err := q.ListToolUnitsInLocation(ctx, locationID)
		if err != nil {
			return err
		}
		want := make([]int64, 0, len(units))
		for _, u := range units {
			want = append(want, u.ID)
		}
		if !sameIDs(ids, want) {
			return orderMismatch()
		}
		for i, id := range ids {
			if err := q.SetToolUnitPosition(ctx, store.SetToolUnitPositionParams{Position: int64(i + 1), ID: id, LocationID: locationID}); err != nil {
				return err
			}
		}
		return nil
	})
}

func loadUnit(ctx context.Context, q *store.Queries, id int64) (Unit, error) {
	u, err := q.GetToolUnit(ctx, id)
	if err != nil {
		return Unit{}, notFound(err)
	}
	comps, err := q.ListToolCompartmentsInUnit(ctx, id)
	if err != nil {
		return Unit{}, err
	}
	c, err := loadCounts(ctx, q)
	if err != nil {
		return Unit{}, err
	}
	return Unit{u, int64(len(comps)), c.unit[id]}, nil
}

// --- Compartments ---

func validateCompartment(in *CompartmentInput) error {
	var v apperr.Validation
	checkChoice(&v, "kind", in.Kind, CompartmentKinds)
	checkName(&v, "name", &in.Name)
	checkText(&v, "notes", &in.Notes, MaxNotesLength)
	v.Check(in.Col < 0 || in.ColSpan < 1, "col", CodeOutOfBounds)
	v.Check(in.Row < 0 || in.RowSpan < 1, "row", CodeOutOfBounds)
	return v.Err()
}

// placeCompartment checks that in fits into its unit's grid and doesn't
// overlap the unit's other compartments (all but self).
func placeCompartment(ctx context.Context, q *store.Queries, in CompartmentInput, self int64) error {
	var v apperr.Validation
	unit, err := q.GetToolUnit(ctx, in.UnitID)
	if err != nil {
		if isNotFound(notFound(err)) {
			v.Add("unit_id", "validation.invalid_choice")
			return v.Err()
		}
		return err
	}
	v.Check(in.Col+in.ColSpan > unit.Columns, "col", CodeOutOfBounds)
	v.Check(in.Row+in.RowSpan > unit.Rows, "row", CodeOutOfBounds)
	if err := v.Err(); err != nil {
		return err
	}
	others, err := q.ListToolCompartmentsInUnit(ctx, in.UnitID)
	if err != nil {
		return err
	}
	for _, o := range others {
		if o.ID == self {
			continue
		}
		if in.Col < o.Col+o.ColSpan && o.Col < in.Col+in.ColSpan &&
			in.Row < o.Row+o.RowSpan && o.Row < in.Row+in.RowSpan {
			v.Add("col", CodeCellsTaken)
			return v.Err()
		}
	}
	return nil
}

// CreateCompartment adds a compartment to a unit's grid.
func (s *Service) CreateCompartment(ctx context.Context, in CompartmentInput) (Compartment, error) {
	if err := validateCompartment(&in); err != nil {
		return Compartment{}, err
	}
	var out Compartment
	err := s.DB.WithTx(ctx, func(tx *sql.Tx) error {
		q := store.New(tx)
		if err := placeCompartment(ctx, q, in, 0); err != nil {
			return err
		}
		now := s.now()
		row, err := q.CreateToolCompartment(ctx, store.CreateToolCompartmentParams{
			UnitID: in.UnitID, Kind: in.Kind, Name: in.Name, Notes: in.Notes,
			Col: in.Col, Row: in.Row, ColSpan: in.ColSpan, RowSpan: in.RowSpan, CreatedAt: now, UpdatedAt: now,
		})
		if err != nil {
			return err
		}
		out, err = loadCompartment(ctx, q, row.ID)
		return err
	})
	return out, err
}

// GetCompartment returns a compartment with its tool count.
func (s *Service) GetCompartment(ctx context.Context, id int64) (Compartment, error) {
	return loadCompartment(ctx, store.New(s.DB.Reader), id)
}

// UnitCompartments returns a unit's compartments by row and column.
func (s *Service) UnitCompartments(ctx context.Context, unitID int64) ([]Compartment, error) {
	q := store.New(s.DB.Reader)
	if _, err := q.GetToolUnit(ctx, unitID); err != nil {
		return nil, notFound(err)
	}
	comps, err := q.ListToolCompartmentsInUnit(ctx, unitID)
	if err != nil {
		return nil, err
	}
	c, err := loadCounts(ctx, q)
	if err != nil {
		return nil, err
	}
	out := make([]Compartment, 0, len(comps))
	for _, comp := range comps {
		out = append(out, Compartment{comp, c.compartment[comp.ID]})
	}
	return out, nil
}

// UpdateCompartment changes a compartment; moving it to another unit takes
// its tools along.
func (s *Service) UpdateCompartment(ctx context.Context, id int64, p CompartmentPatch) (Compartment, error) {
	var out Compartment
	err := s.DB.WithTx(ctx, func(tx *sql.Tx) error {
		q := store.New(tx)
		cur, err := q.GetToolCompartment(ctx, id)
		if err != nil {
			return notFound(err)
		}
		in := CompartmentInput{UnitID: cur.UnitID, Kind: cur.Kind, Name: cur.Name, Notes: cur.Notes,
			Col: cur.Col, Row: cur.Row, ColSpan: cur.ColSpan, RowSpan: cur.RowSpan}
		if p.UnitID != nil {
			in.UnitID = *p.UnitID
		}
		if p.Kind != nil {
			in.Kind = *p.Kind
		}
		if p.Name != nil {
			in.Name = *p.Name
		}
		if p.Notes != nil {
			in.Notes = *p.Notes
		}
		if p.Col != nil {
			in.Col = *p.Col
		}
		if p.Row != nil {
			in.Row = *p.Row
		}
		if p.ColSpan != nil {
			in.ColSpan = *p.ColSpan
		}
		if p.RowSpan != nil {
			in.RowSpan = *p.RowSpan
		}
		if err := validateCompartment(&in); err != nil {
			return err
		}
		if err := placeCompartment(ctx, q, in, id); err != nil {
			return err
		}
		if _, err := q.UpdateToolCompartment(ctx, store.UpdateToolCompartmentParams{
			UnitID: in.UnitID, Kind: in.Kind, Name: in.Name, Notes: in.Notes,
			Col: in.Col, Row: in.Row, ColSpan: in.ColSpan, RowSpan: in.RowSpan, UpdatedAt: s.now(), ID: id,
		}); err != nil {
			return err
		}
		out, err = loadCompartment(ctx, q, id)
		return err
	})
	return out, err
}

// DeleteCompartment removes a compartment; its tools are kept without a
// place.
func (s *Service) DeleteCompartment(ctx context.Context, id int64) error {
	return s.DB.WithTx(ctx, func(tx *sql.Tx) error {
		q := store.New(tx)
		if _, err := q.GetToolCompartment(ctx, id); err != nil {
			return notFound(err)
		}
		return q.DeleteToolCompartment(ctx, id)
	})
}

func loadCompartment(ctx context.Context, q *store.Queries, id int64) (Compartment, error) {
	comp, err := q.GetToolCompartment(ctx, id)
	if err != nil {
		return Compartment{}, notFound(err)
	}
	c, err := loadCounts(ctx, q)
	if err != nil {
		return Compartment{}, err
	}
	return Compartment{comp, c.compartment[id]}, nil
}
