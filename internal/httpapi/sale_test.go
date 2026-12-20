package httpapi

import (
	"net/http"
	"strings"
	"testing"

	"github.com/app-torq/torq/internal/auth"
)

// saleErr decodes a validation error with its fields and params.
type saleErr struct {
	Error struct {
		Code   string            `json:"code"`
		Fields map[string]string `json:"fields"`
		Params map[string]any    `json:"params"`
	} `json:"error"`
}

// TestVehicleSale covers marking a vehicle as sold (#188): it is archived
// with its sale, the sale odometer becomes a reading, reminders and the
// share link stop, costs stay in the reports, and restoring clears the sale.
func TestVehicleSale(t *testing.T) {
	e := newEnv(t)
	c := e.admin()
	id := sharedVehicle(t, e, c)
	base := "/vehicles/" + itoa(id)
	var sh shareResp
	c.call(http.MethodPut, base+"/share", map[string]any{}, http.StatusCreated, &sh)

	// Overdue reminder first: the oil change was due at 227,000 km.
	var v vehicleResp
	c.call(http.MethodPost, base+"/odometer", map[string]any{"odometer_km": 228000}, http.StatusOK, nil)
	c.call(http.MethodGet, base, nil, http.StatusOK, &v)
	if v.Vehicle.ReminderCounts.Overdue != 1 || v.Vehicle.Sale != nil {
		t.Fatalf("before sale: %+v", v.Vehicle)
	}

	for _, tc := range []struct {
		body        map[string]any
		field, code string
	}{
		{map[string]any{"odometer_km": 228000}, "sold_on", "validation.required"},
		{map[string]any{"sold_on": "18.12.2026", "odometer_km": 228000}, "sold_on", "validation.date"},
		{map[string]any{"sold_on": "2026-10-31", "odometer_km": 228000}, "sold_on", "validation.future_date"},
		{map[string]any{"sold_on": "2026-10-30"}, "odometer_km", "validation.required"},
		{map[string]any{"sold_on": "2026-10-30", "odometer_km": -1}, "odometer_km", "validation.non_negative"},
		{map[string]any{"sold_on": "2026-10-30", "odometer_km": 227999}, "odometer_km", "vehicle.sale_odometer_below_current"},
		{map[string]any{"sold_on": "2026-10-30", "odometer_km": 228000, "price_cents": -1}, "price_cents", "validation.non_negative"},
	} {
		var out saleErr
		c.call(http.MethodPut, base+"/sale", tc.body, http.StatusUnprocessableEntity, &out)
		if out.Error.Code != "validation.failed" || out.Error.Fields[tc.field] != tc.code {
			t.Errorf("%v: %+v", tc.body, out.Error)
		}
		if tc.code == "vehicle.sale_odometer_below_current" && out.Error.Params["current_km"] != float64(228000) {
			t.Errorf("params %+v", out.Error.Params)
		}
	}

	if code := c.errorCode(http.MethodPut, base+"/sale", map[string]any{"sold_on": "2026-10-30", "odometer_km": 500000}, http.StatusConflict); code != "odometer.large_jump_requires_confirmation" {
		t.Fatalf("large jump: %s", code)
	}
	c.call(http.MethodGet, base, nil, http.StatusOK, &v)
	if v.Vehicle.Archived || v.Vehicle.Sale != nil || v.Vehicle.CurrentOdometerKm != 228000 {
		t.Fatalf("refused sale changed the vehicle: %+v", v.Vehicle)
	}

	c.call(http.MethodPut, base+"/sale", map[string]any{"sold_on": "2026-10-30", "odometer_km": 228500, "price_cents": 650000}, http.StatusOK, &v)
	s := v.Vehicle.Sale
	if !v.Vehicle.Archived || s == nil || s.SoldOn != "2026-10-30" || s.OdometerKm == nil || *s.OdometerKm != 228500 ||
		s.PriceCents == nil || *s.PriceCents != 650000 || v.Vehicle.CurrentOdometerKm != 228500 || v.Vehicle.ReminderCounts.Overdue != 0 {
		t.Fatalf("sold: %+v %+v", v.Vehicle, s)
	}
	var readings struct {
		Items []struct {
			ReadingDate string `json:"reading_date"`
			OdometerKm  int64  `json:"odometer_km"`
		} `json:"items"`
	}
	c.call(http.MethodGet, base+"/odometer-readings", nil, http.StatusOK, &readings)
	if len(readings.Items) == 0 || readings.Items[0].OdometerKm != 228500 || readings.Items[0].ReadingDate != "2026-10-30" {
		t.Fatalf("readings %+v", readings.Items)
	}

	// Archived: off the active list, share link off, costs still reported.
	var list listResponse[vehicleJSON]
	c.call(http.MethodGet, "/vehicles", nil, http.StatusOK, &list)
	if len(list.Items) != 0 {
		t.Fatalf("sold vehicle listed as active: %+v", list.Items)
	}
	c.call(http.MethodGet, "/vehicles?archived=true", nil, http.StatusOK, &list)
	if len(list.Items) != 1 || list.Items[0].Sale == nil {
		t.Fatalf("archived list: %+v", list.Items)
	}
	if rec := publicGet(e, "192.0.2.1", sh.Share.Token, ""); rec.Code != http.StatusNotFound {
		t.Fatalf("share link of a sold vehicle: %d", rec.Code)
	}
	var rep struct {
		TotalCents int64 `json:"total_cents"`
	}
	c.call(http.MethodGet, "/reports/costs?vehicle_id="+itoa(id)+"&from=2026-01-01&to=2026-12-31", nil, http.StatusOK, &rep)
	if rep.TotalCents != 8765 {
		t.Fatalf("cost report %+v", rep)
	}

	// The history export never carries the sale.
	rec := c.do(http.MethodGet, base+"/history?format=json&download=0", nil)
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "sold_on") || strings.Contains(rec.Body.String(), "650000") {
		t.Fatalf("history export %d: %s", rec.Code, rec.Body)
	}

	// Correction with the unchanged odometer.
	c.call(http.MethodPut, base+"/sale", map[string]any{"sold_on": "2026-10-29", "odometer_km": 228500}, http.StatusOK, &v)
	if s := v.Vehicle.Sale; s == nil || s.SoldOn != "2026-10-29" || s.PriceCents != nil || !v.Vehicle.Archived {
		t.Fatalf("corrected: %+v", v.Vehicle.Sale)
	}

	c.call(http.MethodPost, base+"/unarchive", nil, http.StatusOK, &v)
	if v.Vehicle.Archived || v.Vehicle.Sale != nil || v.Vehicle.CurrentOdometerKm != 228500 || v.Vehicle.ReminderCounts.Overdue != 1 {
		t.Fatalf("restored: %+v", v.Vehicle)
	}
}

// TestVehicleSaleArchivedAndHoursOnly: an archived vehicle gains the sale and
// stays archived; a vehicle without odometer needs no sale odometer.
func TestVehicleSaleArchivedAndHoursOnly(t *testing.T) {
	e := newEnv(t)
	c := e.admin()
	tractor := createTractor(t, c, 1250)
	base := "/vehicles/" + itoa(tractor.ID)
	c.call(http.MethodPost, base+"/archive", nil, http.StatusOK, nil)
	var v vehicleResp
	c.call(http.MethodPut, base+"/sale", map[string]any{"sold_on": "2026-10-01"}, http.StatusOK, &v)
	if !v.Vehicle.Archived || v.Vehicle.Sale == nil || v.Vehicle.Sale.OdometerKm != nil || v.Vehicle.Sale.PriceCents != nil {
		t.Fatalf("tractor sale: %+v", v.Vehicle.Sale)
	}
	// Archiving again keeps the sale.
	c.call(http.MethodPost, base+"/archive", nil, http.StatusOK, &v)
	if v.Vehicle.Sale == nil {
		t.Fatal("archive cleared the sale")
	}
}

// TestVehicleSaleFollowsTheRole: without costs.view the price is hidden and
// can't be changed; without vehicles.edit the sale is refused.
func TestVehicleSaleFollowsTheRole(t *testing.T) {
	e := newEnv(t)
	adm := e.admin()
	v := createVehicle(t, adm, 1000)
	base := "/vehicles/" + itoa(v.ID)
	adm.call(http.MethodPut, base+"/sale", map[string]any{"sold_on": "2026-10-01", "odometer_km": 1000, "price_cents": 120000}, http.StatusOK, nil)

	blind := roleUser(t, e, adm, "Blind", without(auth.PermCostsView))
	var got vehicleResp
	blind.call(http.MethodGet, base, nil, http.StatusOK, &got)
	if got.Vehicle.Sale == nil || got.Vehicle.Sale.PriceCents != nil || got.Vehicle.Sale.SoldOn != "2026-10-01" {
		t.Fatalf("sale without costs.view: %+v", got.Vehicle.Sale)
	}
	blind.call(http.MethodPut, base+"/sale", map[string]any{"sold_on": "2026-10-02", "odometer_km": 1000, "price_cents": 1}, http.StatusOK, &got)
	if got.Vehicle.Sale == nil || got.Vehicle.Sale.PriceCents != nil {
		t.Fatalf("response without costs.view: %+v", got.Vehicle.Sale)
	}
	adm.call(http.MethodGet, base, nil, http.StatusOK, &got)
	if s := got.Vehicle.Sale; s == nil || s.SoldOn != "2026-10-02" || s.PriceCents == nil || *s.PriceCents != 120000 {
		t.Fatalf("price changed without costs.view: %+v", s)
	}

	looker := roleUser(t, e, adm, "Looker", without(auth.PermVehiclesEdit))
	if code := looker.errorCode(http.MethodPut, base+"/sale", map[string]any{"sold_on": "2026-10-03", "odometer_km": 1000}, http.StatusForbidden); code != "auth.forbidden" {
		t.Fatalf("sale without vehicles.edit: %s", code)
	}
}
