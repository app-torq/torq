package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/app-torq/torq/internal/auth"
)

type accessoryResp struct {
	Accessory accessoryJSON `json:"accessory"`
}

type accessoryList struct {
	Items      []accessoryJSON `json:"items"`
	TotalCents int64           `json:"total_cents"`
}

func TestAccessories(t *testing.T) {
	e := newEnv(t)
	adm := e.admin()
	v := createVehicle(t, adm, 84000)
	base := "/vehicles/" + itoa(v.ID) + "/accessories"

	var list accessoryList
	adm.call(http.MethodGet, base, nil, http.StatusOK, &list)
	if len(list.Items) != 0 || list.TotalCents != 0 {
		t.Fatalf("empty list %+v", list)
	}

	var tow accessoryResp
	adm.call(http.MethodPost, base, map[string]any{
		"name": "Anhängerkupplung", "manufacturer": "Westfalia", "model": "Detachable", "part_number": "305-123",
		"supplier": "Autohaus Nord", "purchased_on": "2026-03-01", "installed_on": "2026-03-15", "warranty_until": "2028-03-15",
		"installed_odometer_km": 84000, "part_cost_cents": 45000, "installation_cost_cents": 20000, "notes": "Wiring kit 13-pin",
	}, http.StatusCreated, &tow)
	a := tow.Accessory
	if a.TotalCents != 65000 || a.WarrantyExpired || a.InstalledOdometerKm == nil || *a.InstalledOdometerKm != 84000 {
		t.Fatalf("created %+v", a)
	}
	var wheels accessoryResp
	adm.call(http.MethodPost, base, map[string]any{
		"name": "Winter wheels", "installed_on": "2025-04-01", "removed_on": "2026-10-01", "warranty_until": "2026-01-01", "part_cost_cents": 80000,
	}, http.StatusCreated, &wheels)
	if !wheels.Accessory.WarrantyExpired {
		t.Fatal("past warranty not marked expired")
	}

	adm.call(http.MethodGet, base, nil, http.StatusOK, &list)
	if len(list.Items) != 2 || list.Items[0].ID != a.ID || list.TotalCents != 145000 || list.Items[0].Attachments != nil {
		t.Fatalf("list %+v", list)
	}

	// Files: upload, list on the accessory, serve, removed with the accessory.
	path := "/accessories/" + itoa(a.ID)
	rec := adm.upload(path+"/attachments", "invoice.pdf", testPDF, "Invoice")
	if rec.Code != http.StatusCreated {
		t.Fatalf("upload %d %s", rec.Code, rec.Body)
	}
	var up struct {
		Attachment attachmentJSON `json:"attachment"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &up); err != nil {
		t.Fatal(err)
	}
	var got accessoryResp
	adm.call(http.MethodGet, path, nil, http.StatusOK, &got)
	if len(got.Accessory.Attachments) != 1 || got.Accessory.Attachments[0].Caption != "Invoice" {
		t.Fatalf("attachments %+v", got.Accessory.Attachments)
	}
	if rec := adm.do(http.MethodGet, up.Attachment.URL[len("/api/v1"):], nil); rec.Code != http.StatusOK {
		t.Fatalf("serve %d", rec.Code)
	}

	// Replace: everything sent counts; removing the date order is refused.
	adm.call(http.MethodPut, path, map[string]any{"name": "Tow bar", "installed_on": "2026-03-15", "removed_on": "2026-11-01"}, http.StatusUnprocessableEntity, nil)
	adm.call(http.MethodPut, path, map[string]any{"name": "Tow bar", "installed_on": "2026-03-15", "part_cost_cents": 50000}, http.StatusOK, &got)
	if got.Accessory.Name != "Tow bar" || got.Accessory.Manufacturer != "" || got.Accessory.TotalCents != 50000 || len(got.Accessory.Attachments) != 1 {
		t.Fatalf("replaced %+v", got.Accessory)
	}

	var bad struct {
		Error struct {
			Fields map[string]string `json:"fields"`
		} `json:"error"`
	}
	adm.call(http.MethodPost, base, map[string]any{"name": "", "installed_on": "2026-05-01", "removed_on": "2026-04-01", "installation_cost_cents": -1}, http.StatusUnprocessableEntity, &bad)
	if bad.Error.Fields["name"] != "validation.required" || bad.Error.Fields["removed_on"] != "validation.range" ||
		bad.Error.Fields["installation_cost_cents"] != "validation.non_negative" {
		t.Fatalf("fields %v", bad.Error.Fields)
	}

	adm.call(http.MethodDelete, path, nil, http.StatusNoContent, nil)
	adm.call(http.MethodGet, path, nil, http.StatusNotFound, nil)
	adm.call(http.MethodGet, up.Attachment.URL[len("/api/v1"):], nil, http.StatusNotFound, nil)

	// Deleting the vehicle deletes its accessories.
	adm.call(http.MethodDelete, "/vehicles/"+itoa(v.ID), map[string]any{"confirm_name": "Mercedes-Benz C 220 CDI"}, http.StatusNoContent, nil)
	adm.call(http.MethodGet, "/accessories/"+itoa(wheels.Accessory.ID), nil, http.StatusNotFound, nil)
}

func TestAccessoryHours(t *testing.T) {
	e := newEnv(t)
	adm := e.admin()
	var v vehicleResp
	adm.call(http.MethodPost, "/vehicles", map[string]any{
		"make": "Yamaha", "model": "F25", "has_odometer": false, "hour_meters": []map[string]any{{"name": "Engine", "hours": 120}},
	}, http.StatusCreated, &v)
	if len(v.Vehicle.HourMeters) != 1 {
		t.Fatalf("vehicle %+v", v.Vehicle)
	}
	meter := v.Vehicle.HourMeters[0].ID
	var got accessoryResp
	adm.call(http.MethodPost, "/vehicles/"+itoa(v.Vehicle.ID)+"/accessories", map[string]any{
		"name": "Trim tab", "installed_on": "2026-06-01", "installed_odometer_km": 300,
		"installed_hours": map[string]any{"hour_meter_id": meter, "hours": 115.5},
	}, http.StatusCreated, &got)
	if got.Accessory.InstalledOdometerKm != nil || got.Accessory.InstalledHours == nil || got.Accessory.InstalledHours.Hours != 115.5 {
		t.Fatalf("readings %+v", got.Accessory)
	}
	// After the meter is deleted, the hours are no longer shown (a vehicle
	// with an odometer can lose its meter).
	car := createVehicle(t, adm, 1000)
	var m struct {
		HourMeter hourMeterJSON `json:"hour_meter"`
	}
	adm.call(http.MethodPost, "/vehicles/"+itoa(car.ID)+"/hour-meters", map[string]any{"name": "Aux", "hours": 10}, http.StatusCreated, &m)
	adm.call(http.MethodPost, "/vehicles/"+itoa(car.ID)+"/accessories", map[string]any{
		"name": "Crane", "installed_on": "2026-06-01", "installed_hours": map[string]any{"hour_meter_id": m.HourMeter.ID, "hours": 9},
	}, http.StatusCreated, &got)
	if got.Accessory.InstalledHours == nil {
		t.Fatal("hours not stored")
	}
	adm.call(http.MethodDelete, "/hour-meters/"+itoa(m.HourMeter.ID), nil, http.StatusNoContent, nil)
	adm.call(http.MethodGet, "/accessories/"+itoa(got.Accessory.ID), nil, http.StatusOK, &got)
	if got.Accessory.InstalledHours != nil {
		t.Fatalf("hours of a deleted meter %+v", got.Accessory.InstalledHours)
	}
}

// TestAccessoriesFollowTheRole: costs, notes and files follow their "see"
// permissions, and a role that can't change something is refused.
func TestAccessoriesFollowTheRole(t *testing.T) {
	e, adm, _, _, _, a, _ := accessUsers(t)
	path := "/accessories/" + itoa(a.accessory)
	list := "/vehicles/" + itoa(a.vehicle) + "/accessories"

	blind := roleUser(t, e, adm, "Blind", without(auth.PermCostsView, auth.PermNotesView, auth.PermAttachmentsView))
	var got accessoryResp
	blind.call(http.MethodGet, path, nil, http.StatusOK, &got)
	if got.Accessory.PartCostCents != nil || got.Accessory.TotalCents != 0 || got.Accessory.Notes != "" || len(got.Accessory.Attachments) != 0 {
		t.Fatalf("hidden values shown %+v", got.Accessory)
	}
	var l accessoryList
	blind.call(http.MethodGet, list, nil, http.StatusOK, &l)
	if l.TotalCents != 0 || l.Items[0].PartCostCents != nil {
		t.Fatalf("hidden total %+v", l)
	}
	// Saving keeps what the role doesn't see.
	blind.call(http.MethodPut, path, map[string]any{"name": "Alpha tow bar v2", "installed_on": "2026-09-01", "part_cost_cents": 1, "notes": "x"}, http.StatusOK, nil)
	adm.call(http.MethodGet, path, nil, http.StatusOK, &got)
	if got.Accessory.Name != "Alpha tow bar v2" || *got.Accessory.PartCostCents != 45000 || got.Accessory.Notes != "Alpha accessory notes" {
		t.Fatalf("hidden values changed %+v", got.Accessory)
	}
	if rec := blind.upload(path+"/attachments", "x.pdf", testPDF, ""); rec.Code != http.StatusForbidden {
		t.Fatalf("upload without attachments.view: %d", rec.Code)
	}
	if rec := blind.do(http.MethodGet, "/attachments/"+itoa(a.accessoryFile), nil); rec.Code != http.StatusForbidden {
		t.Fatalf("file without attachments.view: %d", rec.Code)
	}

	looker := roleUser(t, e, adm, "Looker", without(auth.PermAccessoriesWrite, auth.PermAccessoriesDelete))
	looker.call(http.MethodGet, path, nil, http.StatusOK, nil)
	for _, c := range []struct{ method, path string }{{http.MethodPut, path}, {http.MethodDelete, path}, {http.MethodPost, list}} {
		if code := looker.errorCode(c.method, c.path, map[string]any{"name": "x", "installed_on": "2026-01-01"}, http.StatusForbidden); code != "auth.forbidden" {
			t.Errorf("%s %s as looker: %s", c.method, c.path, code)
		}
	}
	if code := looker.errorCode(http.MethodDelete, "/attachments/"+itoa(a.accessoryFile), nil, http.StatusForbidden); code != "auth.forbidden" {
		t.Errorf("delete file as looker: %s", code)
	}

	none := roleUser(t, e, adm, "NoAccessories", without(auth.PermAccessoriesView, auth.PermAccessoriesWrite, auth.PermAccessoriesDelete))
	if rec := none.do(http.MethodGet, list, nil); rec.Code != http.StatusForbidden || strings.Contains(rec.Body.String(), "tow bar") {
		t.Fatalf("list without accessories.view: %d %s", rec.Code, rec.Body)
	}
}

// TestAllAccessories: the garage-wide list (#120) covers every visible
// vehicle, narrows to one with vehicle_id and follows the role.
func TestAllAccessories(t *testing.T) {
	e, adm, _, viewOnly, _, a, b := accessUsers(t)

	var l accessoryList
	adm.call(http.MethodGet, "/accessories", nil, http.StatusOK, &l)
	if len(l.Items) != 2 || l.TotalCents != 90000 {
		t.Fatalf("all accessories %+v", l)
	}
	adm.call(http.MethodGet, "/accessories?vehicle_id="+itoa(b.vehicle), nil, http.StatusOK, &l)
	if len(l.Items) != 1 || l.Items[0].ID != b.accessory || l.TotalCents != 45000 {
		t.Fatalf("vehicle B only %+v", l)
	}
	adm.call(http.MethodGet, "/accessories?vehicle_id=x", nil, http.StatusBadRequest, nil)

	// A user restricted to vehicle A sees only its accessory; asking for B
	// gives an empty list.
	viewOnly.call(http.MethodGet, "/accessories", nil, http.StatusOK, &l)
	if len(l.Items) != 1 || l.Items[0].ID != a.accessory {
		t.Fatalf("restricted list %+v", l)
	}
	viewOnly.call(http.MethodGet, "/accessories?vehicle_id="+itoa(b.vehicle), nil, http.StatusOK, &l)
	if len(l.Items) != 0 || l.TotalCents != 0 {
		t.Fatalf("hidden vehicle listed %+v", l)
	}

	blind := roleUser(t, e, adm, "Blind", without(auth.PermCostsView, auth.PermNotesView))
	blind.call(http.MethodGet, "/accessories", nil, http.StatusOK, &l)
	if len(l.Items) != 2 || l.TotalCents != 0 || l.Items[0].PartCostCents != nil || l.Items[0].TotalCents != 0 || l.Items[0].Notes != "" {
		t.Fatalf("hidden values shown %+v", l)
	}

	none := roleUser(t, e, adm, "NoAccessories", without(auth.PermAccessoriesView, auth.PermAccessoriesWrite, auth.PermAccessoriesDelete))
	if code := none.errorCode(http.MethodGet, "/accessories", nil, http.StatusForbidden); code != "auth.forbidden" {
		t.Fatalf("list without accessories.view: %s", code)
	}
}

// TestAccessoriesInReportsAndExports: the cost report, the history export
// and the public link include accessories as described in #56.
func TestAccessoriesInReportsAndExports(t *testing.T) {
	e := newEnv(t)
	adm := e.admin()
	v := createVehicle(t, adm, 84000)
	base := "/vehicles/" + itoa(v.ID)
	adm.call(http.MethodPost, base+"/accessories", map[string]any{
		"name": "Anhängerkupplung", "manufacturer": "Westfalia", "part_number": "305-123", "supplier": "Autohaus Nord",
		"purchased_on": "2026-03-01", "installed_on": "2026-03-15", "installed_odometer_km": 84000,
		"part_cost_cents": 45000, "installation_cost_cents": 20000, "notes": "secret accessory note",
	}, http.StatusCreated, nil)
	// Bought last year: outside the report's period.
	adm.call(http.MethodPost, base+"/accessories", map[string]any{
		"name": "Roof rack", "purchased_on": "2025-12-20", "installed_on": "2026-01-05", "part_cost_cents": 9900,
	}, http.StatusCreated, nil)

	var costs struct {
		TotalCents int64            `json:"total_cents"`
		BySource   map[string]int64 `json:"by_source"`
		ByCostType map[string]int64 `json:"by_cost_type"`
	}
	adm.call(http.MethodGet, "/reports/costs?vehicle_id="+itoa(v.ID)+"&from=2026-01-01&to=2026-12-31", nil, http.StatusOK, &costs)
	if costs.TotalCents != 65000 || costs.BySource["accessories_cents"] != 65000 || costs.ByCostType["parts_cents"] != 45000 || costs.ByCostType["other_cents"] != 20000 {
		t.Fatalf("costs %+v", costs)
	}

	rec := adm.do(http.MethodGet, base+"/history?format=json&download=0", nil)
	var h struct {
		Accessories []struct {
			Name       string `json:"name"`
			TotalCents *int64 `json:"total_cents"`
			Notes      string `json:"notes"`
		} `json:"accessories"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &h); err != nil {
		t.Fatal(err)
	}
	if len(h.Accessories) != 2 || h.Accessories[0].Name != "Anhängerkupplung" || *h.Accessories[0].TotalCents != 65000 || h.Accessories[0].Notes == "" {
		t.Fatalf("history %+v", h.Accessories)
	}
	rec = adm.do(http.MethodGet, base+"/history?format=json&download=0&include_costs=false", nil)
	if strings.Contains(rec.Body.String(), "65000") {
		t.Fatal("costs in an export without costs")
	}
	rec = adm.do(http.MethodGet, base+"/history?format=csv", nil)
	if !strings.Contains(rec.Body.String(), "accessory,2026-03-15,84000,Anhängerkupplung,,Westfalia,,,,305-123,,650.00,parts,installed") {
		t.Fatalf("csv lacks the accessory row:\n%s", rec.Body)
	}
	// A role without accessories.view gets none in its export.
	none := roleUser(t, e, adm, "NoAccessories", without(auth.PermAccessoriesView, auth.PermAccessoriesWrite, auth.PermAccessoriesDelete))
	if rec := none.do(http.MethodGet, base+"/history?format=json&download=0", nil); strings.Contains(rec.Body.String(), "Anhängerkupplung") {
		t.Fatal("accessories exported to a role that doesn't see them")
	}

	// Public link: off by default, then without money, supplier and notes.
	var share struct {
		Share shareJSON `json:"share"`
	}
	adm.call(http.MethodPut, base+"/share", map[string]any{"include_costs": true}, http.StatusCreated, &share)
	if share.Share.IncludeAccessories {
		t.Fatal("accessories included by default")
	}
	public := e.client()
	var pub struct {
		Accessories []map[string]any `json:"accessories"`
	}
	public.call(http.MethodGet, "/shared/"+share.Share.Token, nil, http.StatusOK, &pub)
	if len(pub.Accessories) != 0 {
		t.Fatalf("accessories shown while off: %v", pub.Accessories)
	}
	if code := none.errorCode(http.MethodPut, base+"/share", map[string]any{"include_accessories": true}, http.StatusForbidden); code != "auth.forbidden" {
		t.Fatalf("include without accessories.view: %s", code)
	}
	adm.call(http.MethodPut, base+"/share", map[string]any{"include_accessories": true}, http.StatusOK, &share)
	if !share.Share.IncludeAccessories || !share.Share.IncludeCosts {
		t.Fatalf("share options %+v", share.Share)
	}
	rec = public.do(http.MethodGet, "/shared/"+share.Share.Token, nil)
	body := rec.Body.String()
	if err := json.Unmarshal(rec.Body.Bytes(), &pub); err != nil || len(pub.Accessories) != 2 || pub.Accessories[0]["part_number"] != "305-123" {
		t.Fatalf("public accessories %v %v", pub.Accessories, err)
	}
	for _, leak := range []string{"Autohaus Nord", "secret accessory note", "65000", "45000"} {
		if strings.Contains(body, leak) {
			t.Errorf("public record shows %q", leak)
		}
	}
}
