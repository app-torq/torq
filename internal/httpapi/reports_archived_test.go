package httpapi

import (
	"net/http"
	"slices"
	"testing"
)

type archivedCosts struct {
	TotalCents int64 `json:"total_cents"`
	ByVehicle  []struct {
		VehicleID int64 `json:"vehicle_id"`
	} `json:"by_vehicle"`
}

func (r archivedCosts) vehicles() []int64 {
	ids := []int64{}
	for _, v := range r.ByVehicle {
		ids = append(ids, v.VehicleID)
	}
	return ids
}

// TestCostReportArchivedFilter covers the archived parameter of the cost
// report (#257): all is the default, a single vehicle's report ignores it.
func TestCostReportArchivedFilter(t *testing.T) {
	e := newEnv(t)
	c := e.admin()
	active, archived := createVehicle(t, c, 1000).ID, createVehicle(t, c, 1000).ID
	for id, cents := range map[int64]int64{active: 1000, archived: 200} {
		c.call(http.MethodPost, "/vehicles/"+itoa(id)+"/accessories", map[string]any{
			"name": "Tow bar", "installed_on": "2026-09-01", "part_cost_cents": cents,
		}, http.StatusCreated, nil)
	}
	c.call(http.MethodPost, "/vehicles/"+itoa(archived)+"/archive", nil, http.StatusOK, nil)

	const path = "/reports/costs?from=2026-01-01&to=2026-12-31"
	check := func(query string, total int64, ids ...int64) {
		t.Helper()
		var rep archivedCosts
		c.call(http.MethodGet, path+query, nil, http.StatusOK, &rep)
		if rep.TotalCents != total || !slices.Equal(rep.vehicles(), ids) {
			t.Errorf("%q: total %d, vehicles %v; want %d, %v", query, rep.TotalCents, rep.vehicles(), total, ids)
		}
	}
	check("", 1200, active, archived)
	check("&archived=", 1200, active, archived)
	check("&archived=all", 1200, active, archived)
	check("&archived=false", 1000, active)
	check("&archived=true", 200, archived)
	check("&archived=false&vehicle_id="+itoa(archived), 200)

	for _, q := range []string{"&archived=yes", "&archived=yes&vehicle_id=" + itoa(active)} {
		if code := c.errorCode(http.MethodGet, path+q, nil, http.StatusBadRequest); code != "request.malformed" {
			t.Errorf("%q: code %q", q, code)
		}
	}

	// Without any active vehicle the report is empty, not garage-wide.
	c.call(http.MethodPost, "/vehicles/"+itoa(active)+"/archive", nil, http.StatusOK, nil)
	var rep archivedCosts
	c.call(http.MethodGet, path+"&archived=false", nil, http.StatusOK, &rep)
	if rep.TotalCents != 0 || rep.ByVehicle == nil || len(rep.ByVehicle) != 0 {
		t.Errorf("all archived: %+v", rep)
	}
}

// TestCostReportArchivedFilterScope checks that no archived value shows a
// user vehicles they can't see, whether those are active or archived.
func TestCostReportArchivedFilterScope(t *testing.T) {
	_, adm, scoped, _, _, a, b := accessUsers(t)
	check := func(archived string, want ...int64) {
		t.Helper()
		var rep archivedCosts
		scoped.call(http.MethodGet, "/reports/costs?from=2026-01-01&to=2026-12-31&archived="+archived, nil, http.StatusOK, &rep)
		if !slices.Equal(rep.vehicles(), want) || (len(want) == 0) != (rep.TotalCents == 0) {
			t.Errorf("archived=%s: total %d, vehicles %v; want %v", archived, rep.TotalCents, rep.vehicles(), want)
		}
	}
	check("all", a.vehicle)
	check("false", a.vehicle)
	check("true")

	adm.call(http.MethodPost, "/vehicles/"+itoa(b.vehicle)+"/archive", nil, http.StatusOK, nil)
	check("all", a.vehicle)
	check("false", a.vehicle)
	check("true")

	adm.call(http.MethodPost, "/vehicles/"+itoa(a.vehicle)+"/archive", nil, http.StatusOK, nil)
	check("all", a.vehicle)
	check("false")
	check("true", a.vehicle)
}
