package httpapi

import (
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/app-torq/torq/internal/auth"
)

// roleUser creates a user in a new role with the given permissions (all
// vehicles) and returns the signed-in client.
func roleUser(t *testing.T, e *env, adm *client, name string, perms []auth.Permission) *client {
	t.Helper()
	keys := make([]string, 0, len(perms))
	for _, p := range perms {
		keys = append(keys, string(p))
	}
	var role struct {
		Role roleJSON `json:"role"`
	}
	adm.call(http.MethodPost, "/roles", map[string]any{"name": name, "permissions": keys}, http.StatusCreated, &role)
	adm.call(http.MethodPost, "/users", map[string]any{"username": strings.ToLower(name), "display_name": name, "password": testPassword, "role_id": role.Role.ID}, http.StatusCreated, nil)
	return e.login(strings.ToLower(name), testPassword)
}

// without returns every permission except the given ones.
func without(drop ...auth.Permission) []auth.Permission {
	var out []auth.Permission
	for _, p := range auth.AllPermissions() {
		if !slices.Contains(drop, p) {
			out = append(out, p)
		}
	}
	return out
}

// TestHiddenFieldsNeverLeave walks every route that reads a vehicle's data as
// a role that may change everything but sees no costs, notes, attachments,
// VIN or plate: no response may contain one of the marked values (SC-001).
func TestHiddenFieldsNeverLeave(t *testing.T) {
	e, adm, _, _, _, a, _ := accessUsers(t)
	c := roleUser(t, e, adm, "Helper", without(auth.PermCostsView, auth.PermNotesView, auth.PermAttachmentsView, auth.PermVehicleIDsView))
	markers := []string{"43219", "77713", "Alpha notes", "Alpha procedure", "Alpha work log", "Alpha.pdf", "Alpha-PLATE", "AVWZZZ1KZAW123456"}
	// A spare wheel with a cost and notes (#236), for the spare wheel route and the export.
	adm.call(http.MethodPut, "/vehicles/"+itoa(a.vehicle)+"/spare-wheel", map[string]any{
		"kind": "full_size", "purchase_cost_cents": 77713, "notes": "Alpha notes",
	}, http.StatusCreated, nil)

	// Lists and garage-wide reads.
	paths := []string{"/vehicles?archived=all", "/dashboard", "/service-logs", "/repairs?status=planned&status=in_progress&status=waiting_on_parts&status=completed", "/reminders"}
	for _, r := range accessRoutes {
		if method, _, _ := strings.Cut(r.pattern, " "); method != http.MethodGet || r.path == nil {
			continue
		}
		paths = append(paths, r.path(a))
	}
	for _, p := range paths {
		rec := c.do(http.MethodGet, p, nil)
		for _, m := range markers {
			if strings.Contains(rec.Body.String(), m) {
				t.Errorf("GET %s (%d) shows %q", p, rec.Code, m)
			}
		}
	}
	// Attachment files and the cost report are refused outright.
	if code := c.errorCode(http.MethodGet, "/attachments/"+itoa(a.logFile), nil, http.StatusForbidden); code != "auth.forbidden" {
		t.Errorf("attachment: %q", code)
	}
	if code := c.errorCode(http.MethodGet, "/reports/costs?from=2026-01-01&to=2026-12-31", nil, http.StatusForbidden); code != "auth.forbidden" {
		t.Errorf("cost report: %q", code)
	}
	// Notes don't show through the search either.
	var logs listResponse[serviceLogJSON]
	c.call(http.MethodGet, "/service-logs?q=Alpha+notes", nil, http.StatusOK, &logs)
	if logs.Total != 0 {
		t.Errorf("search found %d entries by their notes", logs.Total)
	}
	// The administrator still sees everything.
	rec := adm.do(http.MethodGet, "/vehicles/"+itoa(a.vehicle)+"/history?format=json&download=0", nil)
	for _, m := range []string{"43219", "Alpha notes", "Alpha-PLATE"} {
		if !strings.Contains(rec.Body.String(), m) {
			t.Errorf("admin export lacks %q", m)
		}
	}
}

// TestHiddenAreasAreRefused: a role that sees none of the areas gets "not
// allowed" for every route of them, and no area data on the dashboard.
func TestHiddenAreasAreRefused(t *testing.T) {
	e, adm, _, _, _, a, _ := accessUsers(t)
	c := roleUser(t, e, adm, "ProfileOnly", without(auth.PermServiceLogsView, auth.PermRepairsView, auth.PermRemindersView, auth.PermReportsView, auth.PermAccessoriesView, auth.PermTyresView, auth.PermFuelView, auth.PermLibraryView, auth.PermToolsView,
		auth.PermConditionReportsView, auth.PermInspectionsView))
	for _, p := range e.srv.patterns {
		acc := e.srv.routeAccess[p]
		if acc.see == "" || acc.see == auth.PermAttachmentsView {
			continue
		}
		method, path, _ := strings.Cut(p, " ")
		path = strings.ReplaceAll(strings.TrimPrefix(path, "/api/v1"), "{id}", itoa(a.vehicle))
		if rec := c.do(method, path, map[string]any{}); rec.Code != http.StatusForbidden {
			t.Errorf("%s: %d, want 403", p, rec.Code)
		}
	}
	var dash struct {
		Attention   []reminderJSON      `json:"attention"`
		OpenRepairs []repairSummaryJSON `json:"open_repairs"`
		Vehicles    []vehicleJSON       `json:"vehicles"`
	}
	c.call(http.MethodGet, "/dashboard", nil, http.StatusOK, &dash)
	if len(dash.Attention) != 0 || len(dash.OpenRepairs) != 0 {
		t.Errorf("dashboard shows hidden areas: %+v", dash)
	}
	for _, v := range dash.Vehicles {
		if v.ReminderCounts != (reminderCounts{}) || slices.Contains(v.Permissions, auth.PermServiceLogsWrite) {
			t.Errorf("vehicle %d: counts %+v, permissions %v", v.ID, v.ReminderCounts, v.Permissions)
		}
	}
	// The export leaves the areas out.
	rec := c.do(http.MethodGet, "/vehicles/"+itoa(a.vehicle)+"/history?format=json&download=0", nil)
	if strings.Contains(rec.Body.String(), "Alpha brand") || strings.Contains(rec.Body.String(), "Alpha project") {
		t.Errorf("export shows hidden areas: %s", rec.Body)
	}
}

// TestSavingKeepsHiddenFields: a user who can't see a field can't change it
// by saving (SC-003).
func TestSavingKeepsHiddenFields(t *testing.T) {
	e, adm, _, _, _, a, _ := accessUsers(t)
	c := roleUser(t, e, adm, "Helper", without(auth.PermCostsView, auth.PermNotesView, auth.PermVehicleIDsView))

	var log struct {
		ServiceLog serviceLogJSON `json:"service_log"`
	}
	adm.call(http.MethodGet, "/service-logs/"+itoa(a.log), nil, http.StatusOK, &log)
	item := log.ServiceLog.Items[0]
	var cats struct {
		Items []categoryJSON `json:"items"`
	}
	adm.call(http.MethodGet, "/service-categories", nil, http.StatusOK, &cats)
	other := cats.Items[1].ID
	c.call(http.MethodPut, "/service-logs/"+itoa(a.log), map[string]any{
		"vehicle_id": a.vehicle, "service_date": "2026-10-01", "odometer_km": 1000, "notes": "overwritten",
		"items": []map[string]any{
			{"id": item.ID, "category_id": item.CategoryID, "brand": "Changed brand", "cost_cents": 1},
			{"category_id": other, "brand": "New item", "cost_cents": 2},
		},
	}, http.StatusOK, nil)
	adm.call(http.MethodGet, "/service-logs/"+itoa(a.log), nil, http.StatusOK, &log)
	l := log.ServiceLog
	if l.Notes != "Alpha notes" || len(l.Items) != 2 || l.Items[0].Brand != "Changed brand" || l.Items[0].CostCents == nil || *l.Items[0].CostCents != 43219 || l.Items[1].CostCents != nil {
		t.Errorf("service entry after a save without costs and notes: %+v", l)
	}

	c.call(http.MethodPatch, "/repair-parts/"+itoa(a.part), map[string]any{"unit_cost_cents": 1, "name": "Renamed"}, http.StatusOK, nil)
	c.call(http.MethodPatch, "/repairs/"+itoa(a.repair), map[string]any{"procedure_notes": "overwritten"}, http.StatusOK, nil)
	if code := c.errorCode(http.MethodPost, "/repairs/"+itoa(a.repair)+"/work-log", map[string]any{"logged_on": "2026-10-05", "note": "blocked"}, http.StatusForbidden); code != "auth.forbidden" {
		t.Errorf("create work log without notes.view: %q", code)
	}
	var wlResp struct {
		Entry workLogEntryJSON `json:"entry"`
	}
	c.call(http.MethodPatch, "/repair-work-log/"+itoa(a.workLog), map[string]any{"logged_on": "2026-10-05", "duration_minutes": 90, "note": "overwritten"}, http.StatusOK, &wlResp)
	if wlResp.Entry.Note != "" || wlResp.Entry.LoggedOn != "2026-10-05" || wlResp.Entry.DurationMinutes == nil || *wlResp.Entry.DurationMinutes != 90 {
		t.Errorf("work log patch response without notes.view: %+v", wlResp.Entry)
	}
	var rep repairResp
	adm.call(http.MethodGet, "/repairs/"+itoa(a.repair), nil, http.StatusOK, &rep)
	if rep.Repair.ProcedureNotes != "Alpha procedure" || rep.Repair.Parts[0].Name != "Renamed" || *rep.Repair.Parts[0].UnitCostCents != 77713 {
		t.Errorf("project after a save without costs and notes: %+v", rep.Repair)
	}
	if len(rep.Repair.WorkLog) != 1 || rep.Repair.WorkLog[0].Note != "Alpha work log" || rep.Repair.WorkLog[0].LoggedOn != "2026-10-05" {
		t.Errorf("work log after save without notes.view: %+v", rep.Repair.WorkLog)
	}

	c.call(http.MethodPatch, "/vehicles/"+itoa(a.vehicle), map[string]any{"license_plate": "X-1", "chassis_code": "B9"}, http.StatusOK, nil)
	var v vehicleResp
	adm.call(http.MethodGet, "/vehicles/"+itoa(a.vehicle), nil, http.StatusOK, &v)
	if v.Vehicle.LicensePlate == nil || *v.Vehicle.LicensePlate != "Alpha-PLATE" || v.Vehicle.ChassisCode != "B9" {
		t.Errorf("vehicle after a save without VIN and plate: %+v", v.Vehicle)
	}

	for _, body := range []map[string]any{{"include_costs": true}, {"include_vin": true}} {
		if code := c.errorCode(http.MethodPut, "/vehicles/"+itoa(a.vehicle)+"/share", body, http.StatusForbidden); code != "auth.forbidden" {
			t.Errorf("share %v: %q", body, code)
		}
	}
}

// TestAttachmentFilesFollowTheirArea: a role that sees attachments but not an
// area can't open that area's files; files of other areas still open.
func TestAttachmentFilesFollowTheirArea(t *testing.T) {
	e, adm, _, _, _, a, _ := accessUsers(t)
	files := map[auth.Permission]int64{
		auth.PermServiceLogsView: a.logFile, auth.PermRepairsView: a.repairFile, auth.PermAccessoriesView: a.accessoryFile,
	}
	for hidden := range files {
		c := roleUser(t, e, adm, "No"+strings.ReplaceAll(string(hidden), ".", ""), without(hidden))
		for p, f := range files {
			want := http.StatusOK
			if p == hidden {
				want = http.StatusForbidden
			}
			if rec := c.do(http.MethodGet, "/attachments/"+itoa(f), nil); rec.Code != want {
				t.Errorf("without %s: file of %s %d, want %d", hidden, p, rec.Code, want)
			}
		}
		if rec := c.do(http.MethodGet, "/attachments/"+itoa(a.entryFile), nil); rec.Code != http.StatusOK {
			t.Errorf("without %s: spec entry file %d", hidden, rec.Code)
		}
	}
}

// TestShareLinkNeedsEverythingItShows: the token of a public link is as good
// as what it shows, so only a role that sees all of that may get, create,
// change or renew it.
func TestShareLinkNeedsEverythingItShows(t *testing.T) {
	e, adm, _, _, _, a, b := accessUsers(t)
	shared, unshared := "/vehicles/"+itoa(a.vehicle)+"/share", "/vehicles/"+itoa(b.vehicle)+"/share"
	adm.call(http.MethodPut, shared, map[string]any{"include_costs": true, "include_vin": true, "include_accessories": true}, http.StatusOK, nil)
	adm.call(http.MethodDelete, unshared, nil, http.StatusNoContent, nil)

	for _, hidden := range []auth.Permission{auth.PermServiceLogsView, auth.PermRemindersView, auth.PermCostsView, auth.PermVehicleIDsView, auth.PermAccessoriesView} {
		c := roleUser(t, e, adm, "No"+strings.ReplaceAll(string(hidden), ".", ""), without(hidden))
		for _, r := range []struct{ method, path string }{
			{http.MethodGet, shared}, {http.MethodPut, shared}, {http.MethodPost, shared + "/renew"},
		} {
			if rec := c.do(r.method, r.path, map[string]any{}); rec.Code != http.StatusForbidden {
				t.Errorf("without %s: %s %s %d, want 403", hidden, r.method, r.path, rec.Code)
			}
		}
		// A new link always shows services and reminders.
		want := http.StatusCreated
		if hidden == auth.PermServiceLogsView || hidden == auth.PermRemindersView {
			want = http.StatusForbidden
		}
		if rec := c.do(http.MethodPut, unshared, map[string]any{}); rec.Code != want {
			t.Errorf("without %s: new link %d, want %d", hidden, rec.Code, want)
		}
		adm.call(http.MethodDelete, unshared, nil, http.StatusNoContent, nil)
	}

	// Who sees everything still can.
	c := roleUser(t, e, adm, "Everything", auth.AllPermissions())
	var got shareResp
	c.call(http.MethodGet, shared, nil, http.StatusOK, &got)
	if got.Share == nil || got.Share.Token == "" {
		t.Fatalf("share %+v", got.Share)
	}
	c.call(http.MethodPost, shared+"/renew", nil, http.StatusOK, nil)
}

// TestCostReportOnlySumsVisibleAreas: a role that sees costs but not an area
// doesn't learn that area's costs from the report's totals.
func TestCostReportOnlySumsVisibleAreas(t *testing.T) {
	e, adm, _, _, _, _, _ := accessUsers(t)
	type report struct {
		TotalCents int64            `json:"total_cents"`
		BySource   map[string]int64 `json:"by_source"`
	}
	get := func(c *client) report {
		var r report
		c.call(http.MethodGet, "/reports/costs?from=2026-01-01&to=2026-12-31", nil, http.StatusOK, &r)
		return r
	}
	all := get(adm)
	if all.TotalCents != 2*(2*43219+45000) { // service, fill-up, accessory per vehicle
		t.Fatalf("admin %+v", all)
	}
	noAcc := get(roleUser(t, e, adm, "NoAccessories", without(auth.PermAccessoriesView)))
	if noAcc.TotalCents != 4*43219 || noAcc.BySource["accessories_cents"] != 0 {
		t.Errorf("without accessories.view: %+v", noAcc)
	}
	noLogs := get(roleUser(t, e, adm, "NoServices", without(auth.PermServiceLogsView)))
	if noLogs.TotalCents != 2*(43219+45000) || noLogs.BySource["routine_service_cents"] != 0 {
		t.Errorf("without service_logs.view: %+v", noLogs)
	}
	noFuel := get(roleUser(t, e, adm, "NoFuel", without(auth.PermFuelView)))
	if noFuel.TotalCents != 2*(43219+45000) || noFuel.BySource["fuel_cents"] != 0 {
		t.Errorf("without fuel.view: %+v", noFuel)
	}
}

func TestWorkLogPermissionsAndVisibility(t *testing.T) {
	e, adm, scoped, _, viewer, a, b := accessUsers(t)

	// Read-only viewer can read work_log and total_minutes, but cannot add/edit/delete.
	var got repairResp
	viewer.call(http.MethodGet, "/repairs/"+itoa(a.repair), nil, http.StatusOK, &got)
	if len(got.Repair.WorkLog) != 1 || got.Repair.TotalMinutes != 30 {
		t.Fatalf("viewer read: %+v", got.Repair)
	}
	if code := viewer.errorCode(http.MethodPost, "/repairs/"+itoa(a.repair)+"/work-log", map[string]any{"logged_on": "2026-10-05", "note": "x"}, http.StatusForbidden); code != "auth.forbidden" {
		t.Errorf("viewer create: %q", code)
	}
	if code := viewer.errorCode(http.MethodPatch, "/repair-work-log/"+itoa(a.workLog), map[string]any{"note": "x"}, http.StatusForbidden); code != "auth.forbidden" {
		t.Errorf("viewer patch: %q", code)
	}
	if code := viewer.errorCode(http.MethodDelete, "/repair-work-log/"+itoa(a.workLog), nil, http.StatusForbidden); code != "auth.forbidden" {
		t.Errorf("viewer delete: %q", code)
	}

	// User without access to vehicle b gets 404.
	scoped.errorCode(http.MethodPost, "/repairs/"+itoa(b.repair)+"/work-log", map[string]any{"logged_on": "2026-10-05", "note": "x"}, http.StatusNotFound)
	scoped.errorCode(http.MethodPatch, "/repair-work-log/"+itoa(b.workLog), map[string]any{"note": "x"}, http.StatusNotFound)
	scoped.errorCode(http.MethodDelete, "/repair-work-log/"+itoa(b.workLog), nil, http.StatusNotFound)

	// Role without notes.view sees logged_on, duration_minutes, total_minutes with note == "".
	noNotes := roleUser(t, e, adm, "NoNotes", without(auth.PermNotesView))
	noNotes.call(http.MethodGet, "/repairs/"+itoa(a.repair), nil, http.StatusOK, &got)
	if got.Repair.TotalMinutes != 30 || len(got.Repair.WorkLog) != 1 || got.Repair.WorkLog[0].Note != "" || got.Repair.WorkLog[0].LoggedOn != "2026-10-01" || got.Repair.WorkLog[0].DurationMinutes == nil || *got.Repair.WorkLog[0].DurationMinutes != 30 {
		t.Fatalf("without notes.view: %+v", got.Repair)
	}
	if code := noNotes.errorCode(http.MethodPost, "/repairs/"+itoa(a.repair)+"/work-log", map[string]any{"logged_on": "2026-10-05", "note": "x"}, http.StatusForbidden); code != "auth.forbidden" {
		t.Errorf("without notes.view create: %q", code)
	}

	// Role without attachments.view sees empty attachments and gets 403 on upload.
	noAtt := roleUser(t, e, adm, "NoAttachments", without(auth.PermAttachmentsView))
	noAtt.call(http.MethodGet, "/repairs/"+itoa(a.repair), nil, http.StatusOK, &got)
	if len(got.Repair.Attachments) != 0 {
		t.Fatalf("without attachments.view: attachments=%+v", got.Repair.Attachments)
	}
	if rec := noAtt.uploadFields("/repairs/"+itoa(a.repair)+"/attachments", "photo.pdf", testPDF, map[string]string{"work_log_entry_id": itoa(a.workLog)}); rec.Code != http.StatusForbidden {
		t.Errorf("without attachments.view upload: %d %s", rec.Code, rec.Body)
	}
}
