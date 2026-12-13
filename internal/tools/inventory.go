package tools

import (
	"context"
	"database/sql"
	"strings"
	"time"

	"github.com/app-torq/torq/internal/apperr"
	"github.com/app-torq/torq/internal/clock"
	"github.com/app-torq/torq/internal/store"
)

// Ref names a storage location.
type Ref struct {
	ID   int64
	Name string
}

// KindRef names a unit or compartment with its kind.
type KindRef struct {
	ID   int64
	Name string
	Kind string
}

// Place is where a tool is stored; all nil for a tool without a place, and
// Compartment nil for a tool stored directly on a unit.
type Place struct {
	Location    *Ref
	Unit        *KindRef
	Compartment *KindRef
}

// Tool is a stored tool with its place.
type Tool struct {
	store.Tool
	Place Place
}

// Input is a complete tool for create and replace. At most one of UnitID
// and CompartmentID is set. An empty Status means available.
type Input struct {
	Name          string
	Category      string
	PowerSource   string
	SizeMm        *float64
	Standard      string
	Brand         string
	ModelNumber   string
	Material      string
	VoltageV      *float64
	Notes         string
	UnitID        *int64
	CompartmentID *int64
	Status        string
	StatusPerson  string
	StatusDate    *string
}

// Filter narrows a tool search.
type Filter struct {
	// Q matches name, category, brand, model number, material and notes,
	// or the size when it parses as one (see ParseSize).
	Q string
	// Status is one of Statuses; empty means any.
	Status string
	// UnstoredOnly lists only tools without a place.
	UnstoredOnly bool
}

// validate checks and normalizes in, including that its storage exists.
func validate(ctx context.Context, q *store.Queries, in *Input) error {
	var v apperr.Validation
	checkName(&v, "name", &in.Name)
	checkText(&v, "category", &in.Category, MaxCategoryLength)
	checkChoice(&v, "power_source", in.PowerSource, PowerSources)
	checkPositive(&v, "size_mm", in.SizeMm, MaxSizeMm)
	checkChoice(&v, "standard", in.Standard, Standards)
	checkText(&v, "brand", &in.Brand, MaxTextLength)
	checkText(&v, "model_number", &in.ModelNumber, MaxTextLength)
	checkText(&v, "material", &in.Material, MaxTextLength)
	checkPositive(&v, "voltage_v", in.VoltageV, MaxVoltageV)
	checkText(&v, "notes", &in.Notes, MaxNotesLength)

	if in.Status == "" {
		in.Status = StatusAvailable
	}
	checkChoice(&v, "status", in.Status, Statuses)
	if in.Status == StatusLent || in.Status == StatusBorrowed {
		in.StatusPerson = strings.TrimSpace(in.StatusPerson)
		if in.StatusPerson == "" {
			v.Add("status_person", "validation.required")
		} else {
			checkText(&v, "status_person", &in.StatusPerson, MaxTextLength)
		}
		if in.StatusDate != nil {
			d := strings.TrimSpace(*in.StatusDate)
			if d == "" {
				in.StatusDate = nil
			} else if _, err := time.Parse(clock.DateLayout, d); err != nil {
				v.Add("status_date", "validation.date")
			} else {
				in.StatusDate = &d
			}
		}
	} else {
		in.StatusPerson = ""
		in.StatusDate = nil
	}

	if in.UnitID != nil && in.CompartmentID != nil {
		v.Add("compartment_id", "validation.invalid_choice")
	} else if in.UnitID != nil {
		if _, err := q.GetToolUnit(ctx, *in.UnitID); err != nil {
			if !isNotFound(notFound(err)) {
				return err
			}
			v.Add("unit_id", "validation.invalid_choice")
		}
	} else if in.CompartmentID != nil {
		if _, err := q.GetToolCompartment(ctx, *in.CompartmentID); err != nil {
			if !isNotFound(notFound(err)) {
				return err
			}
			v.Add("compartment_id", "validation.invalid_choice")
		}
	}
	return v.Err()
}

// Create adds a tool.
func (s *Service) Create(ctx context.Context, in Input, createdBy int64) (Tool, error) {
	var out Tool
	err := s.DB.WithTx(ctx, func(tx *sql.Tx) error {
		q := store.New(tx)
		if err := validate(ctx, q, &in); err != nil {
			return err
		}
		now := s.now()
		id, err := q.CreateTool(ctx, store.CreateToolParams{
			Name: in.Name, Category: in.Category, PowerSource: in.PowerSource, SizeMm: nullFloat(in.SizeMm),
			Standard: in.Standard, Brand: in.Brand, ModelNumber: in.ModelNumber, Material: in.Material,
			VoltageV: nullFloat(in.VoltageV), Notes: in.Notes, UnitID: nullInt(in.UnitID), CompartmentID: nullInt(in.CompartmentID),
			Status: in.Status, StatusPerson: in.StatusPerson, StatusDate: nullString(in.StatusDate),
			CreatedBy: sql.NullInt64{Int64: createdBy, Valid: createdBy > 0}, CreatedAt: now, UpdatedAt: now,
		})
		if err != nil {
			return err
		}
		out, err = load(ctx, q, id)
		return err
	})
	return out, err
}

// Replace overwrites a tool (PUT).
func (s *Service) Replace(ctx context.Context, id int64, in Input) (Tool, error) {
	var out Tool
	err := s.DB.WithTx(ctx, func(tx *sql.Tx) error {
		q := store.New(tx)
		if _, err := load(ctx, q, id); err != nil {
			return err
		}
		if err := validate(ctx, q, &in); err != nil {
			return err
		}
		if err := q.UpdateTool(ctx, store.UpdateToolParams{
			Name: in.Name, Category: in.Category, PowerSource: in.PowerSource, SizeMm: nullFloat(in.SizeMm),
			Standard: in.Standard, Brand: in.Brand, ModelNumber: in.ModelNumber, Material: in.Material,
			VoltageV: nullFloat(in.VoltageV), Notes: in.Notes, UnitID: nullInt(in.UnitID), CompartmentID: nullInt(in.CompartmentID),
			Status: in.Status, StatusPerson: in.StatusPerson, StatusDate: nullString(in.StatusDate),
			UpdatedAt: s.now(), ID: id,
		}); err != nil {
			return err
		}
		var err error
		out, err = load(ctx, q, id)
		return err
	})
	return out, err
}

// Delete removes a tool and its links to repair projects.
func (s *Service) Delete(ctx context.Context, id int64) error {
	return s.DB.WithTx(ctx, func(tx *sql.Tx) error {
		q := store.New(tx)
		if _, err := load(ctx, q, id); err != nil {
			return err
		}
		return q.DeleteTool(ctx, id)
	})
}

// Get returns a tool with its place.
func (s *Service) Get(ctx context.Context, id int64) (Tool, error) {
	return load(ctx, store.New(s.DB.Reader), id)
}

// Search returns up to SearchLimit tools matching f, by name.
func (s *Service) Search(ctx context.Context, f Filter) ([]Tool, error) {
	if f.Status != "" {
		var v apperr.Validation
		checkChoice(&v, "status", f.Status, Statuses)
		if err := v.Err(); err != nil {
			return nil, err
		}
	}
	p := store.ListToolsWithPlaceParams{Q: strings.TrimSpace(f.Q), Status: f.Status, Lim: SearchLimit}
	if mm, ok := ParseSize(p.Q); ok {
		p.SizeMm = sql.NullFloat64{Float64: mm, Valid: true}
	}
	if f.UnstoredOnly {
		p.UnstoredOnly = 1
	}
	return s.list(ctx, p)
}

// ToolsInUnit returns the tools stored directly on a unit (not in its
// compartments), by name.
func (s *Service) ToolsInUnit(ctx context.Context, unitID int64) ([]Tool, error) {
	if _, err := store.New(s.DB.Reader).GetToolUnit(ctx, unitID); err != nil {
		return nil, notFound(err)
	}
	return s.list(ctx, store.ListToolsWithPlaceParams{UnitID: unitID, Lim: -1})
}

// ToolsInCompartment returns the tools in a compartment, by name.
func (s *Service) ToolsInCompartment(ctx context.Context, compartmentID int64) ([]Tool, error) {
	if _, err := store.New(s.DB.Reader).GetToolCompartment(ctx, compartmentID); err != nil {
		return nil, notFound(err)
	}
	return s.list(ctx, store.ListToolsWithPlaceParams{CompartmentID: compartmentID, Lim: -1})
}

func (s *Service) list(ctx context.Context, p store.ListToolsWithPlaceParams) ([]Tool, error) {
	rows, err := store.New(s.DB.Reader).ListToolsWithPlace(ctx, p)
	if err != nil {
		return nil, err
	}
	out := make([]Tool, 0, len(rows))
	for _, r := range rows {
		out = append(out, withPlace(store.GetToolWithPlaceRow(r)))
	}
	return out, nil
}

// Categories returns the distinct categories in use, sorted ignoring case.
func (s *Service) Categories(ctx context.Context) ([]string, error) {
	return store.New(s.DB.Reader).ListToolCategories(ctx)
}

func load(ctx context.Context, q *store.Queries, id int64) (Tool, error) {
	row, err := q.GetToolWithPlace(ctx, id)
	if err != nil {
		return Tool{}, notFound(err)
	}
	return withPlace(row), nil
}

func withPlace(r store.GetToolWithPlaceRow) Tool {
	t := Tool{Tool: store.Tool{
		ID: r.ID, Name: r.Name, Category: r.Category, PowerSource: r.PowerSource, SizeMm: r.SizeMm,
		Standard: r.Standard, Brand: r.Brand, ModelNumber: r.ModelNumber, Material: r.Material,
		VoltageV: r.VoltageV, Notes: r.Notes, UnitID: r.UnitID, CompartmentID: r.CompartmentID,
		Status: r.Status, StatusPerson: r.StatusPerson, StatusDate: r.StatusDate,
		CreatedBy: r.CreatedBy, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
	}}
	if r.PlaceLocationID.Valid {
		t.Place.Location = &Ref{ID: r.PlaceLocationID.Int64, Name: r.PlaceLocationName.String}
	}
	if r.PlaceUnitID.Valid {
		t.Place.Unit = &KindRef{ID: r.PlaceUnitID.Int64, Name: r.PlaceUnitName.String, Kind: r.PlaceUnitKind.String}
	}
	if r.CompartmentID.Valid {
		t.Place.Compartment = &KindRef{ID: r.CompartmentID.Int64, Name: r.PlaceCompartmentName.String, Kind: r.PlaceCompartmentKind.String}
	}
	return t
}
