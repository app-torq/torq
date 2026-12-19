package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/app-torq/torq/internal/auth"
)

type tyreSpareWheelResp struct {
	SpareWheel *tyreSpareWheelJSON `json:"spare_wheel"`
}

func TestTyreSpareWheelCRUD(t *testing.T) {
	e := newEnv(t)
	adm := e.admin()
	v := createVehicle(t, adm, 50000)
	url := "/vehicles/" + itoa(v.ID) + "/spare-wheel"

	var got tyreSpareWheelResp
	adm.call(http.MethodGet, url, nil, http.StatusOK, &got)
	if got.SpareWheel != nil {
		t.Fatalf("spare before any = %+v", got.SpareWheel)
	}

	adm.call(http.MethodPut, url, map[string]any{
		"kind": "space_saver", "brand": " Continental ", "size": "T125/70 R17", "dot": "1219", "tread_mm": 4.5,
		"wheel_type": "steel", "wheel_size": "4Bx17 ET30", "location": "trunk", "pressure_bar": 4.2,
		"max_speed_kmh": 80, "purchase_date": "2025-04-01", "purchase_cost_cents": 15000,
		"last_checked_on": "2026-01-01", "notes": "under the floor",
	}, http.StatusCreated, &got)
	sp := got.SpareWheel
	if sp == nil || sp.VehicleID != v.ID || sp.Kind != "space_saver" || sp.Brand != "Continental" ||
		sp.MaxSpeedKmh == nil || *sp.MaxSpeedKmh != 80 || sp.Location == nil || *sp.Location != "trunk" ||
		sp.PurchaseCostCents == nil || *sp.PurchaseCostCents != 15000 || sp.Notes != "under the floor" {
		t.Fatalf("created spare = %+v", sp)
	}
	firstID := sp.ID

	adm.call(http.MethodPut, url, map[string]any{"kind": "full_size", "max_speed_kmh": 80, "wheel_type": "alloy"}, http.StatusOK, &got)
	sp = got.SpareWheel
	if sp == nil || sp.ID != firstID || sp.Kind != "full_size" || sp.MaxSpeedKmh != nil || sp.Brand != "" ||
		sp.Location != nil || sp.PurchaseCostCents != nil || sp.WheelType == nil || *sp.WheelType != "alloy" {
		t.Fatalf("replaced spare = %+v", sp)
	}

	adm.call(http.MethodGet, url, nil, http.StatusOK, &got)
	if got.SpareWheel == nil || got.SpareWheel.ID != firstID || got.SpareWheel.Kind != "full_size" {
		t.Fatalf("GET spare = %+v", got.SpareWheel)
	}

	if code := adm.errorCode(http.MethodPut, url, map[string]any{"kind": "donut"}, http.StatusUnprocessableEntity); code != "validation.failed" {
		t.Fatalf("bad kind: %q", code)
	}

	adm.call(http.MethodDelete, url, nil, http.StatusNoContent, nil)
	if code := adm.errorCode(http.MethodDelete, url, nil, http.StatusNotFound); code != "not_found" {
		t.Fatalf("second delete: %q", code)
	}
	adm.call(http.MethodGet, url, nil, http.StatusOK, &got)
	if got.SpareWheel != nil {
		t.Fatalf("spare after delete = %+v", got.SpareWheel)
	}

	if code := adm.errorCode(http.MethodGet, "/vehicles/99999/spare-wheel", nil, http.StatusNotFound); code != "not_found" {
		t.Fatalf("unknown vehicle: %q", code)
	}
}

func TestTyreSpareWheelPermissionsAndVisibility(t *testing.T) {
	e := newEnv(t)
	adm := e.admin()
	v := createVehicle(t, adm, 50000)
	url := "/vehicles/" + itoa(v.ID) + "/spare-wheel"
	adm.call(http.MethodPut, url, map[string]any{
		"kind": "none", "purchase_cost_cents": 2500, "notes": "repair kit",
	}, http.StatusCreated, nil)

	noView := roleUser(t, e, adm, "NoTyres", without(auth.PermTyresView, auth.PermTyresWrite, auth.PermTyresDelete))
	if code := noView.errorCode(http.MethodGet, url, nil, http.StatusForbidden); code != "auth.forbidden" {
		t.Fatalf("GET without tyres.view: %q", code)
	}

	readOnly := roleUser(t, e, adm, "TyreReader", without(auth.PermTyresWrite, auth.PermTyresDelete))
	readOnly.call(http.MethodGet, url, nil, http.StatusOK, nil)
	if code := readOnly.errorCode(http.MethodPut, url, map[string]any{"kind": "full_size"}, http.StatusForbidden); code != "auth.forbidden" {
		t.Fatalf("PUT without tyres.write: %q", code)
	}
	if code := readOnly.errorCode(http.MethodDelete, url, nil, http.StatusForbidden); code != "auth.forbidden" {
		t.Fatalf("DELETE without tyres.delete: %q", code)
	}

	var got tyreSpareWheelResp
	noCosts := roleUser(t, e, adm, "NoCosts", without(auth.PermCostsView))
	noCosts.call(http.MethodGet, url, nil, http.StatusOK, &got)
	if got.SpareWheel == nil || got.SpareWheel.PurchaseCostCents != nil || got.SpareWheel.Notes != "repair kit" {
		t.Fatalf("spare for noCosts = %+v", got.SpareWheel)
	}
	noCosts.call(http.MethodPut, url, map[string]any{"kind": "none", "purchase_cost_cents": 1, "notes": "repair kit"}, http.StatusOK, &got)
	if got.SpareWheel.PurchaseCostCents != nil {
		t.Fatalf("PUT response leaked cost: %v", *got.SpareWheel.PurchaseCostCents)
	}

	noNotes := roleUser(t, e, adm, "NoNotes", without(auth.PermNotesView))
	noNotes.call(http.MethodGet, url, nil, http.StatusOK, &got)
	if got.SpareWheel == nil || got.SpareWheel.Notes != "" || got.SpareWheel.PurchaseCostCents == nil {
		t.Fatalf("spare for noNotes = %+v", got.SpareWheel)
	}
	noNotes.call(http.MethodPut, url, map[string]any{"kind": "none", "purchase_cost_cents": 2500, "notes": "overwritten"}, http.StatusOK, nil)

	adm.call(http.MethodGet, url, nil, http.StatusOK, &got)
	if got.SpareWheel.PurchaseCostCents == nil || *got.SpareWheel.PurchaseCostCents != 2500 || got.SpareWheel.Notes != "repair kit" {
		t.Fatalf("hidden fields not kept: %+v", got.SpareWheel)
	}

	// The spare's cost counts toward tyres in the cost report.
	var rep struct {
		BySource map[string]int64 `json:"by_source"`
	}
	adm.call(http.MethodGet, "/reports/costs?vehicle_id="+itoa(v.ID), nil, http.StatusOK, &rep)
	if rep.BySource["tyres_cents"] != 2500 {
		t.Fatalf("tyres_cents = %+v", rep.BySource)
	}
}

// TestTyreSpareWheelInHistoryAndShare covers #236: the spare wheel in the
// history exports for readers with tyres.view, and on a share link only with
// include_tyres and never with its cost or notes.
func TestTyreSpareWheelInHistoryAndShare(t *testing.T) {
	e := newEnv(t)
	adm := e.admin()
	v := createVehicle(t, adm, 50000)
	base := "/vehicles/" + itoa(v.ID)
	adm.call(http.MethodPut, base+"/spare-wheel", map[string]any{
		"kind": "space_saver", "brand": "Continental", "model": "sContact", "size": "T125/70 R17", "dot": "2319",
		"wheel_type": "steel", "location": "trunk", "pressure_bar": 4.2, "max_speed_kmh": 80,
		"purchase_date": "2025-04-01", "purchase_cost_cents": 15077, "last_checked_on": "2026-01-01", "notes": "SecretSpareNote",
	}, http.StatusCreated, nil)

	var hist struct {
		SpareWheel map[string]any `json:"spare_wheel"`
	}
	adm.call(http.MethodGet, base+"/history?format=json&download=0", nil, http.StatusOK, &hist)
	if sp := hist.SpareWheel; sp == nil || sp["kind"] != "space_saver" || sp["max_speed_kmh"] != float64(80) ||
		sp["purchase_cost_cents"] != float64(15077) || sp["notes"] != "SecretSpareNote" || sp["location"] != "trunk" {
		t.Fatalf("history spare_wheel = %+v", hist.SpareWheel)
	}
	if body := adm.do(http.MethodGet, base+"/history?format=csv", nil).Body.String(); !strings.Contains(body, "spare_wheel,2025-04-01,,space_saver,sContact,Continental") {
		t.Fatalf("history CSV:\n%s", body)
	}
	if text := pdfText(t, adm.do(http.MethodGet, base+"/history?format=pdf", nil)); !strings.Contains(text, "Space-saver (temporary)") ||
		!strings.Contains(text, "SecretSpareNote") || !strings.Contains(text, "150.77") {
		t.Fatalf("history PDF:\n%s", text)
	}

	noTyres := roleUser(t, e, adm, "NoTyres", without(auth.PermTyresView, auth.PermTyresWrite, auth.PermTyresDelete))
	if body := noTyres.do(http.MethodGet, base+"/history?format=json&download=0", nil).Body.String(); strings.Contains(body, "spare_wheel") {
		t.Fatalf("history JSON leaked the spare without tyres.view: %s", body)
	}
	noCosts := roleUser(t, e, adm, "NoCosts", without(auth.PermCostsView))
	if body := noCosts.do(http.MethodGet, base+"/history?format=json&download=0", nil).Body.String(); strings.Contains(body, "15077") || !strings.Contains(body, "spare_wheel") {
		t.Fatalf("history JSON for noCosts: %s", body)
	}

	var sh shareResp
	adm.call(http.MethodPut, base+"/share", map[string]any{"include_costs": true}, http.StatusCreated, &sh)
	pub := e.client()
	var rec struct {
		SpareWheel *map[string]any `json:"spare_wheel"`
	}
	raw := pub.do(http.MethodGet, "/shared/"+sh.Share.Token, nil)
	if err := json.Unmarshal(raw.Body.Bytes(), &rec); err != nil || rec.SpareWheel != nil || !strings.Contains(raw.Body.String(), `"spare_wheel":null`) {
		t.Fatalf("public record without include_tyres: %s err=%v", raw.Body.String(), err)
	}

	adm.call(http.MethodPut, base+"/share", map[string]any{"include_tyres": true, "include_costs": true}, http.StatusOK, &sh)
	pub.call(http.MethodGet, "/shared/"+sh.Share.Token, nil, http.StatusOK, &rec)
	if rec.SpareWheel == nil || (*rec.SpareWheel)["kind"] != "space_saver" || (*rec.SpareWheel)["size"] != "T125/70 R17" {
		t.Fatalf("public spare_wheel = %+v", rec.SpareWheel)
	}
	body := pub.do(http.MethodGet, "/shared/"+sh.Share.Token, nil).Body.String()
	for _, secret := range []string{"purchase_cost_cents", "15077", "SecretSpareNote"} {
		if strings.Contains(body, secret) {
			t.Errorf("public JSON leaked %q: %s", secret, body)
		}
	}
	pubPDF := pdfText(t, publicPDF(e, "198.51.100.1", sh.Share.Token, "", ""))
	if !strings.Contains(pubPDF, "Space-saver (temporary)") {
		t.Fatalf("public PDF missing the spare:\n%s", pubPDF)
	}
	for _, secret := range []string{"150.77", "SecretSpareNote"} {
		if strings.Contains(pubPDF, secret) {
			t.Errorf("public PDF leaked %q", secret)
		}
	}
}
