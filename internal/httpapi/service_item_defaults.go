package httpapi

import (
	"net/http"
	"strconv"

	"github.com/app-torq/torq/internal/apperr"
	"github.com/app-torq/torq/internal/servicelog"
)

type serviceItemPartsJSON struct {
	Brand                 string  `json:"brand"`
	Specification         string  `json:"specification"`
	QuantityMl            *int64  `json:"quantity_ml"`
	QuantityUnit          *string `json:"quantity_unit"`
	OEMPartNumber         string  `json:"oem_part_number"`
	AftermarketPartNumber string  `json:"aftermarket_part_number"`
}

type serviceItemLastJSON struct {
	ServiceLogID     int64   `json:"service_log_id"`
	ServiceDate      string  `json:"service_date"`
	OdometerKm       int64   `json:"odometer_km"`
	OdometerRecorded bool    `json:"odometer_recorded"`
	Axle             *string `json:"axle"`
	Name             string  `json:"name"`
	serviceItemPartsJSON
}

type serviceItemLastByAxleJSON struct {
	Front *serviceItemLastJSON `json:"front"`
	Rear  *serviceItemLastJSON `json:"rear"`
	Both  *serviceItemLastJSON `json:"both"`
}

type serviceItemDefaultsJSON struct {
	ServiceCategoryID int64                     `json:"service_category_id"`
	Plan              *serviceItemPartsJSON     `json:"plan"`
	Last              *serviceItemLastJSON      `json:"last"`
	LastByAxle        serviceItemLastByAxleJSON `json:"last_by_axle"`
	LastByName        []*serviceItemLastJSON    `json:"last_by_name"`
}

func toServiceItemPartsJSON(p servicelog.Parts) serviceItemPartsJSON {
	j := serviceItemPartsJSON{
		Brand: p.Brand, Specification: p.Specification, QuantityMl: p.QuantityMl,
		OEMPartNumber: p.OEMPartNumber, AftermarketPartNumber: p.AftermarketPartNumber,
	}
	if p.QuantityMl != nil && p.QuantityUnit != "" {
		u := p.QuantityUnit
		j.QuantityUnit = &u
	}
	return j
}

func toServiceItemLastJSON(l *servicelog.LastItem) *serviceItemLastJSON {
	if l == nil {
		return nil
	}
	j := &serviceItemLastJSON{
		ServiceLogID: l.ServiceLogID, ServiceDate: l.ServiceDate, OdometerKm: l.OdometerKm,
		OdometerRecorded: l.OdometerRecorded, Name: l.Name, serviceItemPartsJSON: toServiceItemPartsJSON(l.Parts),
	}
	if l.Axle != "" {
		a := l.Axle
		j.Axle = &a
	}
	return j
}

// getServiceItemDefaults returns, per service category, the parts a new
// entry item can be filled with: the plan's and those of the latest entry.
// ?exclude_service_log_id skips the entry being edited.
func (s *Server) getServiceItemDefaults(w http.ResponseWriter, r *http.Request) error {
	id, err := s.pathVehicle(r)
	if err != nil {
		return err
	}
	var exclude int64
	if raw := r.URL.Query().Get("exclude_service_log_id"); raw != "" {
		n, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || n <= 0 {
			var v apperr.Validation
			v.Add("exclude_service_log_id", "validation.positive")
			return v.Err()
		}
		exclude = n
	}
	defaults, err := s.servicelog.Defaults(r.Context(), id, exclude)
	if err != nil {
		return err
	}
	out := make([]serviceItemDefaultsJSON, 0, len(defaults))
	for _, d := range defaults {
		j := serviceItemDefaultsJSON{ServiceCategoryID: d.ServiceCategoryID}
		if d.Plan != nil {
			p := toServiceItemPartsJSON(*d.Plan)
			j.Plan = &p
		}
		j.Last = toServiceItemLastJSON(d.Last)
		j.LastByAxle = serviceItemLastByAxleJSON{
			Front: toServiceItemLastJSON(d.LastByAxle.Front),
			Rear:  toServiceItemLastJSON(d.LastByAxle.Rear),
			Both:  toServiceItemLastJSON(d.LastByAxle.Both),
		}
		j.LastByName = make([]*serviceItemLastJSON, 0, len(d.LastByName))
		for _, l := range d.LastByName {
			j.LastByName = append(j.LastByName, toServiceItemLastJSON(l))
		}
		out = append(out, j)
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": out})
	return nil
}
