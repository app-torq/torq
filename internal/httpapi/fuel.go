package httpapi

import (
	"net/http"

	"github.com/app-torq/torq/internal/apperr"
	"github.com/app-torq/torq/internal/fuel"
)

// Fuel fill-ups and the per-vehicle fuel logging switch (#184).

type fillUpJSON struct {
	ID             int64    `json:"id"`
	VehicleID      int64    `json:"vehicle_id"`
	FillDate       string   `json:"fill_date"`
	OdometerKm     *int64   `json:"odometer_km"`
	VolumeMl       int64    `json:"volume_ml"`
	PricePerLCents *float64 `json:"price_per_l_cents"`
	TotalCostCents *int64   `json:"total_cost_cents"`
	FullTank       bool     `json:"full_tank"`
	MissedPrevious bool     `json:"missed_previous"`
	Notes          string   `json:"notes"`
	// The economy segment this full fill-up closes, if it closes one.
	EconomyDistanceKm *int64 `json:"economy_distance_km"`
	EconomyVolumeMl   *int64 `json:"economy_volume_ml"`
	CreatedAt         string `json:"created_at"`
	UpdatedAt         string `json:"updated_at"`
}

func toFillUpJSON(f fuel.FillUp) fillUpJSON {
	return fillUpJSON{
		ID:                f.ID,
		VehicleID:         f.VehicleID,
		FillDate:          f.FillDate,
		OdometerKm:        intPtr(f.OdometerKm),
		VolumeMl:          f.VolumeMl,
		PricePerLCents:    floatPtr(f.PricePerLCents),
		TotalCostCents:    intPtr(f.TotalCostCents),
		FullTank:          f.FullTank == 1,
		MissedPrevious:    f.MissedPrevious == 1,
		Notes:             f.Notes,
		EconomyDistanceKm: f.EconomyDistanceKm,
		EconomyVolumeMl:   f.EconomyVolumeMl,
		CreatedAt:         f.CreatedAt,
		UpdatedAt:         f.UpdatedAt,
	}
}

type fillUpSummaryJSON struct {
	Count              int64 `json:"count"`
	TotalVolumeMl      int64 `json:"total_volume_ml"`
	TotalCostCents     int64 `json:"total_cost_cents"`
	MeasuredDistanceKm int64 `json:"measured_distance_km"`
	MeasuredVolumeMl   int64 `json:"measured_volume_ml"`
}

type fillUpRequest struct {
	FillDate       string   `json:"fill_date"`
	OdometerKm     *int64   `json:"odometer_km"`
	VolumeMl       int64    `json:"volume_ml"`
	PricePerLCents *float64 `json:"price_per_l_cents"`
	TotalCostCents *int64   `json:"total_cost_cents"`
	// FullTank defaults to true when omitted.
	FullTank       *bool  `json:"full_tank"`
	MissedPrevious bool   `json:"missed_previous"`
	Notes          string `json:"notes"`
}

func (in fillUpRequest) domain() fuel.Input {
	return fuel.Input{
		FillDate:       in.FillDate,
		OdometerKm:     in.OdometerKm,
		VolumeMl:       in.VolumeMl,
		PricePerLCents: in.PricePerLCents,
		TotalCostCents: in.TotalCostCents,
		FullTank:       in.FullTank == nil || *in.FullTank,
		MissedPrevious: in.MissedPrevious,
		Notes:          in.Notes,
	}
}

// keepHiddenFillUpFields keeps the price, total and notes the caller doesn't
// see: as stored on replace, empty on create.
func keepHiddenFillUpFields(v visibility, d *fuel.Input, cur *fuel.FillUp) {
	if !v.costs {
		d.PricePerLCents, d.TotalCostCents = nil, nil
		if cur != nil {
			d.PricePerLCents, d.TotalCostCents = floatPtr(cur.PricePerLCents), intPtr(cur.TotalCostCents)
		}
	}
	if !v.notes {
		d.Notes = ""
		if cur != nil {
			d.Notes = cur.Notes
		}
	}
}

func (v visibility) fillUp(j *fillUpJSON) {
	if !v.costs {
		j.PricePerLCents, j.TotalCostCents = nil, nil
	}
	if !v.notes {
		j.Notes = ""
	}
}

func writeFillUp(w http.ResponseWriter, r *http.Request, status int, f fuel.FillUp) error {
	j := toFillUpJSON(f)
	visibilityOf(r.Context()).fillUp(&j)
	writeJSON(w, status, map[string]any{"fill_up": j})
	return nil
}

func (s *Server) listFillUps(w http.ResponseWriter, r *http.Request) error {
	id, err := s.pathVehicle(r)
	if err != nil {
		return err
	}
	list, sum, err := s.fuel.List(r.Context(), id)
	if err != nil {
		return err
	}
	v := visibilityOf(r.Context())
	items := make([]fillUpJSON, 0, len(list))
	for _, f := range list {
		j := toFillUpJSON(f)
		v.fillUp(&j)
		items = append(items, j)
	}
	summary := fillUpSummaryJSON{
		Count: sum.Count, TotalVolumeMl: sum.TotalVolumeMl, TotalCostCents: sum.TotalCostCents,
		MeasuredDistanceKm: sum.MeasuredDistanceKm, MeasuredVolumeMl: sum.MeasuredVolumeMl,
	}
	if !v.costs {
		summary.TotalCostCents = 0
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "summary": summary})
	return nil
}

func (s *Server) createFillUp(w http.ResponseWriter, r *http.Request) error {
	id, err := s.pathVehicle(r)
	if err != nil {
		return err
	}
	var in fillUpRequest
	if err := decodeJSON(w, r, &in); err != nil {
		return err
	}
	d := in.domain()
	d.VehicleID = id
	keepHiddenFillUpFields(visibilityOf(r.Context()), &d, nil)
	f, err := s.fuel.Create(r.Context(), d, currentUser(r).ID)
	if err != nil {
		return err
	}
	return writeFillUp(w, r, http.StatusCreated, f)
}

func (s *Server) getFillUp(w http.ResponseWriter, r *http.Request) error {
	f, err := s.pathFillUp(r)
	if err != nil {
		return err
	}
	return writeFillUp(w, r, http.StatusOK, f)
}

func (s *Server) replaceFillUp(w http.ResponseWriter, r *http.Request) error {
	cur, err := s.pathFillUp(r)
	if err != nil {
		return err
	}
	var in fillUpRequest
	if err := decodeJSON(w, r, &in); err != nil {
		return err
	}
	d := in.domain()
	keepHiddenFillUpFields(visibilityOf(r.Context()), &d, &cur)
	f, err := s.fuel.Replace(r.Context(), cur.ID, d)
	if err != nil {
		return err
	}
	return writeFillUp(w, r, http.StatusOK, f)
}

func (s *Server) deleteFillUp(w http.ResponseWriter, r *http.Request) error {
	f, err := s.pathFillUp(r)
	if err != nil {
		return err
	}
	if _, err := s.fuel.Delete(r.Context(), f.ID); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// setFuelLogging switches fuel logging for a vehicle; fill-ups are kept when
// it is switched off.
func (s *Server) setFuelLogging(w http.ResponseWriter, r *http.Request) error {
	id, err := s.pathVehicle(r)
	if err != nil {
		return err
	}
	var in struct {
		Enabled *bool `json:"enabled"`
	}
	if err := decodeJSON(w, r, &in); err != nil {
		return err
	}
	if in.Enabled == nil {
		var v apperr.Validation
		v.Add("enabled", "validation.required")
		return v.Err()
	}
	if err := s.fuel.SetLogging(r.Context(), id, *in.Enabled); err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"fuel_logging": *in.Enabled})
	return nil
}

// pathFillUp parses {id} as a fill-up and checks its vehicle for the route's permission.
func (s *Server) pathFillUp(r *http.Request) (fuel.FillUp, error) {
	id, err := pathID(r, "id")
	if err != nil {
		return fuel.FillUp{}, err
	}
	f, err := s.fuel.Get(r.Context(), id)
	if err != nil {
		return fuel.FillUp{}, err
	}
	return f, s.guard(r, f.VehicleID)
}
