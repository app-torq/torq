package httpapi

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/app-torq/torq/internal/auth"
)

func searchRequest(c *client, params url.Values) searchResponseJSON {
	c.e.t.Helper()
	var out searchResponseJSON
	c.call(http.MethodGet, "/search?"+params.Encode(), nil, http.StatusOK, &out)
	return out
}

func TestSearchAuthAndValidation(t *testing.T) {
	e := newEnv(t)
	adm := e.admin()

	// Unauthenticated request returns 401 auth.unauthenticated.
	if code := e.client().errorCode(http.MethodGet, "/search?q=alpha", nil, http.StatusUnauthorized); code != "auth.unauthenticated" {
		t.Fatalf("unauthenticated search: got %q, want auth.unauthenticated", code)
	}

	// Validation errors return 422 validation.failed.
	cases := []struct {
		name      string
		path      string
		wantField string
	}{
		{"missing q", "/search", "q"},
		{"empty q", "/search?q=", "q"},
		{"1-char q", "/search?q=a", "q"},
		{"over-200-char q", "/search?q=" + strings.Repeat("a", 201), "q"},
		{"invalid kinds", "/search?q=alpha&kinds=bogus", "kinds"},
		{"limit 0", "/search?q=alpha&limit=0", "limit"},
		{"limit 101", "/search?q=alpha&limit=101", "limit"},
		{"negative vehicle_id", "/search?q=alpha&vehicle_id=-1", "vehicle_id"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var out struct {
				Error struct {
					Code   string            `json:"code"`
					Fields map[string]string `json:"fields"`
				} `json:"error"`
			}
			adm.call(http.MethodGet, tc.path, nil, http.StatusUnprocessableEntity, &out)
			if out.Error.Code != "validation.failed" {
				t.Errorf("%s: code = %q, want validation.failed", tc.path, out.Error.Code)
			}
			if _, ok := out.Error.Fields[tc.wantField]; !ok {
				t.Errorf("%s: fields = %v, want key %q", tc.path, out.Error.Fields, tc.wantField)
			}
		})
	}
}

func TestSearchFilters(t *testing.T) {
	_, adm, _, _, _, a, b := accessUsers(t)

	// Unfiltered search for Alpha returns all 5 kinds on vehicle A.
	allAlpha := searchRequest(adm, url.Values{"q": {"Alpha"}})
	if allAlpha.Query != "Alpha" {
		t.Errorf("Query = %q, want Alpha", allAlpha.Query)
	}
	seenKinds := make(map[string]bool)
	for _, item := range allAlpha.Items {
		if item.Vehicle.ID != a.vehicle {
			t.Errorf("Alpha search returned vehicle %d, want %d", item.Vehicle.ID, a.vehicle)
		}
		seenKinds[item.Kind] = true
	}
	for _, k := range []string{"vehicle", "service", "project", "accessory", "spec"} {
		if !seenKinds[k] {
			t.Errorf("expected kind %q in Alpha results; got %v", k, seenKinds)
		}
	}

	// Filtering by vehicle_id=B for Alpha yields zero hits.
	alphaOnB := searchRequest(adm, url.Values{"q": {"Alpha"}, "vehicle_id": {itoa(b.vehicle)}})
	if len(alphaOnB.Items) != 0 {
		t.Errorf("Alpha with vehicle_id=B returned %d hits, want 0", len(alphaOnB.Items))
	}

	// Filtering by vehicle_id=A for Alpha yields hits on A.
	alphaOnA := searchRequest(adm, url.Values{"q": {"Alpha"}, "vehicle_id": {itoa(a.vehicle)}})
	if len(alphaOnA.Items) == 0 {
		t.Fatal("Alpha with vehicle_id=A returned 0 hits")
	}
	for _, item := range alphaOnA.Items {
		if item.Vehicle.ID != a.vehicle {
			t.Errorf("unexpected vehicle %d", item.Vehicle.ID)
		}
	}

	// Filtering by kinds=service,project returns only those kinds.
	subset := searchRequest(adm, url.Values{"q": {"Alpha"}, "kinds": {"service,project"}})
	if len(subset.Items) != 2 {
		t.Fatalf("kinds=service,project returned %d items, want 2: %+v", len(subset.Items), subset.Items)
	}
	subsetKinds := map[string]bool{}
	for _, item := range subset.Items {
		subsetKinds[item.Kind] = true
	}
	if !subsetKinds["service"] || !subsetKinds["project"] || len(subsetKinds) != 2 {
		t.Errorf("unexpected kinds in subset: %v", subsetKinds)
	}
}

func TestSearchVisibilityAndHiddenFields(t *testing.T) {
	e, adm, scoped, _, _, a, b := accessUsers(t)

	// Hidden vehicle: user with access only to A never sees hits from B.
	t.Run("hidden vehicle", func(t *testing.T) {
		unfiltered := searchRequest(scoped, url.Values{"q": {"Bravo"}})
		if len(unfiltered.Items) != 0 {
			t.Errorf("scoped user unfiltered Bravo search: got %d hits, want 0", len(unfiltered.Items))
		}
		explicit := searchRequest(scoped, url.Values{"q": {"Bravo"}, "vehicle_id": {itoa(b.vehicle)}})
		if len(explicit.Items) != 0 {
			t.Errorf("scoped user vehicle_id=B search: got %d hits, want 0", len(explicit.Items))
		}
		visible := searchRequest(scoped, url.Values{"q": {"Alpha"}})
		if len(visible.Items) == 0 {
			t.Error("scoped user should still find visible vehicle Alpha")
		}
		for _, item := range visible.Items {
			if item.Vehicle.ID != a.vehicle {
				t.Errorf("scoped user got hit for vehicle %d", item.Vehicle.ID)
			}
		}
	})

	// Role hiding notes.view: notes across service, project procedure, work log, and accessory return zero hits.
	t.Run("hidden notes.view", func(t *testing.T) {
		noNotes := roleUser(t, e, adm, "SearchNoNotes", without(auth.PermNotesView))
		for _, q := range []string{"Alpha notes", "Alpha procedure", "Alpha work log", "Alpha accessory notes"} {
			res := searchRequest(noNotes, url.Values{"q": {q}})
			if len(res.Items) != 0 {
				t.Errorf("without notes.view, query %q returned %+v", q, res.Items)
			}
		}
		// Allowed fields still match.
		for _, tc := range []struct {
			q    string
			kind string
		}{
			{"Alpha brand", "service"},
			{"Alpha project", "project"},
			{"Alpha tow bar", "accessory"},
			{"Alpha-PLATE", "vehicle"},
		} {
			res := searchRequest(noNotes, url.Values{"q": {tc.q}})
			if len(res.Items) == 0 || res.Items[0].Kind != tc.kind {
				t.Errorf("without notes.view, allowed query %q returned %+v", tc.q, res.Items)
			}
		}
	})

	// Role hiding vehicle_ids.view: VIN and license plate return zero hits, make/model still matches.
	t.Run("hidden vehicle_ids.view", func(t *testing.T) {
		noIDs := roleUser(t, e, adm, "SearchNoVehicleIDs", without(auth.PermVehicleIDsView))
		for _, q := range []string{"AVWZZZ1KZAW123456", "Alpha-PLATE"} {
			res := searchRequest(noIDs, url.Values{"q": {q}})
			if len(res.Items) != 0 {
				t.Errorf("without vehicle_ids.view, query %q returned %+v", q, res.Items)
			}
		}
		res := searchRequest(noIDs, url.Values{"q": {"Alpha model"}})
		if len(res.Items) == 0 || res.Items[0].Kind != "vehicle" {
			t.Errorf("without vehicle_ids.view, make/model query returned %+v", res.Items)
		}
	})

	// Role hiding service_logs.view, repairs.view, or accessories.view: zero hits even with explicit kinds.
	t.Run("hidden area permissions", func(t *testing.T) {
		cases := []struct {
			perm auth.Permission
			kind string
			q    string
		}{
			{auth.PermServiceLogsView, "service", "Alpha brand"},
			{auth.PermRepairsView, "project", "Alpha part"},
			{auth.PermAccessoriesView, "accessory", "Alpha tow bar"},
		}
		for _, tc := range cases {
			c := roleUser(t, e, adm, "No_"+strings.ReplaceAll(string(tc.perm), ".", "_"), without(tc.perm))
			unfiltered := searchRequest(c, url.Values{"q": {tc.q}})
			if len(unfiltered.Items) != 0 {
				t.Errorf("without %s, unfiltered %q returned %+v", tc.perm, tc.q, unfiltered.Items)
			}
			explicit := searchRequest(c, url.Values{"q": {tc.q}, "kinds": {tc.kind}})
			if len(explicit.Items) != 0 {
				t.Errorf("without %s, kinds=%s %q returned %+v", tc.perm, tc.kind, tc.q, explicit.Items)
			}
			// Vehicle and spec areas remain searchable.
			vehRes := searchRequest(c, url.Values{"q": {"Alpha model"}})
			if len(vehRes.Items) == 0 {
				t.Errorf("without %s, vehicle search returned 0 hits", tc.perm)
			}
		}
	})

	// Costs are never searched, even for admin.
	t.Run("costs never searched", func(t *testing.T) {
		var cats struct {
			Items []categoryJSON `json:"items"`
		}
		adm.call(http.MethodGet, "/service-categories", nil, http.StatusOK, &cats)
		adm.call(http.MethodPost, "/service-logs", map[string]any{
			"vehicle_id": a.vehicle, "service_date": "2026-10-02", "odometer_km": 1200,
			"extra_cost_cents": 991234, "extra_cost_label": "Shop fee",
			"items": []map[string]any{{"category_id": cats.Items[0].ID, "cost_cents": 664455}},
		}, http.StatusCreated, nil)
		adm.call(http.MethodPost, "/repairs/"+itoa(a.repair)+"/parts", map[string]any{
			"name": "Gasket", "unit_cost_cents": 882345,
		}, http.StatusCreated, nil)
		adm.call(http.MethodPost, "/vehicles/"+itoa(a.vehicle)+"/accessories", map[string]any{
			"name": "Cargo net", "installed_on": "2026-09-02", "installation_cost_cents": 773456,
		}, http.StatusCreated, nil)

		for _, cost := range []string{"43219", "77713", "45000", "991234", "664455", "882345", "773456"} {
			res := searchRequest(adm, url.Values{"q": {cost}})
			if len(res.Items) != 0 {
				t.Errorf("admin cost search %q returned %+v, want 0 hits", cost, res.Items)
			}
		}
	})
}
