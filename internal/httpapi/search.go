package httpapi

import (
	"net/http"
	"strconv"

	"github.com/app-torq/torq/internal/apperr"
	"github.com/app-torq/torq/internal/auth"
	"github.com/app-torq/torq/internal/search"
)

type searchVehicleRefJSON struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

type searchHitJSON struct {
	Kind string `json:"kind"`
	ID   int64  `json:"id"`
	// Vehicle is null only for library hits of general documents.
	Vehicle      *searchVehicleRefJSON `json:"vehicle"`
	Date         *string               `json:"date"`
	Title        string                `json:"title"`
	MatchedField string                `json:"matched_field"`
	Excerpt      string                `json:"excerpt"`
	Page         *int64                `json:"page,omitempty"`
}

type searchResponseJSON struct {
	Query     string          `json:"query"`
	Items     []searchHitJSON `json:"items"`
	Truncated bool            `json:"truncated"`
}

func (s *Server) searchGarage(w http.ResponseWriter, r *http.Request) error {
	q := r.URL.Query()
	var v apperr.Validation

	var vehicleID *int64
	if raw := q.Get("vehicle_id"); raw != "" {
		id, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || id <= 0 {
			v.Add("vehicle_id", "validation.positive")
		} else {
			vehicleID = &id
		}
	}

	var kinds []search.Kind
	if raw := q.Get("kinds"); raw != "" {
		var err error
		kinds, err = search.ParseKinds(raw)
		if err != nil {
			if ae, ok := apperr.As(err); ok {
				for field, code := range ae.Fields {
					v.Add(field, code)
				}
			} else {
				return err
			}
		}
	}

	limit := 0
	if raw := q.Get("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > 100 {
			v.Add("limit", "validation.range")
		} else {
			limit = n
		}
	}

	if err := v.Err(); err != nil {
		return err
	}

	vis := visibilityOf(r.Context())
	res, err := s.search.Search(r.Context(), search.Request{
		Raw:        q.Get("q"),
		VehicleID:  vehicleID,
		VehicleIDs: visibleVehicles(r),
		Kinds:      kinds,
		Limit:      limit,
		Visibility: search.Visibility{
			ServiceLogs: vis.serviceLogs,
			Repairs:     vis.repairs,
			Accessories: vis.accessories,
			Notes:       vis.notes,
			VehicleIDs:  vis.vehicleIDs,
			Library:     currentUser(r).Access.Can(auth.PermLibraryView),
		},
	})
	if err != nil {
		return err
	}

	items := make([]searchHitJSON, 0, len(res.Items))
	for _, hit := range res.Items {
		var ref *searchVehicleRefJSON
		if hit.Vehicle != nil {
			ref = &searchVehicleRefJSON{ID: hit.Vehicle.ID, Name: hit.Vehicle.Name}
		}
		items = append(items, searchHitJSON{
			Kind:         string(hit.Kind),
			ID:           hit.ID,
			Vehicle:      ref,
			Date:         hit.Date,
			Title:        hit.Title,
			MatchedField: hit.MatchedField,
			Excerpt:      hit.Excerpt,
			Page:         hit.Page,
		})
	}
	writeJSON(w, http.StatusOK, searchResponseJSON{
		Query:     res.Query,
		Items:     items,
		Truncated: res.Truncated,
	})
	return nil
}
