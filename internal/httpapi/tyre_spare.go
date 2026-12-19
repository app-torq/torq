package httpapi

import (
	"net/http"

	"github.com/app-torq/torq/internal/tyres"
)

// A vehicle's spare wheel (#236): one record per vehicle, or none.

type tyreSpareWheelJSON struct {
	ID                int64    `json:"id"`
	VehicleID         int64    `json:"vehicle_id"`
	Kind              string   `json:"kind"`
	Brand             string   `json:"brand"`
	Model             string   `json:"model"`
	Size              string   `json:"size"`
	Dot               string   `json:"dot"`
	TreadMM           *float64 `json:"tread_mm"`
	WheelType         *string  `json:"wheel_type"`
	WheelSize         string   `json:"wheel_size"`
	Location          *string  `json:"location"`
	PressureBar       *float64 `json:"pressure_bar"`
	MaxSpeedKmh       *int64   `json:"max_speed_kmh"`
	PurchaseDate      *string  `json:"purchase_date"`
	PurchaseCostCents *int64   `json:"purchase_cost_cents"`
	LastCheckedOn     *string  `json:"last_checked_on"`
	Notes             string   `json:"notes"`
	CreatedAt         string   `json:"created_at"`
	UpdatedAt         string   `json:"updated_at"`
}

func toTyreSpareWheelJSON(sp tyres.Spare) tyreSpareWheelJSON {
	return tyreSpareWheelJSON{
		ID:                sp.ID,
		VehicleID:         sp.VehicleID,
		Kind:              sp.Kind,
		Brand:             sp.Brand,
		Model:             sp.Model,
		Size:              sp.Size,
		Dot:               sp.Dot,
		TreadMM:           floatPtr(sp.TreadMm),
		WheelType:         strPtr(sp.WheelType),
		WheelSize:         sp.WheelSize,
		Location:          strPtr(sp.Location),
		PressureBar:       floatPtr(sp.PressureBar),
		MaxSpeedKmh:       intPtr(sp.MaxSpeedKmh),
		PurchaseDate:      strPtr(sp.PurchaseDate),
		PurchaseCostCents: intPtr(sp.PurchaseCostCents),
		LastCheckedOn:     strPtr(sp.LastCheckedOn),
		Notes:             sp.Notes,
		CreatedAt:         sp.CreatedAt,
		UpdatedAt:         sp.UpdatedAt,
	}
}

type tyreSpareWheelRequest struct {
	Kind              string   `json:"kind"`
	Brand             string   `json:"brand"`
	Model             string   `json:"model"`
	Size              string   `json:"size"`
	Dot               string   `json:"dot"`
	TreadMM           *float64 `json:"tread_mm"`
	WheelType         *string  `json:"wheel_type"`
	WheelSize         string   `json:"wheel_size"`
	Location          *string  `json:"location"`
	PressureBar       *float64 `json:"pressure_bar"`
	MaxSpeedKmh       *int64   `json:"max_speed_kmh"`
	PurchaseDate      *string  `json:"purchase_date"`
	PurchaseCostCents *int64   `json:"purchase_cost_cents"`
	LastCheckedOn     *string  `json:"last_checked_on"`
	Notes             string   `json:"notes"`
}

func (in tyreSpareWheelRequest) domain() tyres.SpareInput {
	return tyres.SpareInput{
		Kind:              in.Kind,
		Brand:             in.Brand,
		Model:             in.Model,
		Size:              in.Size,
		Dot:               in.Dot,
		TreadMM:           in.TreadMM,
		WheelType:         in.WheelType,
		WheelSize:         in.WheelSize,
		Location:          in.Location,
		PressureBar:       in.PressureBar,
		MaxSpeedKmh:       in.MaxSpeedKmh,
		PurchaseDate:      in.PurchaseDate,
		PurchaseCostCents: in.PurchaseCostCents,
		LastCheckedOn:     in.LastCheckedOn,
		Notes:             in.Notes,
	}
}

// keepHiddenSpareWheelFields keeps the stored cost and notes a role doesn't
// see; cur is nil when there is no spare yet.
func keepHiddenSpareWheelFields(v visibility, d *tyres.SpareInput, cur *tyres.Spare) {
	if !v.costs {
		d.PurchaseCostCents = nil
		if cur != nil {
			d.PurchaseCostCents = intPtr(cur.PurchaseCostCents)
		}
	}
	if !v.notes {
		d.Notes = ""
		if cur != nil {
			d.Notes = cur.Notes
		}
	}
}

func writeTyreSpareWheel(w http.ResponseWriter, r *http.Request, status int, sp *tyres.Spare) {
	if sp == nil {
		writeJSON(w, status, map[string]any{"spare_wheel": nil})
		return
	}
	j := toTyreSpareWheelJSON(*sp)
	visibilityOf(r.Context()).tyreSpareWheel(&j)
	writeJSON(w, status, map[string]any{"spare_wheel": j})
}

func (s *Server) getTyreSpareWheel(w http.ResponseWriter, r *http.Request) error {
	id, err := s.pathVehicle(r)
	if err != nil {
		return err
	}
	sp, err := s.tyres.GetSpare(r.Context(), id)
	if err != nil {
		return err
	}
	writeTyreSpareWheel(w, r, http.StatusOK, sp)
	return nil
}

func (s *Server) putTyreSpareWheel(w http.ResponseWriter, r *http.Request) error {
	id, err := s.pathVehicle(r)
	if err != nil {
		return err
	}
	var in tyreSpareWheelRequest
	if err := decodeJSON(w, r, &in); err != nil {
		return err
	}
	cur, err := s.tyres.GetSpare(r.Context(), id)
	if err != nil {
		return err
	}
	d := in.domain()
	keepHiddenSpareWheelFields(visibilityOf(r.Context()), &d, cur)
	sp, created, err := s.tyres.PutSpare(r.Context(), id, d, currentUser(r).ID)
	if err != nil {
		return err
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	writeTyreSpareWheel(w, r, status, &sp)
	return nil
}

func (s *Server) deleteTyreSpareWheel(w http.ResponseWriter, r *http.Request) error {
	id, err := s.pathVehicle(r)
	if err != nil {
		return err
	}
	if err := s.tyres.DeleteSpare(r.Context(), id); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}
