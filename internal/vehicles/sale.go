package vehicles

import (
	"context"
	"database/sql"

	"github.com/app-torq/torq/internal/apperr"
	"github.com/app-torq/torq/internal/clock"
	"github.com/app-torq/torq/internal/store"
)

// SaleInput marks a vehicle as sold or corrects its sale (#188).
type SaleInput struct {
	SoldOn     string
	OdometerKm *int64 // required when the vehicle has an odometer
	PriceCents *int64
	// KeepPrice keeps the stored price and ignores PriceCents, for callers
	// who can't see costs.
	KeepPrice        bool
	ConfirmLargeJump bool
}

// MarkSold records the sale and archives the vehicle unless it already is.
// A sale odometer above the current one is recorded as a reading on the sale
// date (same large-jump confirmation as QuickUpdate); a lower one is refused.
// Marking a sold vehicle again corrects the sale.
func (s *Service) MarkSold(ctx context.Context, id int64, in SaleInput) (store.Vehicle, error) {
	var v apperr.Validation
	if in.SoldOn == "" {
		v.Add("sold_on", "validation.required")
	} else if _, ok := ParseDate(in.SoldOn); !ok {
		v.Add("sold_on", "validation.date")
	} else {
		v.Check(in.SoldOn > s.Clock.Today(), "sold_on", "validation.future_date")
	}
	v.Check(in.OdometerKm != nil && *in.OdometerKm < 0, "odometer_km", "validation.non_negative")
	v.Check(!in.KeepPrice && in.PriceCents != nil && *in.PriceCents < 0, "price_cents", "validation.non_negative")
	if err := v.Err(); err != nil {
		return store.Vehicle{}, err
	}

	var out store.Vehicle
	err := s.DB.WithTx(ctx, func(tx *sql.Tx) error {
		q := store.New(tx)
		cur, err := Get(ctx, q, id)
		if err != nil {
			return err
		}
		if cur.HasOdometer != 0 {
			if in.OdometerKm == nil {
				v.Add("odometer_km", "validation.required")
				return v.Err()
			}
			if *in.OdometerKm < cur.CurrentOdometerKm {
				v.Add("odometer_km", "vehicle.sale_odometer_below_current")
				e, _ := apperr.As(v.Err())
				e.Params = map[string]any{"current_km": cur.CurrentOdometerKm}
				return e
			}
			if *in.OdometerKm > cur.CurrentOdometerKm {
				if err := s.setManualOdometer(ctx, q, cur, in.SoldOn, *in.OdometerKm, "", in.ConfirmLargeJump); err != nil {
					return err
				}
			}
		}
		price := cur.SalePriceCents
		if !in.KeepPrice {
			price = nullInt64(in.PriceCents)
		}
		if _, err := q.SetVehicleSale(ctx, store.SetVehicleSaleParams{
			SoldOn:         sql.NullString{String: in.SoldOn, Valid: true},
			SoldOdometerKm: nullInt64(in.OdometerKm),
			SalePriceCents: price,
			Now:            clock.Timestamp(s.Clock.Now()),
			ID:             id,
		}); err != nil {
			return err
		}
		if err := s.afterChange(ctx, tx, id); err != nil {
			return err
		}
		out, err = q.GetVehicle(ctx, id)
		return err
	})
	return out, err
}

func nullInt64(p *int64) sql.NullInt64 {
	if p == nil {
		return sql.NullInt64{}
	}
	return sql.NullInt64{Int64: *p, Valid: true}
}
