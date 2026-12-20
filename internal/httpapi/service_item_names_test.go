package httpapi

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/app-torq/torq/internal/reports"
)

// TestServiceItemNames covers #227: several items of one category told apart
// by name.
func TestServiceItemNames(t *testing.T) {
	e := newEnv(t)
	c := e.admin()
	v := createVehicle(t, c, 100000)
	cats := categoryIDs(t, c)
	oil := cats["engine_oil"]

	var rem struct {
		Reminder reminderJSON `json:"reminder"`
	}
	c.call(http.MethodPost, "/reminders", map[string]any{
		"vehicle_id": v.ID, "service_category_id": oil, "interval_km": 10000, "interval_months": 12,
		"start_date": "2026-01-01", "start_odometer_km": 90000,
	}, http.StatusCreated, &rem)

	items := []map[string]any{
		{"category_id": oil, "name": " Oil ", "brand": "Castrol", "specification": "5W-30", "quantity_ml": 5500, "quantity_unit": "L", "cost_cents": 6000},
		{"category_id": oil, "name": "Oil filter", "brand": "Mann", "aftermarket_part_number": "HU 718/5 x", "cost_cents": 1500},
		{"category_id": oil, "brand": "Generic", "cost_cents": 300},
	}
	var created serviceLogResp
	c.call(http.MethodPost, "/service-logs", map[string]any{
		"vehicle_id": v.ID, "service_date": "2026-10-01", "odometer_km": 100000, "items": items,
	}, http.StatusCreated, &created)
	wantNames := func(t *testing.T, got []serviceItemJSON, want ...string) {
		t.Helper()
		if len(got) != len(want) {
			t.Fatalf("items %+v", got)
		}
		for i, w := range want {
			if got[i].Name != w {
				t.Fatalf("item %d name %q, want %q", i, got[i].Name, w)
			}
		}
	}
	wantNames(t, created.ServiceLog.Items, "Oil", "Oil filter", "")
	if created.ServiceLog.TotalCents != 7800 {
		t.Fatalf("total %d", created.ServiceLog.TotalCents)
	}
	// The reminder for the category counts the entry as done.
	if len(created.Reminders) != 1 || created.Reminders[0].ID != rem.Reminder.ID || created.Reminders[0].NextDueKm == nil ||
		*created.Reminders[0].NextDueKm != 110000 || created.Reminders[0].Baseline.Source != "service_log" {
		t.Fatalf("reminders %+v", created.Reminders)
	}

	var got struct {
		ServiceLog serviceLogJSON `json:"service_log"`
	}
	c.call(http.MethodGet, "/service-logs/"+itoa(created.ServiceLog.ID), nil, http.StatusOK, &got)
	wantNames(t, got.ServiceLog.Items, "Oil", "Oil filter", "")
	var list listResponse[serviceLogJSON]
	c.call(http.MethodGet, "/service-logs?vehicle_id="+itoa(v.ID), nil, http.StatusOK, &list)
	if len(list.Items) != 1 {
		t.Fatalf("list %+v", list.Items)
	}
	wantNames(t, list.Items[0].Items, "Oil", "Oil filter", "")

	// Editing keeps the names as sent.
	items = append(items, map[string]any{"category_id": oil, "name": "Drain plug gasket", "oem_part_number": "N 0138157", "cost_cents": 200})
	var replaced serviceLogResp
	c.call(http.MethodPut, "/service-logs/"+itoa(created.ServiceLog.ID), map[string]any{
		"vehicle_id": v.ID, "service_date": "2026-10-01", "odometer_km": 100000, "items": items,
	}, http.StatusOK, &replaced)
	wantNames(t, replaced.ServiceLog.Items, "Oil", "Oil filter", "", "Drain plug gasket")

	// Same category and name: rejected, unless a front and rear pair.
	for _, tc := range []struct {
		name  string
		items []map[string]any
		code  string
	}{
		{"unnamed twice", []map[string]any{{"category_id": oil}, {"category_id": oil}}, "service_log.duplicate_category"},
		{"case-insensitive", []map[string]any{{"category_id": oil, "name": "Oil"}, {"category_id": oil, "name": " oil"}}, "service_log.duplicate_category"},
		{"named twice plus front/rear", []map[string]any{
			{"category_id": cats["brake_pads"], "name": "Pads", "axle": "front"},
			{"category_id": cats["brake_pads"], "name": "Pads", "axle": "rear"},
			{"category_id": cats["brake_pads"], "name": "Pads", "axle": "front"},
		}, "service_log.duplicate_category"},
	} {
		if code := c.errorCode(http.MethodPost, "/service-logs", map[string]any{
			"vehicle_id": v.ID, "service_date": "2026-10-02", "odometer_km": 100100, "items": tc.items,
		}, http.StatusUnprocessableEntity); code != tc.code {
			t.Errorf("%s: got %q, want %q", tc.name, code, tc.code)
		}
	}
	var pair serviceLogResp
	c.call(http.MethodPost, "/service-logs", map[string]any{
		"vehicle_id": v.ID, "service_date": "2026-10-02", "odometer_km": 100100, "items": []map[string]any{
			{"category_id": cats["brake_pads"], "name": "Pads", "axle": "front"},
			{"category_id": cats["brake_pads"], "name": "Pads", "axle": "rear"},
			{"category_id": cats["brake_pads"], "name": "Wear sensor", "axle": "front"},
		},
	}, http.StatusCreated, &pair)
	wantNames(t, pair.ServiceLog.Items, "Pads", "Pads", "Wear sensor")

	var res struct {
		Error struct {
			Code   string            `json:"code"`
			Fields map[string]string `json:"fields"`
		} `json:"error"`
	}
	c.call(http.MethodPost, "/service-logs", map[string]any{
		"vehicle_id": v.ID, "service_date": "2026-10-02", "odometer_km": 100100, "items": []map[string]any{
			{"category_id": oil, "name": "x"}, {"category_id": oil, "name": strings.Repeat("ö", 121)},
		},
	}, http.StatusUnprocessableEntity, &res)
	if res.Error.Code != "validation.failed" || res.Error.Fields["items.1.name"] != "validation.length" {
		t.Fatalf("long name %+v", res.Error)
	}
	c.call(http.MethodPost, "/service-logs", map[string]any{
		"vehicle_id": v.ID, "service_date": "2026-10-02", "odometer_km": 100100, "items": []map[string]any{
			{"category_id": oil, "name": strings.Repeat("ö", 120)},
		},
	}, http.StatusCreated, nil)

	// Search by item name: the logbook filter and the garage search.
	list = listResponse[serviceLogJSON]{}
	c.call(http.MethodGet, "/service-logs?q="+url.QueryEscape("Drain plug"), nil, http.StatusOK, &list)
	if len(list.Items) != 1 || list.Items[0].ID != created.ServiceLog.ID {
		t.Fatalf("logbook search %+v", list.Items)
	}
	found := searchRequest(c, url.Values{"q": {"drain plug gasket"}})
	if len(found.Items) != 1 || found.Items[0].Kind != "service" || found.Items[0].ID != created.ServiceLog.ID ||
		found.Items[0].MatchedField != "name" || !strings.Contains(found.Items[0].Title, "Drain plug gasket") {
		t.Fatalf("garage search %+v", found.Items)
	}

	// History export, PDF and share carry the names.
	var hist reports.History
	rec := c.do(http.MethodGet, "/vehicles/"+itoa(v.ID)+"/history?download=0", nil)
	if err := json.Unmarshal(rec.Body.Bytes(), &hist); err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, sv := range hist.Services {
		if sv.ID == created.ServiceLog.ID {
			for _, it := range sv.Items {
				names = append(names, it.Name)
			}
		}
	}
	if strings.Join(names, "|") != "Oil|Oil filter||Drain plug gasket" {
		t.Fatalf("history names %q", names)
	}
	pdf := pdfText(t, c.do(http.MethodGet, "/vehicles/"+itoa(v.ID)+"/history?format=pdf", nil))
	if !strings.Contains(pdf, "– Oil filter") || !strings.Contains(pdf, "Drain plug gasket") {
		t.Errorf("PDF missing names:\n%s", pdf)
	}
	var sh shareResp
	c.call(http.MethodPut, "/vehicles/"+itoa(v.ID)+"/share", map[string]any{}, http.StatusCreated, &sh)
	pubRec := publicGet(e, "198.51.100.20", sh.Share.Token, "")
	if pubRec.Code != http.StatusOK {
		t.Fatalf("public share: %d %s", pubRec.Code, pubRec.Body)
	}
	var pub publicRecordJSON
	if err := json.Unmarshal(pubRec.Body.Bytes(), &pub); err != nil {
		t.Fatal(err)
	}
	names = nil
	for _, sv := range pub.ServiceLogs {
		for _, it := range sv.Items {
			names = append(names, it.Name)
		}
	}
	if !strings.Contains(strings.Join(names, "|"), "Oil|Oil filter||Drain plug gasket") {
		t.Fatalf("public names %q", names)
	}
}

func TestServiceItemDefaultsByName(t *testing.T) {
	e := newEnv(t)
	c := e.admin()
	v := createVehicle(t, c, 100000)
	cats := categoryIDs(t, c)
	oil := cats["engine_oil"]
	path := "/vehicles/" + itoa(v.ID) + "/service-item-defaults"

	logService := func(date string, km int64, items ...map[string]any) int64 {
		t.Helper()
		var res serviceLogResp
		c.call(http.MethodPost, "/service-logs", map[string]any{
			"vehicle_id": v.ID, "service_date": date, "odometer_km": km, "items": items,
		}, http.StatusCreated, &res)
		return res.ServiceLog.ID
	}
	item := func(name, brand string) map[string]any {
		return map[string]any{"category_id": oil, "name": name, "brand": brand}
	}

	type last struct {
		ServiceLogID int64  `json:"service_log_id"`
		Name         string `json:"name"`
		Brand        string `json:"brand"`
	}
	var out struct {
		Items []struct {
			ServiceCategoryID int64  `json:"service_category_id"`
			Last              *last  `json:"last"`
			LastByName        []last `json:"last_by_name"`
		} `json:"items"`
	}

	logService("2026-01-10", 90000, map[string]any{"category_id": cats["air_filter"], "brand": "Mann"})
	c.call(http.MethodGet, path, nil, http.StatusOK, &out)
	if len(out.Items) != 1 || out.Items[0].LastByName == nil || len(out.Items[0].LastByName) != 0 || out.Items[0].Last.Name != "" {
		t.Fatalf("without names %+v", out.Items)
	}

	older := logService("2026-02-01", 92000, item("Oil", "Old oil"), item("Drain plug gasket", "Old gasket"))
	newer := logService("2026-08-01", 98000, item("Oil filter", "Mann"), item("oil", "New oil"), item("", "Unnamed"))

	out.Items = nil
	c.call(http.MethodGet, path, nil, http.StatusOK, &out)
	var byName []last
	var lastOil *last
	for _, it := range out.Items {
		if it.ServiceCategoryID == oil {
			byName, lastOil = it.LastByName, it.Last
		}
	}
	if lastOil == nil || lastOil.ServiceLogID != newer || lastOil.Name != "Oil filter" {
		t.Fatalf("last %+v", lastOil)
	}
	want := []last{
		{newer, "Oil filter", "Mann"},
		{newer, "oil", "New oil"},
		{older, "Drain plug gasket", "Old gasket"},
	}
	if len(byName) != len(want) {
		t.Fatalf("last_by_name %+v", byName)
	}
	for i := range want {
		if byName[i] != want[i] {
			t.Fatalf("last_by_name[%d] = %+v, want %+v", i, byName[i], want[i])
		}
	}
}

// TestServiceItemNamesKeptOnReplace: a PUT item with its id but without a
// name key keeps the stored name (clients built before level 39); an
// explicit empty name clears it.
func TestServiceItemNamesKeptOnReplace(t *testing.T) {
	e := newEnv(t)
	c := e.admin()
	v := createVehicle(t, c, 100000)
	oil := categoryIDs(t, c)["engine_oil"]

	var created serviceLogResp
	c.call(http.MethodPost, "/service-logs", map[string]any{
		"vehicle_id": v.ID, "service_date": "2026-10-01", "odometer_km": 100000, "items": []map[string]any{
			{"category_id": oil, "name": "Oil", "brand": "Castrol"},
			{"category_id": oil, "name": "Oil filter", "brand": "Mann"},
		},
	}, http.StatusCreated, &created)
	first, second := created.ServiceLog.Items[0].ID, created.ServiceLog.Items[1].ID
	path := "/service-logs/" + itoa(created.ServiceLog.ID)

	var replaced serviceLogResp
	c.call(http.MethodPut, path, map[string]any{
		"vehicle_id": v.ID, "service_date": "2026-10-01", "odometer_km": 100000, "items": []map[string]any{
			{"id": first, "category_id": oil, "brand": "Castrol Edge"},
			{"id": second, "category_id": oil, "brand": "Mann"},
		},
	}, http.StatusOK, &replaced)
	if it := replaced.ServiceLog.Items; len(it) != 2 || it[0].Name != "Oil" || it[0].Brand != "Castrol Edge" || it[1].Name != "Oil filter" {
		t.Fatalf("names not kept: %+v", it)
	}

	// Items are rewritten on replace, so they have new IDs.
	first, second = replaced.ServiceLog.Items[0].ID, replaced.ServiceLog.Items[1].ID
	replaced = serviceLogResp{}
	c.call(http.MethodPut, path, map[string]any{
		"vehicle_id": v.ID, "service_date": "2026-10-01", "odometer_km": 100000, "items": []map[string]any{
			{"id": first, "category_id": oil, "name": "", "brand": "Castrol Edge"},
			{"id": second, "category_id": oil, "brand": "Mann"},
		},
	}, http.StatusOK, &replaced)
	if it := replaced.ServiceLog.Items; len(it) != 2 || it[0].Name != "" || it[1].Name != "Oil filter" {
		t.Fatalf("name not cleared: %+v", it)
	}
}
