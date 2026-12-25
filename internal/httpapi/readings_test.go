package httpapi

import (
	"math"
	"net/http"
	"strings"
	"testing"

	"github.com/app-torq/torq/internal/auth"
)

// Corrected and deleted readings (#80).

type vehicleOut struct {
	Vehicle   vehicleJSON `json:"vehicle"`
	Reminders []any       `json:"reminders"`
}

func odometerReadings(t *testing.T, c *client, vehicleID int64) []readingJSON {
	t.Helper()
	var rs listResponse[readingJSON]
	c.call(http.MethodGet, "/vehicles/"+itoa(vehicleID)+"/odometer-readings", nil, http.StatusOK, &rs)
	return rs.Items
}

func TestCorrectAndDeleteOdometerReadings(t *testing.T) {
	e := newEnv(t)
	c := e.admin()
	v := createVehicle(t, c, 150000)
	base := "/vehicles/" + itoa(v.ID)
	c.call(http.MethodPost, base+"/odometer", map[string]any{"odometer_km": 1520300, "reading_date": "2026-10-20", "confirm_large_jump": true}, http.StatusOK, nil)
	c.call(http.MethodPost, base+"/odometer", map[string]any{"odometer_km": 1520400, "confirm_large_jump": true}, http.StatusOK, nil)
	rs := odometerReadings(t, c, v.ID)
	// The initial reading is dated on the day the vehicle was created.
	newest, typo := rs[0], rs[2]
	if typo.OdometerKm != 1520300 || typo.CorrectedAt != nil {
		t.Fatalf("readings %+v", rs)
	}

	// Correct the older typo: the current odometer stays with the newest reading.
	var out vehicleOut
	c.call(http.MethodPatch, base+"/odometer-readings/"+itoa(typo.ID), map[string]any{"odometer_km": 152030}, http.StatusOK, &out)
	if out.Vehicle.CurrentOdometerKm != 1520400 || out.Reminders == nil {
		t.Fatalf("after correction %+v", out.Vehicle)
	}
	// Correct the newest one: lowering needs confirmation.
	path := base + "/odometer-readings/" + itoa(newest.ID)
	if code := c.errorCode(http.MethodPatch, path, map[string]any{"odometer_km": 152040}, http.StatusConflict); code != "odometer.decrease_requires_confirmation" {
		t.Fatalf("code %q", code)
	}
	c.call(http.MethodPatch, path, map[string]any{"odometer_km": 152040, "confirm_decrease": true}, http.StatusOK, &out)
	if out.Vehicle.CurrentOdometerKm != 152040 {
		t.Fatalf("current %d", out.Vehicle.CurrentOdometerKm)
	}
	if code := c.errorCode(http.MethodPatch, path, map[string]any{"reading_date": "2026-11-01"}, http.StatusUnprocessableEntity); code != "validation.failed" {
		t.Fatalf("future date %q", code)
	}

	// Delete: without a body when nothing goes down, with confirm_decrease otherwise.
	if code := c.errorCode(http.MethodDelete, path, nil, http.StatusConflict); code != "odometer.decrease_requires_confirmation" {
		t.Fatalf("delete code %q", code)
	}
	c.call(http.MethodDelete, path, map[string]any{"confirm_decrease": true}, http.StatusOK, &out)
	if out.Vehicle.CurrentOdometerKm != 150000 {
		t.Fatalf("after delete %d", out.Vehicle.CurrentOdometerKm)
	}
	if code := c.errorCode(http.MethodDelete, path, map[string]any{"confirm_decrease": true}, http.StatusNotFound); code != "not_found" {
		t.Fatalf("deleted twice %q", code)
	}

	// Marking off: deleted rows hidden, no trail.
	rs = odometerReadings(t, c, v.ID)
	if len(rs) != 2 || rs[0].OriginalOdometerKm != nil || rs[0].CorrectedAt != nil || rs[0].DeletedAt != nil {
		t.Fatalf("marking off %+v", rs)
	}
	// Marking on: the full trail, including corrections made before.
	c.call(http.MethodPatch, "/settings/instance", map[string]any{"mark_reading_corrections": true}, http.StatusOK, nil)
	rs = odometerReadings(t, c, v.ID)
	if len(rs) != 3 || rs[0].DeletedAt == nil || rs[0].OriginalOdometerKm == nil || *rs[0].OriginalOdometerKm != 1520400 {
		t.Fatalf("marking on %+v", rs)
	}
	if rs[2].OriginalOdometerKm == nil || *rs[2].OriginalOdometerKm != 1520300 || rs[2].OriginalReadingDate == nil || *rs[2].OriginalReadingDate != "2026-10-20" {
		t.Fatalf("corrected row %+v", rs[2])
	}
	var settings instanceSettingsJSON
	c.call(http.MethodGet, "/settings/instance", nil, http.StatusOK, &settings)
	if !settings.MarkReadingCorrections {
		t.Fatal("setting not saved")
	}

	// The last reading stays.
	c.call(http.MethodDelete, base+"/odometer-readings/"+itoa(rs[2].ID), nil, http.StatusOK, nil)
	if code := c.errorCode(http.MethodDelete, base+"/odometer-readings/"+itoa(rs[1].ID), map[string]any{"confirm_decrease": true}, http.StatusConflict); code != "odometer.last_reading" {
		t.Fatalf("last %q", code)
	}
}

func TestLinkedOdometerReading(t *testing.T) {
	e := newEnv(t)
	c := e.admin()
	v := createVehicle(t, c, 1000)
	var cats struct {
		Items []categoryJSON `json:"items"`
	}
	c.call(http.MethodGet, "/service-categories", nil, http.StatusOK, &cats)
	var log struct {
		ServiceLog serviceLogJSON `json:"service_log"`
	}
	c.call(http.MethodPost, "/service-logs", map[string]any{
		"vehicle_id": v.ID, "service_date": "2026-10-30", "odometer_km": 1200, "items": []map[string]any{{"category_id": cats.Items[0].ID}},
	}, http.StatusCreated, &log)
	rs := odometerReadings(t, c, v.ID)
	if rs[0].ServiceLogID == nil || *rs[0].ServiceLogID != log.ServiceLog.ID {
		t.Fatalf("link %+v", rs[0])
	}
	path := "/vehicles/" + itoa(v.ID) + "/odometer-readings/" + itoa(rs[0].ID)
	if code := c.errorCode(http.MethodPatch, path, map[string]any{"odometer_km": 1100}, http.StatusConflict); code != "odometer.reading_linked" {
		t.Fatalf("patch %q", code)
	}
	if code := c.errorCode(http.MethodDelete, path, nil, http.StatusConflict); code != "odometer.reading_linked" {
		t.Fatalf("delete %q", code)
	}
	// A reading of another vehicle is not found through this one.
	other := createVehicle(t, c, 5)
	if code := c.errorCode(http.MethodDelete, "/vehicles/"+itoa(other.ID)+"/odometer-readings/"+itoa(rs[0].ID), nil, http.StatusNotFound); code != "not_found" {
		t.Fatalf("other vehicle %q", code)
	}
}

func TestDeletedReadingLeavesCostDistance(t *testing.T) {
	e := newEnv(t)
	c := e.admin()
	v := createVehicle(t, c, 1000)
	base := "/vehicles/" + itoa(v.ID)
	c.call(http.MethodPost, base+"/odometer", map[string]any{"odometer_km": 1500, "reading_date": "2026-10-10"}, http.StatusOK, nil)
	c.call(http.MethodPost, base+"/odometer", map[string]any{"odometer_km": 2000}, http.StatusOK, nil)
	distance := func() int64 {
		var costs struct {
			DistanceKm *int64 `json:"distance_km"`
		}
		c.call(http.MethodGet, "/reports/costs?vehicle_id="+itoa(v.ID)+"&from=2026-10-11&to=2026-12-31", nil, http.StatusOK, &costs)
		if costs.DistanceKm == nil {
			return 0
		}
		return *costs.DistanceKm
	}
	// Readings 1000 (initial) and 2000 (today) are in the period.
	if d := distance(); d != 1000 {
		t.Fatalf("before %d", d)
	}
	rs := odometerReadings(t, c, v.ID)
	c.call(http.MethodDelete, base+"/odometer-readings/"+itoa(rs[0].ID), map[string]any{"confirm_decrease": true}, http.StatusOK, nil)
	if d := distance(); d != 0 {
		t.Fatalf("after delete %d", d)
	}
}

func TestCorrectHourMeterReadings(t *testing.T) {
	e := newEnv(t)
	c := e.admin()
	v := createVehicle(t, c, 1000)
	var meter struct {
		HourMeter hourMeterJSON `json:"hour_meter"`
	}
	c.call(http.MethodPost, "/vehicles/"+itoa(v.ID)+"/hour-meters", map[string]any{"name": "Engine", "hours": 100}, http.StatusCreated, &meter)
	base := "/hour-meters/" + itoa(meter.HourMeter.ID)
	c.call(http.MethodPost, base+"/readings", map[string]any{"hours": 1200, "confirm_large_jump": true}, http.StatusOK, nil)
	var rs listResponse[hoursReadingJSON]
	c.call(http.MethodGet, base+"/readings", nil, http.StatusOK, &rs)
	path := base + "/readings/" + itoa(rs.Items[0].ID)
	if code := c.errorCode(http.MethodPatch, path, map[string]any{"hours": 120.5}, http.StatusConflict); code != "hour_meter.decrease_requires_confirmation" {
		t.Fatalf("code %q", code)
	}
	if code := c.errorCode(http.MethodPatch, path, map[string]any{"hours": -1}, http.StatusUnprocessableEntity); code != "validation.failed" {
		t.Fatalf("negative %q", code)
	}
	c.call(http.MethodPatch, path, map[string]any{"hours": 120.5, "confirm_decrease": true}, http.StatusOK, nil)
	c.call(http.MethodPatch, "/settings/instance", map[string]any{"mark_reading_corrections": true}, http.StatusOK, nil)
	c.call(http.MethodGet, base+"/readings", nil, http.StatusOK, &rs)
	if rs.Items[0].Hours != 120.5 || rs.Items[0].OriginalHours == nil || *rs.Items[0].OriginalHours != 1200 {
		t.Fatalf("readings %+v", rs.Items)
	}
	c.call(http.MethodDelete, path, map[string]any{"confirm_decrease": true}, http.StatusOK, nil)
	if code := c.errorCode(http.MethodDelete, base+"/readings/"+itoa(rs.Items[1].ID), nil, http.StatusConflict); code != "hour_meter.last_reading" {
		t.Fatalf("last %q", code)
	}
}

func TestReadingNotesAndPreviousReading(t *testing.T) {
	e := newEnv(t)
	adm := e.admin()
	v := createVehicle(t, adm, 1000)
	base := "/vehicles/" + itoa(v.ID)
	adm.call(http.MethodPost, base+"/odometer", map[string]any{"odometer_km": 2000, "confirm_large_jump": true}, http.StatusOK, nil)
	adm.call(http.MethodPost, base+"/odometer", map[string]any{"odometer_km": 3000}, http.StatusOK, nil)
	rs := odometerReadings(t, adm, v.ID)
	path := base + "/odometer-readings/" + itoa(rs[0].ID)

	// Below the reading before: the error names it.
	var conflict struct {
		Error struct {
			Code   string         `json:"code"`
			Params map[string]any `json:"params"`
		} `json:"error"`
	}
	adm.call(http.MethodPatch, path, map[string]any{"odometer_km": 1500}, http.StatusConflict, &conflict)
	if p := conflict.Error.Params; conflict.Error.Code != "odometer.decrease_requires_confirmation" || p["previous_km"] != float64(2000) || p["previous_date"] == nil {
		t.Fatalf("conflict %+v", conflict.Error)
	}
	adm.call(http.MethodPatch, path, map[string]any{"odometer_km": 1500, "note": "Replaced the instrument cluster", "confirm_decrease": true}, http.StatusOK, nil)
	if r := odometerReadings(t, adm, v.ID); r[1].Note != "Replaced the instrument cluster" && r[0].Note != "Replaced the instrument cluster" {
		t.Fatalf("note %+v", r)
	}
	if code := adm.errorCode(http.MethodPatch, path, map[string]any{"note": strings.Repeat("x", 201)}, http.StatusUnprocessableEntity); code != "validation.failed" {
		t.Fatalf("long note %q", code)
	}

	// Without notes.view the note is neither shown nor changed.
	noNotes := roleUser(t, e, adm, "NoNotes", without(auth.PermNotesView))
	for _, r := range odometerReadings(t, noNotes, v.ID) {
		if r.Note != "" {
			t.Fatalf("note shown without notes.view: %+v", r)
		}
	}
	noNotes.call(http.MethodPatch, path, map[string]any{"note": ""}, http.StatusOK, nil)
	found := false
	for _, r := range odometerReadings(t, adm, v.ID) {
		found = found || r.Note == "Replaced the instrument cluster"
	}
	if !found {
		t.Fatal("note changed without notes.view")
	}

	// Hour meter quick updates take a note.
	var meter struct {
		HourMeter hourMeterJSON `json:"hour_meter"`
	}
	adm.call(http.MethodPost, base+"/hour-meters", map[string]any{"name": "Engine", "hours": 1000}, http.StatusCreated, &meter)
	adm.call(http.MethodPost, "/hour-meters/"+itoa(meter.HourMeter.ID)+"/readings", map[string]any{"hours": 2, "note": "New engine", "confirm_decrease": true}, http.StatusOK, nil)
	var hrs listResponse[hoursReadingJSON]
	adm.call(http.MethodGet, "/hour-meters/"+itoa(meter.HourMeter.ID)+"/readings", nil, http.StatusOK, &hrs)
	if len(hrs.Items) != 2 || hrs.Items[1].Hours != 2 || hrs.Items[1].Note != "New engine" {
		t.Fatalf("hours note %+v", hrs.Items)
	}
}

// readingHistory is one of the two reading histories, for tests that hold for
// both: values are kilometres or tenths of an hour.
type readingHistory struct {
	c      *client
	path   string
	insert func(date string, value int64, deletedAt any)
}

// historyItem is an odometer or hour meter reading of a history response.
type historyItem struct {
	OdometerKm         int64    `json:"odometer_km"`
	PreviousOdometerKm *int64   `json:"previous_odometer_km"`
	Hours              float64  `json:"hours"`
	PreviousHours      *float64 `json:"previous_hours"`
	DeletedAt          *string  `json:"deleted_at"`
}

// list returns the history as "value<previous" ("-" without a previous value,
// "x" in front of deleted readings) and the total.
func (h readingHistory) list(query string) (string, int64) {
	h.c.e.t.Helper()
	var rs listResponse[historyItem]
	h.c.call(http.MethodGet, h.path+query, nil, http.StatusOK, &rs)
	out := make([]string, 0, len(rs.Items))
	for _, it := range rs.Items {
		value, previous := it.OdometerKm+int64(math.Round(it.Hours*10)), "-"
		if it.PreviousOdometerKm != nil {
			previous = itoa(*it.PreviousOdometerKm)
		} else if it.PreviousHours != nil {
			previous = itoa(int64(math.Round(*it.PreviousHours * 10)))
		}
		s := itoa(value) + "<" + previous
		if it.DeletedAt != nil {
			s = "x" + s
		}
		out = append(out, s)
	}
	return strings.Join(out, " "), rs.Total
}

// forBothHistories runs test on an odometer and on an hour meter history, each
// starting with an initial reading of 1000 on 2026-10-30.
func forBothHistories(t *testing.T, test func(t *testing.T, h readingHistory)) {
	insertInto := func(t *testing.T, e *env, query string, id int64) func(string, int64, any) {
		return func(date string, value int64, deletedAt any) {
			t.Helper()
			if _, err := e.db.Writer.Exec(query, id, date, value, deletedAt); err != nil {
				t.Fatal(err)
			}
		}
	}
	t.Run("odometer", func(t *testing.T) {
		e := newEnv(t)
		c := e.admin()
		v := createVehicle(t, c, 1000)
		test(t, readingHistory{c: c, path: "/vehicles/" + itoa(v.ID) + "/odometer-readings", insert: insertInto(t, e,
			`INSERT INTO odometer_readings (vehicle_id, reading_date, odometer_km, deleted_at, source, created_at) VALUES (?, ?, ?, ?, 'quick_update', '2026-10-30T00:00:00Z')`, v.ID)})
	})
	t.Run("hours", func(t *testing.T) {
		e := newEnv(t)
		c := e.admin()
		v := createVehicle(t, c, 1000)
		var meter struct {
			HourMeter hourMeterJSON `json:"hour_meter"`
		}
		c.call(http.MethodPost, "/vehicles/"+itoa(v.ID)+"/hour-meters", map[string]any{"name": "Engine", "hours": 100}, http.StatusCreated, &meter)
		test(t, readingHistory{c: c, path: "/hour-meters/" + itoa(meter.HourMeter.ID) + "/readings", insert: insertInto(t, e,
			`INSERT INTO hour_meter_readings (hour_meter_id, reading_date, hours_tenths, deleted_at, source, created_at) VALUES (?, ?, ?, ?, 'quick_update', '2026-10-30T00:00:00Z')`, meter.HourMeter.ID)})
	})
}

func TestReadingsPagingAndPreviousValue(t *testing.T) {
	forBothHistories(t, func(t *testing.T, h readingHistory) {
		h.insert("2026-01-01", 0, nil)
		h.insert("2026-02-01", 100, nil)
		h.insert("2026-03-01", 500, "2026-10-30T00:00:00Z")
		// Same date: ordered by value, then id.
		h.insert("2026-03-02", 300, nil)
		h.insert("2026-03-02", 200, nil)
		h.insert("2026-03-02", 200, nil)
		// Lower than the reading before.
		h.insert("2026-04-01", 50, nil)

		check := func(query, want string, wantTotal int64) {
			t.Helper()
			if got, total := h.list(query); got != want || total != wantTotal {
				t.Errorf("%q: got %s (total %d), want %s (total %d)", query, got, total, want, wantTotal)
			}
		}
		check("", "1000<50 50<300 300<200 200<200 200<100 100<0 0<-", 7)
		check("?limit=2", "1000<50 50<300", 7)
		check("?limit=2&offset=2", "300<200 200<200", 7)
		check("?limit=2&offset=6", "0<-", 7)
		check("?limit=2&offset=7", "", 7)
		check("?offset=5", "100<0 0<-", 7)
		check("?from=2026-03-02&to=2026-04-01", "50<300 300<200 200<200 200<100", 4)
		check("?from=2026-03-02&to=2026-04-01&limit=1&offset=3", "200<100", 4)

		for _, q := range []string{"limit=0", "limit=201", "limit=x", "offset=-1", "offset=x"} {
			if code := h.c.errorCode(http.MethodGet, h.path+"?"+q, nil, http.StatusBadRequest); code != "request.malformed" {
				t.Errorf("%s: code %q", q, code)
			}
		}

		// With marking on, deleted readings are listed and counted, but have no
		// previous value and are nobody's previous reading.
		h.c.call(http.MethodPatch, "/settings/instance", map[string]any{"mark_reading_corrections": true}, http.StatusOK, nil)
		check("", "1000<50 50<300 300<200 200<200 200<100 x500<- 100<0 0<-", 8)
		check("?limit=1&offset=5", "x500<-", 8)
	})
}

func TestReadingsWithoutLimit(t *testing.T) {
	forBothHistories(t, func(t *testing.T, h readingHistory) {
		for i := range int64(504) {
			h.insert("2026-01-01", i, nil)
		}
		count := func(query string) (int, int64) {
			items, total := h.list(query)
			return len(strings.Fields(items)), total
		}
		if n, total := count(""); n != 500 || total != 505 {
			t.Fatalf("got %d items, total %d", n, total)
		}
		if n, total := count("?offset=500"); n != 5 || total != 505 {
			t.Fatalf("offset: got %d items, total %d", n, total)
		}
		if items, _ := h.list("?limit=1&offset=499"); items != "5<4" {
			t.Fatalf("boundary %s", items)
		}
	})
}
