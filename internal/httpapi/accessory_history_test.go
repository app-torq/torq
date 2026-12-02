package httpapi

import (
	"net/http"
	"strings"
	"testing"

	"github.com/app-torq/torq/internal/auth"
)

// Accessories in the history (#79).

func TestAccessoryRefundAndRemovalReading(t *testing.T) {
	e := newEnv(t)
	c := e.admin()
	v := createVehicle(t, c, 80000)
	base := "/vehicles/" + itoa(v.ID) + "/accessories"
	var out struct {
		Accessory accessoryJSON `json:"accessory"`
	}
	fitted := map[string]any{"name": "Roof rack", "installed_on": "2026-03-01", "part_cost_cents": 30000, "installation_cost_cents": 2000}

	// What happened at removal needs the removal date.
	for _, field := range []map[string]any{{"refund_cents": 100}, {"removed_odometer_km": 90000}} {
		body := map[string]any{}
		for k, v := range fitted {
			body[k] = v
		}
		for k, v := range field {
			body[k] = v
		}
		if code := c.errorCode(http.MethodPost, base, body, http.StatusUnprocessableEntity); code != "validation.failed" {
			t.Fatalf("%v without removed_on: %q", field, code)
		}
	}
	c.call(http.MethodPost, base, fitted, http.StatusCreated, &out)
	path := "/accessories/" + itoa(out.Accessory.ID)
	removed := map[string]any{"name": "Roof rack", "installed_on": "2026-03-01", "part_cost_cents": 30000, "installation_cost_cents": 2000,
		"removed_on": "2026-10-01", "removed_odometer_km": 91000, "refund_cents": 15000}
	c.call(http.MethodPut, path, removed, http.StatusOK, &out)
	if a := out.Accessory; a.RefundCents == nil || *a.RefundCents != 15000 || a.RemovedOdometerKm == nil || *a.RemovedOdometerKm != 91000 {
		t.Fatalf("removal %+v", a)
	}
	if code := c.errorCode(http.MethodPut, path, map[string]any{"name": "Roof rack", "installed_on": "2026-03-01", "removed_on": "2026-10-01", "refund_cents": -1}, http.StatusUnprocessableEntity); code != "validation.failed" {
		t.Fatalf("negative refund %q", code)
	}

	// An older client leaves the new fields out: they are kept.
	c.call(http.MethodPut, path, map[string]any{"name": "Roof rack (black)", "installed_on": "2026-03-01", "removed_on": "2026-10-01",
		"part_cost_cents": 30000, "installation_cost_cents": 2000}, http.StatusOK, &out)
	if a := out.Accessory; a.RefundCents == nil || *a.RefundCents != 15000 || a.RemovedOdometerKm == nil {
		t.Fatalf("older client cleared the removal: %+v", a)
	}
	// Clearing the removal date while the refund is kept is refused.
	if code := c.errorCode(http.MethodPut, path, map[string]any{"name": "Roof rack", "installed_on": "2026-03-01", "removed_on": nil}, http.StatusUnprocessableEntity); code != "validation.failed" {
		t.Fatalf("refund without removal %q", code)
	}
	// null clears.
	c.call(http.MethodPut, path, map[string]any{"name": "Roof rack", "installed_on": "2026-03-01", "removed_on": nil,
		"refund_cents": nil, "removed_odometer_km": nil, "removed_hours": nil}, http.StatusOK, &out)
	if a := out.Accessory; a.RefundCents != nil || a.RemovedOdometerKm != nil || a.RemovedOn != nil {
		t.Fatalf("not cleared %+v", a)
	}
}

func TestAccessoriesInTimelineAndCosts(t *testing.T) {
	e := newEnv(t)
	c := e.admin()
	v := createVehicle(t, c, 80000)
	var out struct {
		Accessory accessoryJSON `json:"accessory"`
	}
	c.call(http.MethodPost, "/vehicles/"+itoa(v.ID)+"/accessories", map[string]any{
		"name": "Roof rack", "installed_on": "2026-03-01", "installed_odometer_km": 82000, "part_cost_cents": 30000, "installation_cost_cents": 2000,
		"removed_on": "2026-10-01", "removed_odometer_km": 91000, "refund_cents": 15000,
	}, http.StatusCreated, &out)
	c.call(http.MethodPost, "/vehicles/"+itoa(v.ID)+"/accessories", map[string]any{"name": "Winch", "installed_on": "2026-05-01"}, http.StatusCreated, nil)

	var tl listResponse[timelineJSON]
	c.call(http.MethodGet, "/vehicles/"+itoa(v.ID)+"/timeline", nil, http.StatusOK, &tl)
	var got []string
	for _, it := range tl.Items {
		got = append(got, it.Kind+":"+it.Title+":"+it.Date)
	}
	want := "accessory_removed:Roof rack:2026-10-01 accessory_installed:Winch:2026-05-01 accessory_installed:Roof rack:2026-03-01"
	if strings.Join(got, " ") != want || tl.Total != 3 {
		t.Fatalf("timeline %v", got)
	}
	if r := tl.Items[0]; r.TotalCents != -15000 || r.OdometerKm != 91000 || !r.OdometerRecorded || r.ID != out.Accessory.ID {
		t.Fatalf("removal entry %+v", r)
	}
	if f := tl.Items[2]; f.TotalCents != 32000 || f.OdometerKm != 82000 {
		t.Fatalf("fitted entry %+v", f)
	}
	if w := tl.Items[1]; w.OdometerRecorded {
		t.Fatalf("winch has no reading: %+v", w)
	}
	// The date range applies to each entry.
	c.call(http.MethodGet, "/vehicles/"+itoa(v.ID)+"/timeline?from=2026-09-01", nil, http.StatusOK, &tl)
	if tl.Total != 1 || tl.Items[0].Kind != "accessory_removed" {
		t.Fatalf("range %+v", tl.Items)
	}

	type report struct {
		TotalCents            int64            `json:"total_cents"`
		BySource              map[string]int64 `json:"by_source"`
		AccessoryRefundsCents int64            `json:"accessory_refunds_cents"`
	}
	costs := func(from, to string) report {
		var r report
		c.call(http.MethodGet, "/reports/costs?vehicle_id="+itoa(v.ID)+"&from="+from+"&to="+to, nil, http.StatusOK, &r)
		return r
	}
	if r := costs("2026-01-01", "2026-12-31"); r.TotalCents != 17000 || r.BySource["accessories_cents"] != 17000 || r.AccessoryRefundsCents != 15000 {
		t.Fatalf("year %+v", r)
	}
	if r := costs("2026-10-01", "2026-10-31"); r.TotalCents != -15000 || r.AccessoryRefundsCents != 15000 {
		t.Fatalf("october %+v", r)
	}
	if r := costs("2026-03-01", "2026-03-31"); r.TotalCents != 32000 || r.AccessoryRefundsCents != 0 {
		t.Fatalf("march %+v", r)
	}

	// Exports: the JSON has the refund, the CSV a removal row, the PDF the line.
	var h struct {
		Accessories []struct {
			Name              string `json:"name"`
			RefundCents       *int64 `json:"refund_cents"`
			RemovedOdometerKm *int64 `json:"removed_odometer_km"`
		} `json:"accessories"`
	}
	c.call(http.MethodGet, "/vehicles/"+itoa(v.ID)+"/history", nil, http.StatusOK, &h)
	found := false
	for _, a := range h.Accessories {
		if a.Name == "Roof rack" {
			found = a.RefundCents != nil && *a.RefundCents == 15000 && a.RemovedOdometerKm != nil && *a.RemovedOdometerKm == 91000
		}
	}
	if !found {
		t.Fatalf("history JSON %+v", h.Accessories)
	}
	rec := c.do(http.MethodGet, "/vehicles/"+itoa(v.ID)+"/history?format=csv", nil)
	if body := rec.Body.String(); !strings.Contains(body, "accessory_removal,2026-10-01,91000,Roof rack") || !strings.Contains(body, "-150.00") {
		t.Fatalf("csv:\n%s", body)
	}
	if text := pdfText(t, c.do(http.MethodGet, "/vehicles/"+itoa(v.ID)+"/history?format=pdf", nil)); !strings.Contains(text, "received back") || !strings.Contains(text, "received back €150.00") {
		t.Fatalf("pdf:\n%s", text)
	}
}

func TestAccessoryTimelineFollowsRole(t *testing.T) {
	e := newEnv(t)
	adm := e.admin()
	v := createVehicle(t, adm, 80000)
	adm.call(http.MethodPost, "/vehicles/"+itoa(v.ID)+"/accessories", map[string]any{
		"name": "Roof rack", "installed_on": "2026-03-01", "part_cost_cents": 30000, "removed_on": "2026-10-01", "refund_cents": 15000,
	}, http.StatusCreated, nil)
	timeline := func(c *client) []timelineJSON {
		var tl listResponse[timelineJSON]
		c.call(http.MethodGet, "/vehicles/"+itoa(v.ID)+"/timeline", nil, http.StatusOK, &tl)
		return tl.Items
	}
	if len(timeline(adm)) != 2 {
		t.Fatal("admin misses the accessory")
	}
	none := roleUser(t, e, adm, "NoAccessories", without(auth.PermAccessoriesView, auth.PermAccessoriesWrite, auth.PermAccessoriesDelete))
	if items := timeline(none); len(items) != 0 {
		t.Fatalf("hidden accessories in the timeline: %+v", items)
	}
	noCosts := roleUser(t, e, adm, "NoCosts", without(auth.PermCostsView))
	items := timeline(noCosts)
	if len(items) != 2 || items[0].TotalCents != 0 || items[1].TotalCents != 0 {
		t.Fatalf("amounts without costs.view: %+v", items)
	}
	// Saving without costs.view keeps the refund.
	var out struct {
		Accessory accessoryJSON `json:"accessory"`
	}
	var list struct {
		Items []accessoryJSON `json:"items"`
	}
	adm.call(http.MethodGet, "/vehicles/"+itoa(v.ID)+"/accessories", nil, http.StatusOK, &list)
	noCosts.call(http.MethodPut, "/accessories/"+itoa(list.Items[0].ID), map[string]any{"name": "Rack", "installed_on": "2026-03-01",
		"removed_on": "2026-10-01", "refund_cents": 1}, http.StatusOK, &out)
	adm.call(http.MethodGet, "/accessories/"+itoa(list.Items[0].ID), nil, http.StatusOK, &out)
	if out.Accessory.RefundCents == nil || *out.Accessory.RefundCents != 15000 {
		t.Fatalf("refund changed without costs.view: %+v", out.Accessory.RefundCents)
	}
}
