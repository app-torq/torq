package httpapi

import (
	"net/http"

	"github.com/app-torq/torq/internal/store"
	"github.com/app-torq/torq/internal/vehicles"
)

// saleJSON is a sold vehicle's sale (#188, API level 40). PriceCents is
// nil when no price was given or the caller can't see costs.
type saleJSON struct {
	SoldOn     string `json:"sold_on"`
	OdometerKm *int64 `json:"odometer_km"`
	PriceCents *int64 `json:"price_cents"`
}

func toSaleJSON(v store.Vehicle) *saleJSON {
	if !v.SoldOn.Valid {
		return nil
	}
	return &saleJSON{SoldOn: v.SoldOn.String, OdometerKm: intPtr(v.SoldOdometerKm), PriceCents: intPtr(v.SalePriceCents)}
}

// putVehicleSale marks a vehicle as sold or corrects its sale. Callers who
// can't see costs keep the stored price.
func (s *Server) putVehicleSale(w http.ResponseWriter, r *http.Request) error {
	id, err := s.pathVehicle(r)
	if err != nil {
		return err
	}
	var in struct {
		SoldOn           string `json:"sold_on"`
		OdometerKm       *int64 `json:"odometer_km"`
		PriceCents       *int64 `json:"price_cents"`
		ConfirmLargeJump bool   `json:"confirm_large_jump"`
	}
	if err := decodeJSON(w, r, &in); err != nil {
		return err
	}
	v, err := s.vehicles.MarkSold(r.Context(), id, vehicles.SaleInput{
		SoldOn: in.SoldOn, OdometerKm: in.OdometerKm, PriceCents: in.PriceCents,
		KeepPrice: !visibilityOf(r.Context()).costs, ConfirmLargeJump: in.ConfirmLargeJump,
	})
	if err != nil {
		return err
	}
	out, err := s.vehicleOut(r.Context(), v)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"vehicle": out})
	return nil
}
