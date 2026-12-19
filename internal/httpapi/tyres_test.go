package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/app-torq/torq/internal/auth"
)

type tyreSetResp struct {
	TyreSet tyreSetJSON `json:"tyre_set"`
}

type tyreSetListResp struct {
	Items []tyreSetJSON `json:"items"`
}

type tyreSwapResp struct {
	TyreSwap tyreSwapJSON `json:"tyre_swap"`
}

type tyreSwapListResp struct {
	Items []tyreSwapJSON `json:"items"`
}

type tyreTreadResp struct {
	Measurement tyreTreadJSON `json:"measurement"`
}

type tyreTreadListResp struct {
	Items []tyreTreadJSON `json:"items"`
}

func TestTyreSetsCRUD(t *testing.T) {
	e := newEnv(t)
	adm := e.admin()
	v := createVehicle(t, adm, 50000)
	base := "/vehicles/" + itoa(v.ID) + "/tyre-sets"

	var list tyreSetListResp
	adm.call(http.MethodGet, base, nil, http.StatusOK, &list)
	if len(list.Items) != 0 {
		t.Fatalf("expected empty list, got %+v", list.Items)
	}

	var created tyreSetResp
	adm.call(http.MethodPost, base, map[string]any{
		"name":                "Summer Performance",
		"season":              "summer",
		"brand":               "Michelin",
		"model":               "Pilot Sport 5",
		"size_front":          "225/40 R18",
		"size_rear":           "255/35 R18",
		"dot_front":           "1224",
		"dot_rear":            "5324",
		"wheel_details":       "BMW Style 791M",
		"storage_location":    "Garage rack",
		"purchase_date":       "2025-04-01",
		"purchase_cost_cents": 120000,
		"notes":               "Balanced at delivery",
	}, http.StatusCreated, &created)

	s := created.TyreSet
	if s.Name != "Summer Performance" || s.Season != "summer" || s.DotFront != "1224" || s.DotRear != "5324" ||
		s.Mounted || s.DistanceKm == nil || *s.DistanceKm != 0 || s.TreadCount != 0 || s.LatestTread != nil ||
		s.PurchaseCostCents == nil || *s.PurchaseCostCents != 120000 {
		t.Fatalf("unexpected created tyre set: %+v", s)
	}

	path := "/tyre-sets/" + itoa(s.ID)
	var got tyreSetResp
	adm.call(http.MethodGet, path, nil, http.StatusOK, &got)
	if got.TyreSet.ID != s.ID || got.TyreSet.StorageLocation != "Garage rack" {
		t.Fatalf("unexpected get tyre set: %+v", got.TyreSet)
	}

	adm.call(http.MethodGet, base, nil, http.StatusOK, &list)
	if len(list.Items) != 1 || list.Items[0].ID != s.ID {
		t.Fatalf("unexpected list tyre sets: %+v", list.Items)
	}

	// Replace & retire/unretire.
	adm.call(http.MethodPut, path, map[string]any{
		"name":      "Summer Performance v2",
		"season":    "all_season",
		"dot_front": "0125",
		"retired":   true,
	}, http.StatusOK, &got)
	if got.TyreSet.Name != "Summer Performance v2" || got.TyreSet.Season != "all_season" ||
		!got.TyreSet.Retired || got.TyreSet.PurchaseCostCents != nil || got.TyreSet.Notes != "" {
		t.Fatalf("unexpected replaced tyre set: %+v", got.TyreSet)
	}

	adm.call(http.MethodPut, path, map[string]any{
		"name":    "Summer Performance v2",
		"season":  "summer",
		"retired": false,
	}, http.StatusOK, &got)
	if got.TyreSet.Retired {
		t.Fatal("expected unretired set")
	}

	// Validation errors.
	var bad struct {
		Error struct {
			Code   string            `json:"code"`
			Fields map[string]string `json:"fields"`
		} `json:"error"`
	}
	adm.call(http.MethodPost, base, map[string]any{
		"name":                "",
		"season":              "spring",
		"dot_front":           "0024",
		"dot_rear":            "5424",
		"purchase_cost_cents": -10,
	}, http.StatusUnprocessableEntity, &bad)
	if bad.Error.Code != "validation.failed" ||
		bad.Error.Fields["name"] != "validation.required" ||
		bad.Error.Fields["season"] != "validation.invalid_choice" ||
		bad.Error.Fields["dot_front"] != "tyres.dot_invalid" ||
		bad.Error.Fields["dot_rear"] != "tyres.dot_invalid" ||
		bad.Error.Fields["purchase_cost_cents"] != "validation.non_negative" {
		t.Fatalf("unexpected validation fields: %+v", bad.Error)
	}

	// Missing vehicle / missing set.
	if code := adm.errorCode(http.MethodGet, "/vehicles/999999/tyre-sets", nil, http.StatusNotFound); code != "not_found" {
		t.Fatalf("missing vehicle code = %q", code)
	}
	if code := adm.errorCode(http.MethodGet, "/tyre-sets/999999", nil, http.StatusNotFound); code != "not_found" {
		t.Fatalf("missing set code = %q", code)
	}

	// Delete set.
	adm.call(http.MethodDelete, path, nil, http.StatusNoContent, nil)
	if code := adm.errorCode(http.MethodGet, path, nil, http.StatusNotFound); code != "not_found" {
		t.Fatalf("deleted set code = %q", code)
	}

	// Deleting vehicle cascades tyre sets.
	adm.call(http.MethodPost, base, map[string]any{"name": "Temp", "season": "winter"}, http.StatusCreated, &created)
	adm.call(http.MethodDelete, "/vehicles/"+itoa(v.ID), map[string]any{"confirm_name": "Mercedes-Benz C 220 CDI"}, http.StatusNoContent, nil)
	if code := adm.errorCode(http.MethodGet, "/tyre-sets/"+itoa(created.TyreSet.ID), nil, http.StatusNotFound); code != "not_found" {
		t.Fatalf("cascaded set code = %q", code)
	}
}

func TestTyreSwapsAndDistance(t *testing.T) {
	e := newEnv(t)
	adm := e.admin()
	v := createVehicle(t, adm, 50000)
	setsBase := "/vehicles/" + itoa(v.ID) + "/tyre-sets"
	swapsBase := "/vehicles/" + itoa(v.ID) + "/tyre-swaps"

	var summerResp, winterResp tyreSetResp
	adm.call(http.MethodPost, setsBase, map[string]any{"name": "Summer", "season": "summer"}, http.StatusCreated, &summerResp)
	adm.call(http.MethodPost, setsBase, map[string]any{"name": "Winter", "season": "winter"}, http.StatusCreated, &winterResp)
	summerID, winterID := summerResp.TyreSet.ID, winterResp.TyreSet.ID

	// Mount summer at 50000.
	var sw1 tyreSwapResp
	adm.call(http.MethodPost, swapsBase, map[string]any{
		"mounted_set_id": summerID,
		"swapped_on":     "2026-04-01",
		"odometer_km":    50000,
		"notes":          "Torqued to 120 Nm",
	}, http.StatusCreated, &sw1)
	if sw1.TyreSwap.MountedSetName != "Summer" || sw1.TyreSwap.UnmountedSetID != nil {
		t.Fatalf("unexpected sw1: %+v", sw1.TyreSwap)
	}

	// Cannot retire currently mounted set.
	var bad struct {
		Error struct {
			Fields map[string]string `json:"fields"`
		} `json:"error"`
	}
	adm.call(http.MethodPut, "/tyre-sets/"+itoa(summerID), map[string]any{
		"name": "Summer", "season": "summer", "retired": true,
	}, http.StatusUnprocessableEntity, &bad)
	if bad.Error.Fields["retired"] != "tyres.cannot_retire_mounted" {
		t.Fatalf("expected tyres.cannot_retire_mounted, got %+v", bad.Error.Fields)
	}

	// Swap to winter at 58000 (auto-unmounts summer).
	var sw2 tyreSwapResp
	adm.call(http.MethodPost, swapsBase, map[string]any{
		"mounted_set_id": winterID,
		"swapped_on":     "2026-10-01",
		"odometer_km":    58000,
	}, http.StatusCreated, &sw2)
	if sw2.TyreSwap.UnmountedSetID == nil || *sw2.TyreSwap.UnmountedSetID != summerID ||
		sw2.TyreSwap.UnmountedSetName != "Summer" || sw2.TyreSwap.MountedSetName != "Winter" {
		t.Fatalf("expected auto-unmount of Summer, got %+v", sw2.TyreSwap)
	}

	// Advance vehicle odometer to 61000.
	adm.call(http.MethodPost, "/vehicles/"+itoa(v.ID)+"/odometer", map[string]any{"odometer_km": 61000}, http.StatusOK, nil)

	var sets tyreSetListResp
	adm.call(http.MethodGet, setsBase, nil, http.StatusOK, &sets)
	byID := map[int64]tyreSetJSON{}
	for _, s := range sets.Items {
		byID[s.ID] = s
	}
	if byID[summerID].Mounted || *byID[summerID].DistanceKm != 8000 {
		t.Fatalf("summer stats = %+v", byID[summerID])
	}
	if !byID[winterID].Mounted || *byID[winterID].DistanceKm != 3000 {
		t.Fatalf("winter stats = %+v", byID[winterID])
	}

	// Edit swap 2 odometer to 59000 -> summer 9000, winter 2000.
	var edited tyreSwapResp
	adm.call(http.MethodPut, "/tyre-swaps/"+itoa(sw2.TyreSwap.ID), map[string]any{
		"mounted_set_id":   winterID,
		"unmounted_set_id": summerID,
		"swapped_on":       "2026-10-01",
		"odometer_km":      59000,
		"notes":            "Corrected reading",
	}, http.StatusOK, &edited)
	if *edited.TyreSwap.OdometerKm != 59000 || edited.TyreSwap.Notes != "Corrected reading" {
		t.Fatalf("unexpected edited swap: %+v", edited.TyreSwap)
	}

	adm.call(http.MethodGet, "/tyre-sets/"+itoa(summerID), nil, http.StatusOK, &summerResp)
	adm.call(http.MethodGet, "/tyre-sets/"+itoa(winterID), nil, http.StatusOK, &winterResp)
	if *summerResp.TyreSet.DistanceKm != 9000 || *winterResp.TyreSet.DistanceKm != 2000 {
		t.Fatalf("recalculated distances: summer=%d winter=%d", *summerResp.TyreSet.DistanceKm, *winterResp.TyreSet.DistanceKm)
	}

	// Unmount winter without mounting another set.
	var sw3 tyreSwapResp
	adm.call(http.MethodPost, swapsBase, map[string]any{
		"unmounted_set_id": winterID,
		"swapped_on":       "2026-10-15",
		"odometer_km":      61000,
	}, http.StatusCreated, &sw3)

	var swaps tyreSwapListResp
	adm.call(http.MethodGet, swapsBase, nil, http.StatusOK, &swaps)
	if len(swaps.Items) != 3 || swaps.Items[0].ID != sw3.TyreSwap.ID {
		t.Fatalf("unexpected swap list (newest first): %+v", swaps.Items)
	}

	// Delete unmount swap -> winter is mounted again.
	adm.call(http.MethodDelete, "/tyre-swaps/"+itoa(sw3.TyreSwap.ID), nil, http.StatusNoContent, nil)
	adm.call(http.MethodGet, "/tyre-sets/"+itoa(winterID), nil, http.StatusOK, &winterResp)
	if !winterResp.TyreSet.Mounted {
		t.Fatal("expected winter to be mounted after deleting unmount event")
	}

	// Deleting summer clears its reference from sw2 and deletes sw1 (orphaned).
	adm.call(http.MethodDelete, "/tyre-sets/"+itoa(summerID), nil, http.StatusNoContent, nil)
	adm.call(http.MethodGet, swapsBase, nil, http.StatusOK, &swaps)
	if len(swaps.Items) != 1 || swaps.Items[0].ID != sw2.TyreSwap.ID || swaps.Items[0].UnmountedSetID != nil {
		t.Fatalf("expected only sw2 without unmounted_set_id, got %+v", swaps.Items)
	}
}

func TestTyreTreadCarAndMotorcycle(t *testing.T) {
	e := newEnv(t)
	adm := e.admin()
	car := createVehicle(t, adm, 50000)

	var carSet tyreSetResp
	adm.call(http.MethodPost, "/vehicles/"+itoa(car.ID)+"/tyre-sets", map[string]any{
		"name": "Car Summer", "season": "summer",
	}, http.StatusCreated, &carSet)
	treadBase := "/tyre-sets/" + itoa(carSet.TyreSet.ID) + "/tread"

	var t1, t2 tyreTreadResp
	adm.call(http.MethodPost, treadBase, map[string]any{
		"measured_on":    "2026-04-15",
		"odometer_km":    51000,
		"front_left_mm":  6.8,
		"front_right_mm": 6.7,
		"rear_left_mm":   7.1,
		"rear_right_mm":  7.0,
		"notes":          "Spring check",
	}, http.StatusCreated, &t1)
	if t1.Measurement.MinDepthMM == nil || *t1.Measurement.MinDepthMM != 6.7 {
		t.Fatalf("unexpected min_depth_mm: %+v", t1.Measurement)
	}

	adm.call(http.MethodPost, treadBase, map[string]any{
		"measured_on":    "2026-10-01",
		"odometer_km":    58000,
		"front_left_mm":  3.2,
		"front_right_mm": 3.4,
		"rear_left_mm":   4.8,
		"rear_right_mm":  4.9,
	}, http.StatusCreated, &t2)

	var treads tyreTreadListResp
	adm.call(http.MethodGet, treadBase, nil, http.StatusOK, &treads)
	if len(treads.Items) != 2 || treads.Items[0].ID != t2.Measurement.ID {
		t.Fatalf("expected newest first tread list, got %+v", treads.Items)
	}

	adm.call(http.MethodGet, "/tyre-sets/"+itoa(carSet.TyreSet.ID), nil, http.StatusOK, &carSet)
	if carSet.TyreSet.TreadCount != 2 || carSet.TyreSet.LatestTread == nil || carSet.TyreSet.LatestTread.ID != t2.Measurement.ID {
		t.Fatalf("expected latest tread t2, got %+v", carSet.TyreSet)
	}

	// Edit t2.
	adm.call(http.MethodPut, "/tyre-tread/"+itoa(t2.Measurement.ID), map[string]any{
		"measured_on":    "2026-10-01",
		"front_left_mm":  3.5,
		"front_right_mm": 3.6,
		"notes":          "Re-measured",
	}, http.StatusOK, &t2)
	if *t2.Measurement.FrontLeftMM != 3.5 || *t2.Measurement.MinDepthMM != 3.5 || t2.Measurement.Notes != "Re-measured" {
		t.Fatalf("unexpected edited tread: %+v", t2.Measurement)
	}

	// Delete t2 -> latest_tread reverts to t1.
	adm.call(http.MethodDelete, "/tyre-tread/"+itoa(t2.Measurement.ID), nil, http.StatusNoContent, nil)
	adm.call(http.MethodGet, "/tyre-sets/"+itoa(carSet.TyreSet.ID), nil, http.StatusOK, &carSet)
	if carSet.TyreSet.TreadCount != 1 || carSet.TyreSet.LatestTread == nil || carSet.TyreSet.LatestTread.ID != t1.Measurement.ID {
		t.Fatalf("expected latest tread t1 after delete, got %+v", carSet.TyreSet)
	}

	// Missing position error on car uses front_left_mm.
	var bad struct {
		Error struct {
			Fields map[string]string `json:"fields"`
		} `json:"error"`
	}
	adm.call(http.MethodPost, treadBase, map[string]any{"measured_on": "2026-10-02"}, http.StatusUnprocessableEntity, &bad)
	if bad.Error.Fields["front_left_mm"] != "validation.required" {
		t.Fatalf("expected front_left_mm required, got %+v", bad.Error.Fields)
	}

	// Motorcycle without odometer, with hour meter.
	var moto vehicleResp
	adm.call(http.MethodPost, "/vehicles", map[string]any{
		"vehicle_type": "motorcycle",
		"make":         "KTM",
		"model":        "350 EXC-F",
		"has_odometer": false,
		"hour_meters":  []map[string]any{{"name": "Engine", "hours": 40}},
	}, http.StatusCreated, &moto)
	meterID := moto.Vehicle.HourMeters[0].ID

	var motoSet tyreSetResp
	adm.call(http.MethodPost, "/vehicles/"+itoa(moto.Vehicle.ID)+"/tyre-sets", map[string]any{
		"name": "Enduro Knobblies", "season": "other",
	}, http.StatusCreated, &motoSet)
	if motoSet.TyreSet.DistanceKm != nil {
		t.Fatalf("expected nil distance_km for odometerless vehicle, got %v", *motoSet.TyreSet.DistanceKm)
	}

	var motoSwap tyreSwapResp
	adm.call(http.MethodPost, "/vehicles/"+itoa(moto.Vehicle.ID)+"/tyre-swaps", map[string]any{
		"mounted_set_id": motoSet.TyreSet.ID,
		"swapped_on":     "2026-08-01",
		"odometer_km":    1234,
		"hour_meter_id":  meterID,
		"hours":          38.5,
	}, http.StatusCreated, &motoSwap)
	if motoSwap.TyreSwap.OdometerKm != nil || motoSwap.TyreSwap.HourMeterID == nil || *motoSwap.TyreSwap.Hours != 38.5 {
		t.Fatalf("unexpected moto swap: %+v", motoSwap.TyreSwap)
	}

	var motoTread tyreTreadResp
	adm.call(http.MethodPost, "/tyre-sets/"+itoa(motoSet.TyreSet.ID)+"/tread", map[string]any{
		"measured_on":   "2026-08-15",
		"hour_meter_id": meterID,
		"hours":         40,
		"front_mm":      8.5,
		"rear_mm":       9.0,
	}, http.StatusCreated, &motoTread)
	if *motoTread.Measurement.FrontMM != 8.5 || *motoTread.Measurement.RearMM != 9.0 || *motoTread.Measurement.MinDepthMM != 8.5 ||
		motoTread.Measurement.HourMeterID == nil || *motoTread.Measurement.Hours != 40 {
		t.Fatalf("unexpected moto tread: %+v", motoTread.Measurement)
	}

	// Missing position error on motorcycle uses front_mm.
	adm.call(http.MethodPost, "/tyre-sets/"+itoa(motoSet.TyreSet.ID)+"/tread", map[string]any{
		"measured_on": "2026-08-20",
	}, http.StatusUnprocessableEntity, &bad)
	if bad.Error.Fields["front_mm"] != "validation.required" {
		t.Fatalf("expected front_mm required, got %+v", bad.Error.Fields)
	}

	// Deleting hour meter clears hour_meter_id and hours from swap & tread (use
	// car with an auxiliary meter, since an odometerless vehicle must keep its
	// last meter).
	var auxMeter struct {
		HourMeter hourMeterJSON `json:"hour_meter"`
	}
	adm.call(http.MethodPost, "/vehicles/"+itoa(car.ID)+"/hour-meters", map[string]any{"name": "Aux", "hours": 10}, http.StatusCreated, &auxMeter)
	var carSwap tyreSwapResp
	adm.call(http.MethodPost, "/vehicles/"+itoa(car.ID)+"/tyre-swaps", map[string]any{
		"mounted_set_id": carSet.TyreSet.ID,
		"swapped_on":     "2026-08-15",
		"hour_meter_id":  auxMeter.HourMeter.ID,
		"hours":          9.5,
	}, http.StatusCreated, &carSwap)
	var carMeterTread tyreTreadResp
	adm.call(http.MethodPost, "/tyre-sets/"+itoa(carSet.TyreSet.ID)+"/tread", map[string]any{
		"measured_on":   "2026-08-15",
		"hour_meter_id": auxMeter.HourMeter.ID,
		"hours":         9.5,
		"front_left_mm": 6.0,
	}, http.StatusCreated, &carMeterTread)
	adm.call(http.MethodDelete, "/hour-meters/"+itoa(auxMeter.HourMeter.ID), nil, http.StatusNoContent, nil)
	var cTreads tyreTreadListResp
	adm.call(http.MethodGet, treadBase, nil, http.StatusOK, &cTreads)
	if cTreads.Items[1].HourMeterID != nil || cTreads.Items[1].Hours != nil {
		t.Fatalf("expected nil hours after meter delete, got %+v", cTreads.Items[1])
	}
	var cSwaps tyreSwapListResp
	adm.call(http.MethodGet, "/vehicles/"+itoa(car.ID)+"/tyre-swaps", nil, http.StatusOK, &cSwaps)
	if cSwaps.Items[0].HourMeterID != nil || cSwaps.Items[0].Hours != nil {
		t.Fatalf("expected nil hours on swap after meter delete, got %+v", cSwaps.Items[0])
	}
}

func TestTyresPermissionsAndVisibility(t *testing.T) {
	e, adm, scoped, _, _, a, b := accessUsers(t)

	setsURL := "/vehicles/" + itoa(a.vehicle) + "/tyre-sets"
	setURL := "/tyre-sets/" + itoa(a.tyreSet)
	swapsURL := "/vehicles/" + itoa(a.vehicle) + "/tyre-swaps"
	swapURL := "/tyre-swaps/" + itoa(a.tyreSwap)
	treadListURL := "/tyre-sets/" + itoa(a.tyreSet) + "/tread"
	treadURL := "/tyre-tread/" + itoa(a.tyreTread)

	// Role without tyres.view gets 403 auth.forbidden everywhere.
	noView := roleUser(t, e, adm, "NoTyres", without(auth.PermTyresView, auth.PermTyresWrite, auth.PermTyresDelete))
	for _, tc := range []struct {
		method, path string
		body         any
	}{
		{http.MethodGet, setsURL, nil},
		{http.MethodPost, setsURL, map[string]any{"name": "x", "season": "summer"}},
		{http.MethodGet, setURL, nil},
		{http.MethodPut, setURL, map[string]any{"name": "x", "season": "summer"}},
		{http.MethodDelete, setURL, nil},
		{http.MethodGet, swapsURL, nil},
		{http.MethodPost, swapsURL, map[string]any{"unmounted_set_id": a.tyreSet, "swapped_on": "2026-10-01"}},
		{http.MethodPut, swapURL, map[string]any{"mounted_set_id": a.tyreSet, "swapped_on": "2026-09-01"}},
		{http.MethodDelete, swapURL, nil},
		{http.MethodGet, treadListURL, nil},
		{http.MethodPost, treadListURL, map[string]any{"measured_on": "2026-10-01", "front_left_mm": 6}},
		{http.MethodPut, treadURL, map[string]any{"measured_on": "2026-09-01", "front_left_mm": 6}},
		{http.MethodDelete, treadURL, nil},
	} {
		if code := noView.errorCode(tc.method, tc.path, tc.body, http.StatusForbidden); code != "auth.forbidden" {
			t.Errorf("%s %s without tyres.view: got %q", tc.method, tc.path, code)
		}
	}

	// Role with tyres.view only can read but gets 403 on write/delete.
	readOnly := roleUser(t, e, adm, "TyreReader", without(auth.PermTyresWrite, auth.PermTyresDelete))
	for _, path := range []string{setsURL, setURL, swapsURL, treadListURL} {
		readOnly.call(http.MethodGet, path, nil, http.StatusOK, nil)
	}
	for _, tc := range []struct {
		method, path string
		body         any
	}{
		{http.MethodPost, setsURL, map[string]any{"name": "x", "season": "summer"}},
		{http.MethodPut, setURL, map[string]any{"name": "x", "season": "summer"}},
		{http.MethodDelete, setURL, nil},
		{http.MethodPost, swapsURL, map[string]any{"unmounted_set_id": a.tyreSet, "swapped_on": "2026-10-01"}},
		{http.MethodPut, swapURL, map[string]any{"mounted_set_id": a.tyreSet, "swapped_on": "2026-09-01"}},
		{http.MethodDelete, swapURL, nil},
		{http.MethodPost, treadListURL, map[string]any{"measured_on": "2026-10-01", "front_left_mm": 6}},
		{http.MethodPut, treadURL, map[string]any{"measured_on": "2026-09-01", "front_left_mm": 6}},
		{http.MethodDelete, treadURL, nil},
	} {
		if code := readOnly.errorCode(tc.method, tc.path, tc.body, http.StatusForbidden); code != "auth.forbidden" {
			t.Errorf("%s %s as read-only: got %q", tc.method, tc.path, code)
		}
	}

	// Role with tyres.write but without tyres.delete gets 403 on DELETE.
	noDelete := roleUser(t, e, adm, "TyreWriter", without(auth.PermTyresDelete))
	for _, path := range []string{setURL, swapURL, treadURL} {
		if code := noDelete.errorCode(http.MethodDelete, path, nil, http.StatusForbidden); code != "auth.forbidden" {
			t.Errorf("DELETE %s without tyres.delete: got %q", path, code)
		}
	}

	// Role without costs.view sees purchase_cost_cents: null and PUT preserves stored cost.
	noCosts := roleUser(t, e, adm, "NoCosts", without(auth.PermCostsView))
	var gotSet tyreSetResp
	noCosts.call(http.MethodGet, setURL, nil, http.StatusOK, &gotSet)
	if gotSet.TyreSet.PurchaseCostCents != nil || gotSet.TyreSet.Notes == "" {
		t.Fatalf("unexpected set for noCosts: %+v", gotSet.TyreSet)
	}
	noCosts.call(http.MethodPut, setURL, map[string]any{
		"name": "Alpha summer v2", "season": "summer", "purchase_cost_cents": 1, "notes": "Alpha notes",
	}, http.StatusOK, &gotSet)
	if gotSet.TyreSet.PurchaseCostCents != nil {
		t.Fatalf("PUT response leaked cost: %v", *gotSet.TyreSet.PurchaseCostCents)
	}
	adm.call(http.MethodGet, setURL, nil, http.StatusOK, &gotSet)
	if gotSet.TyreSet.PurchaseCostCents == nil || *gotSet.TyreSet.PurchaseCostCents != 43219 || gotSet.TyreSet.Name != "Alpha summer v2" {
		t.Fatalf("PUT without costs.view altered stored cost: %+v", gotSet.TyreSet)
	}

	// Role without notes.view sees notes: "" (including on latest_tread) and PUT preserves stored notes.
	noNotes := roleUser(t, e, adm, "NoNotes", without(auth.PermNotesView))
	noNotes.call(http.MethodGet, setURL, nil, http.StatusOK, &gotSet)
	if gotSet.TyreSet.Notes != "" || gotSet.TyreSet.LatestTread == nil || gotSet.TyreSet.LatestTread.Notes != "" ||
		gotSet.TyreSet.PurchaseCostCents == nil || *gotSet.TyreSet.PurchaseCostCents != 43219 {
		t.Fatalf("unexpected set for noNotes: %+v", gotSet.TyreSet)
	}
	var swaps tyreSwapListResp
	noNotes.call(http.MethodGet, swapsURL, nil, http.StatusOK, &swaps)
	if len(swaps.Items) == 0 || swaps.Items[0].Notes != "" {
		t.Fatalf("expected hidden swap notes, got %+v", swaps.Items)
	}
	var treads tyreTreadListResp
	noNotes.call(http.MethodGet, treadListURL, nil, http.StatusOK, &treads)
	if len(treads.Items) == 0 || treads.Items[0].Notes != "" {
		t.Fatalf("expected hidden tread notes, got %+v", treads.Items)
	}

	noNotes.call(http.MethodPut, setURL, map[string]any{
		"name": "Alpha summer v3", "season": "summer", "purchase_cost_cents": 43219, "notes": "overwritten",
	}, http.StatusOK, nil)
	noNotes.call(http.MethodPut, swapURL, map[string]any{
		"mounted_set_id": a.tyreSet, "swapped_on": "2026-09-01", "odometer_km": 1000, "notes": "overwritten",
	}, http.StatusOK, nil)
	noNotes.call(http.MethodPut, treadURL, map[string]any{
		"measured_on": "2026-09-01", "front_left_mm": 6.2, "notes": "overwritten",
	}, http.StatusOK, nil)

	adm.call(http.MethodGet, setURL, nil, http.StatusOK, &gotSet)
	if gotSet.TyreSet.Notes != "Alpha notes" || gotSet.TyreSet.LatestTread.Notes != "Alpha notes" || *gotSet.TyreSet.LatestTread.FrontLeftMM != 6.2 {
		t.Fatalf("PUT without notes.view altered stored notes on set/tread: %+v", gotSet.TyreSet)
	}
	adm.call(http.MethodGet, swapsURL, nil, http.StatusOK, &swaps)
	if swaps.Items[0].Notes != "Alpha notes" {
		t.Fatalf("PUT without notes.view altered stored notes on swap: %+v", swaps.Items[0])
	}

	// Hidden vehicle returns 404 not_found for scoped user.
	if code := scoped.errorCode(http.MethodGet, "/vehicles/"+itoa(b.vehicle)+"/tyre-sets", nil, http.StatusNotFound); code != "not_found" {
		t.Fatalf("hidden vehicle code = %q", code)
	}
}

func TestTyresInReportsHistoryAndShares(t *testing.T) {
	e := newEnv(t)
	adm := e.admin()
	v := createVehicle(t, adm, 84000)
	base := "/vehicles/" + itoa(v.ID)

	var summer, winter tyreSetResp
	adm.call(http.MethodPost, base+"/tyre-sets", map[string]any{
		"name":                "Summer Pilot",
		"season":              "summer",
		"brand":               "Michelin",
		"model":               "Pilot Sport 5",
		"size_front":          "225/40 R18",
		"dot_front":           "1225",
		"storage_location":    "Rack A",
		"purchase_date":       "2026-03-01",
		"purchase_cost_cents": 120000,
		"notes":               "SecretTyreNote",
	}, http.StatusCreated, &summer)
	adm.call(http.MethodPost, base+"/tyre-sets", map[string]any{
		"name":                "Winter TS870",
		"season":              "winter",
		"purchase_date":       "2025-11-01",
		"purchase_cost_cents": 80000,
	}, http.StatusCreated, &winter)
	adm.call(http.MethodPost, "/tyre-sets/"+itoa(summer.TyreSet.ID)+"/tread", map[string]any{
		"measured_on": "2026-06-01", "front_left_mm": 6.5, "front_right_mm": 6.4, "notes": "SecretTreadNote",
	}, http.StatusCreated, nil)
	adm.call(http.MethodPost, base+"/tyre-swaps", map[string]any{
		"mounted_set_id":   summer.TyreSet.ID,
		"unmounted_set_id": winter.TyreSet.ID,
		"swapped_on":       "2026-04-01",
		"odometer_km":      84500,
		"notes":            "SecretSwapNote",
	}, http.StatusCreated, nil)

	noTyres := roleUser(t, e, adm, "NoTyres", without(auth.PermTyresView, auth.PermTyresWrite, auth.PermTyresDelete))
	noCosts := roleUser(t, e, adm, "NoCosts", without(auth.PermCostsView))
	noNotes := roleUser(t, e, adm, "NoNotes", without(auth.PermNotesView))

	// 1. Timeline shows tyre_swap and hides it without tyres.view.
	var tl listResponse[timelineJSON]
	adm.call(http.MethodGet, base+"/timeline", nil, http.StatusOK, &tl)
	if tl.Total != 1 || tl.Items[0].Kind != "tyre_swap" || tl.Items[0].Title != "Summer Pilot" ||
		tl.Items[0].Subtitle != "Winter TS870" || tl.Items[0].EntityID == nil || *tl.Items[0].EntityID != summer.TyreSet.ID ||
		tl.Items[0].OdometerKm != 84500 || !tl.Items[0].OdometerRecorded || tl.Items[0].Axle != "all" {
		t.Fatalf("timeline = %+v", tl)
	}
	noTyres.call(http.MethodGet, base+"/timeline", nil, http.StatusOK, &tl)
	if tl.Total != 0 || len(tl.Items) != 0 {
		t.Fatalf("timeline without tyres.view = %+v", tl)
	}

	// 2. Cost report includes by_source.tyres_cents and hides it without tyres.view / costs.view.
	type report struct {
		TotalCents int64            `json:"total_cents"`
		BySource   map[string]int64 `json:"by_source"`
		ByCostType map[string]int64 `json:"by_cost_type"`
	}
	var rep report
	adm.call(http.MethodGet, "/reports/costs?vehicle_id="+itoa(v.ID)+"&from=2026-01-01&to=2026-12-31", nil, http.StatusOK, &rep)
	if rep.TotalCents != 120000 || rep.BySource["tyres_cents"] != 120000 || rep.ByCostType["parts_cents"] != 120000 {
		t.Fatalf("cost report = %+v", rep)
	}
	noTyres.call(http.MethodGet, "/reports/costs?vehicle_id="+itoa(v.ID)+"&from=2026-01-01&to=2026-12-31", nil, http.StatusOK, &rep)
	if rep.TotalCents != 0 || rep.BySource["tyres_cents"] != 0 {
		t.Fatalf("cost report without tyres.view = %+v", rep)
	}
	if code := noCosts.errorCode(http.MethodGet, "/reports/costs?vehicle_id="+itoa(v.ID), nil, http.StatusForbidden); code != "auth.forbidden" {
		t.Fatalf("cost report without costs.view = %q", code)
	}

	// 3. History JSON, CSV, and PDF exports.
	rec := adm.do(http.MethodGet, base+"/history?format=json&download=0", nil)
	var hist struct {
		TyreSets  []map[string]any `json:"tyre_sets"`
		TyreSwaps []map[string]any `json:"tyre_swaps"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &hist); err != nil || len(hist.TyreSets) != 2 || len(hist.TyreSwaps) != 1 ||
		hist.TyreSwaps[0]["axle"] != "all" {
		t.Fatalf("history JSON = %s err=%v", rec.Body.String(), err)
	}
	for _, ts := range hist.TyreSets {
		var want any // null for the stored winter set
		if ts["id"] == float64(summer.TyreSet.ID) {
			want = "all"
		}
		if ts["mounted_axle"] != want {
			t.Fatalf("history JSON mounted_axle = %+v", ts)
		}
	}
	if body := adm.do(http.MethodGet, base+"/history?format=csv", nil).Body.String(); !strings.Contains(body, "tyre_set,2026-03-01,,Summer Pilot") ||
		!strings.Contains(body, "tyre_swap,2026-04-01,84500,Summer Pilot,Winter TS870") {
		t.Fatalf("history CSV:\n%s", body)
	}
	if text := pdfText(t, adm.do(http.MethodGet, base+"/history?format=pdf", nil)); !strings.Contains(text, "Tyre and wheel sets") ||
		!strings.Contains(text, "Summer Pilot") || !strings.Contains(text, "Tyre swaps") || !strings.Contains(text, "SecretTyreNote") || !strings.Contains(text, "1,200.00") {
		t.Fatalf("history PDF:\n%s", text)
	}

	if body := noTyres.do(http.MethodGet, base+"/history?format=json&download=0", nil).Body.String(); strings.Contains(body, "Summer Pilot") {
		t.Fatalf("history JSON leaked tyres without tyres.view: %s", body)
	}
	if body := noCosts.do(http.MethodGet, base+"/history?format=json&download=0", nil).Body.String(); strings.Contains(body, "120000") {
		t.Fatalf("history JSON leaked cost without costs.view: %s", body)
	}
	if body := noNotes.do(http.MethodGet, base+"/history?format=json&download=0", nil).Body.String(); strings.Contains(body, "SecretTyreNote") || strings.Contains(body, "SecretSwapNote") {
		t.Fatalf("history JSON leaked notes without notes.view: %s", body)
	}

	// 4. Share links with include_tyres.
	var sh shareResp
	adm.call(http.MethodPut, base+"/share", map[string]any{"include_costs": true}, http.StatusCreated, &sh)
	if sh.Share.IncludeTyres {
		t.Fatal("include_tyres enabled by default")
	}
	pub := e.client()
	var pubRec struct {
		TyreSets  []map[string]any `json:"tyre_sets"`
		TyreSwaps []map[string]any `json:"tyre_swaps"`
	}
	pub.call(http.MethodGet, "/shared/"+sh.Share.Token, nil, http.StatusOK, &pubRec)
	if len(pubRec.TyreSets) != 0 || len(pubRec.TyreSwaps) != 0 {
		t.Fatalf("public record exposed tyres when include_tyres is false: %+v", pubRec)
	}
	if code := noTyres.errorCode(http.MethodPut, base+"/share", map[string]any{"include_tyres": true}, http.StatusForbidden); code != "auth.forbidden" {
		t.Fatalf("put share without tyres.view = %q", code)
	}

	adm.call(http.MethodPut, base+"/share", map[string]any{"include_tyres": true, "include_costs": true}, http.StatusOK, &sh)
	if !sh.Share.IncludeTyres {
		t.Fatal("include_tyres not updated")
	}
	if code := noTyres.errorCode(http.MethodGet, base+"/share", nil, http.StatusForbidden); code != "auth.forbidden" {
		t.Fatalf("get share with include_tyres without tyres.view = %q", code)
	}

	rawPub := pub.do(http.MethodGet, "/shared/"+sh.Share.Token, nil)
	if err := json.Unmarshal(rawPub.Body.Bytes(), &pubRec); err != nil || len(pubRec.TyreSets) != 2 || len(pubRec.TyreSwaps) != 1 ||
		pubRec.TyreSwaps[0]["axle"] != "all" {
		t.Fatalf("public tyres JSON = %s err=%v", rawPub.Body.String(), err)
	}
	for _, secret := range []string{"purchase_cost_cents", "120000", "80000", "SecretTyreNote", "SecretSwapNote", "SecretTreadNote"} {
		if strings.Contains(rawPub.Body.String(), secret) {
			t.Errorf("public JSON leaked %q: %s", secret, rawPub.Body.String())
		}
	}

	pubPDF := pdfText(t, publicPDF(e, "198.51.100.1", sh.Share.Token, "", ""))
	if !strings.Contains(pubPDF, "Summer Pilot") || !strings.Contains(pubPDF, "Tyre swaps") {
		t.Fatalf("public PDF missing tyres:\n%s", pubPDF)
	}
	for _, secret := range []string{"1,200.00", "800.00", "SecretTyreNote", "SecretSwapNote", "SecretTreadNote"} {
		if strings.Contains(pubPDF, secret) {
			t.Errorf("public PDF leaked %q", secret)
		}
	}
}

// TestTyreSwapAxles covers #214: sets mounted on one axle each, and a set on
// both axles displacing both.
func TestTyreSwapAxles(t *testing.T) {
	e := newEnv(t)
	adm := e.admin()
	v := createVehicle(t, adm, 50000)
	setsBase := "/vehicles/" + itoa(v.ID) + "/tyre-sets"
	swapsBase := "/vehicles/" + itoa(v.ID) + "/tyre-swaps"

	var a, b, c tyreSetResp
	adm.call(http.MethodPost, setsBase, map[string]any{"name": "CrossClimate II", "season": "all_season"}, http.StatusCreated, &a)
	adm.call(http.MethodPost, setsBase, map[string]any{"name": "CrossClimate III", "season": "all_season"}, http.StatusCreated, &b)
	adm.call(http.MethodPost, setsBase, map[string]any{"name": "Winter", "season": "winter"}, http.StatusCreated, &c)
	if a.TyreSet.MountedAxle != nil {
		t.Fatalf("new set mounted_axle = %v", *a.TyreSet.MountedAxle)
	}

	var sw tyreSwapResp
	adm.call(http.MethodPost, swapsBase, map[string]any{
		"mounted_set_id": a.TyreSet.ID, "axle": "rear", "swapped_on": "2026-03-01", "odometer_km": 50000,
	}, http.StatusCreated, &sw)
	if sw.TyreSwap.Axle != "rear" || sw.TyreSwap.UnmountedSetID != nil {
		t.Fatalf("rear swap = %+v", sw.TyreSwap)
	}
	adm.call(http.MethodPost, swapsBase, map[string]any{
		"mounted_set_id": b.TyreSet.ID, "axle": "front", "swapped_on": "2026-04-01", "odometer_km": 52000,
	}, http.StatusCreated, &sw)
	if sw.TyreSwap.Axle != "front" || sw.TyreSwap.UnmountedSetID != nil {
		t.Fatalf("front swap = %+v", sw.TyreSwap)
	}
	// The timeline names each swap's axle (#237).
	var tl listResponse[timelineJSON]
	adm.call(http.MethodGet, "/vehicles/"+itoa(v.ID)+"/timeline", nil, http.StatusOK, &tl)
	if tl.Total != 2 || tl.Items[0].Axle != "front" || tl.Items[0].Title != "CrossClimate III" || tl.Items[1].Axle != "rear" {
		t.Fatalf("timeline axles = %+v", tl.Items)
	}
	adm.call(http.MethodPost, "/vehicles/"+itoa(v.ID)+"/odometer", map[string]any{"odometer_km": 55000}, http.StatusOK, nil)

	axles := func() map[int64]tyreSetJSON {
		var sets tyreSetListResp
		adm.call(http.MethodGet, setsBase, nil, http.StatusOK, &sets)
		out := map[int64]tyreSetJSON{}
		for _, s := range sets.Items {
			out[s.ID] = s
		}
		return out
	}
	got := axles()
	if s := got[a.TyreSet.ID]; !s.Mounted || s.MountedAxle == nil || *s.MountedAxle != "rear" || *s.DistanceKm != 5000 {
		t.Fatalf("set A = %+v", s)
	}
	if s := got[b.TyreSet.ID]; !s.Mounted || s.MountedAxle == nil || *s.MountedAxle != "front" || *s.DistanceKm != 3000 {
		t.Fatalf("set B = %+v", s)
	}

	if code := adm.errorCode(http.MethodPost, swapsBase, map[string]any{
		"mounted_set_id": c.TyreSet.ID, "axle": "left", "swapped_on": "2026-05-01",
	}, http.StatusUnprocessableEntity); code != "validation.failed" {
		t.Fatalf("invalid axle = %q", code)
	}

	// Winter on both axles without an axle: the rear set's unmount is recorded first.
	adm.call(http.MethodPost, swapsBase, map[string]any{
		"mounted_set_id": c.TyreSet.ID, "swapped_on": "2026-05-01", "odometer_km": 55000,
	}, http.StatusCreated, &sw)
	if sw.TyreSwap.Axle != "all" || sw.TyreSwap.UnmountedSetID == nil || *sw.TyreSwap.UnmountedSetID != b.TyreSet.ID {
		t.Fatalf("winter swap = %+v", sw.TyreSwap)
	}
	var swaps tyreSwapListResp
	adm.call(http.MethodGet, swapsBase, nil, http.StatusOK, &swaps)
	if len(swaps.Items) != 4 || swaps.Items[0].ID != sw.TyreSwap.ID || swaps.Items[1].Axle != "rear" ||
		swaps.Items[1].MountedSetID != nil || swaps.Items[1].UnmountedSetID == nil || *swaps.Items[1].UnmountedSetID != a.TyreSet.ID {
		t.Fatalf("swaps = %+v", swaps.Items)
	}
	got = axles()
	if s := got[c.TyreSet.ID]; s.MountedAxle == nil || *s.MountedAxle != "all" {
		t.Fatalf("set C = %+v", s)
	}
	if got[a.TyreSet.ID].MountedAxle != nil || got[b.TyreSet.ID].MountedAxle != nil {
		t.Fatalf("A and B still mounted: %+v %+v", got[a.TyreSet.ID], got[b.TyreSet.ID])
	}

	// A PUT without axle (a client that doesn't know axles) keeps the stored one.
	rear := swaps.Items[1]
	adm.call(http.MethodPut, "/tyre-swaps/"+itoa(rear.ID), map[string]any{
		"unmounted_set_id": a.TyreSet.ID, "swapped_on": rear.SwappedOn, "odometer_km": 55000, "notes": "kept",
	}, http.StatusOK, &sw)
	if sw.TyreSwap.Axle != "rear" {
		t.Fatalf("PUT without axle = %q", sw.TyreSwap.Axle)
	}
	adm.call(http.MethodPut, "/tyre-swaps/"+itoa(rear.ID), map[string]any{
		"unmounted_set_id": a.TyreSet.ID, "axle": "all", "swapped_on": rear.SwappedOn, "odometer_km": 55000,
	}, http.StatusOK, &sw)
	if sw.TyreSwap.Axle != "all" {
		t.Fatalf("PUT with axle all = %q", sw.TyreSwap.Axle)
	}
}

// TestTyreSetFilesCostsAndServiceLink covers #146: the wheels cost next to the
// tyres cost, files on a tyre set, and a swap pointing at a service entry.
func TestTyreSetFilesCostsAndServiceLink(t *testing.T) {
	e, adm, _, _, _, a, b := accessUsers(t)
	setURL := "/tyre-sets/" + itoa(a.tyreSet)
	setsURL := "/vehicles/" + itoa(a.vehicle) + "/tyre-sets"

	// Wheels cost round trip; total is tyres plus wheels, 0 without either.
	var got tyreSetResp
	adm.call(http.MethodPut, setURL, map[string]any{
		"name": "Alpha summer", "season": "summer", "purchase_cost_cents": 40000, "wheels_cost_cents": 60000, "notes": "Alpha notes",
	}, http.StatusOK, &got)
	if got.TyreSet.WheelsCostCents == nil || *got.TyreSet.WheelsCostCents != 60000 || got.TyreSet.TotalCents != 100000 {
		t.Fatalf("wheels cost %+v", got.TyreSet)
	}
	var bare tyreSetResp
	adm.call(http.MethodPost, setsURL, map[string]any{"name": "Spare", "season": "winter", "wheels_cost_cents": 25000}, http.StatusCreated, &bare)
	if bare.TyreSet.PurchaseCostCents != nil || bare.TyreSet.TotalCents != 25000 {
		t.Fatalf("wheels only %+v", bare.TyreSet)
	}
	adm.call(http.MethodPut, "/tyre-sets/"+itoa(bare.TyreSet.ID), map[string]any{"name": "Spare", "season": "winter"}, http.StatusOK, &bare)
	if bare.TyreSet.WheelsCostCents != nil || bare.TyreSet.TotalCents != 0 {
		t.Fatalf("PUT without wheels cost %+v", bare.TyreSet)
	}
	if code := adm.errorCode(http.MethodPost, setsURL, map[string]any{"name": "Neg", "season": "summer", "wheels_cost_cents": -1}, http.StatusUnprocessableEntity); code != "validation.failed" {
		t.Fatalf("negative wheels cost %q", code)
	}

	// Without costs.view the costs are hidden and a PUT keeps them.
	noCosts := roleUser(t, e, adm, "NoCosts", without(auth.PermCostsView))
	noCosts.call(http.MethodPut, setURL, map[string]any{"name": "Alpha summer", "season": "summer", "wheels_cost_cents": 1}, http.StatusOK, &got)
	if got.TyreSet.WheelsCostCents != nil || got.TyreSet.TotalCents != 0 || got.TyreSet.PurchaseCostCents != nil {
		t.Fatalf("costs shown without costs.view %+v", got.TyreSet)
	}
	var list tyreSetListResp
	noCosts.call(http.MethodGet, setsURL, nil, http.StatusOK, &list)
	for _, s := range list.Items {
		if s.WheelsCostCents != nil || s.TotalCents != 0 {
			t.Fatalf("list costs shown without costs.view %+v", s)
		}
	}
	adm.call(http.MethodGet, setURL, nil, http.StatusOK, &got)
	if got.TyreSet.WheelsCostCents == nil || *got.TyreSet.WheelsCostCents != 60000 || got.TyreSet.TotalCents != 100000 {
		t.Fatalf("PUT without costs.view changed costs %+v", got.TyreSet)
	}

	// The cost report counts tyres and wheels.
	var rep struct {
		BySource map[string]int64 `json:"by_source"`
	}
	adm.call(http.MethodGet, "/reports/costs?vehicle_id="+itoa(a.vehicle), nil, http.StatusOK, &rep)
	if rep.BySource["tyres_cents"] != 100000 {
		t.Fatalf("tyres_cents %+v", rep.BySource)
	}

	// Files: upload, listed on the set (not in lists), served, removed with the set.
	rec := adm.upload(setURL+"/attachments", "invoice.pdf", testPDF, "Tyre invoice")
	if rec.Code != http.StatusCreated {
		t.Fatalf("upload %d %s", rec.Code, rec.Body)
	}
	var up struct {
		Attachment attachmentJSON `json:"attachment"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &up); err != nil {
		t.Fatal(err)
	}
	adm.call(http.MethodGet, setURL, nil, http.StatusOK, &got)
	if len(got.TyreSet.Attachments) != 1 || got.TyreSet.Attachments[0].Caption != "Tyre invoice" {
		t.Fatalf("attachments %+v", got.TyreSet.Attachments)
	}
	adm.call(http.MethodGet, setsURL, nil, http.StatusOK, &list)
	for _, s := range list.Items {
		if s.Attachments != nil {
			t.Fatalf("list carries attachments %+v", s)
		}
	}
	file := up.Attachment.URL[len("/api/v1"):]
	if rec := adm.do(http.MethodGet, file, nil); rec.Code != http.StatusOK {
		t.Fatalf("serve %d", rec.Code)
	}
	hist := adm.do(http.MethodGet, "/vehicles/"+itoa(a.vehicle)+"/history?format=json&download=0", nil).Body.String()
	if !strings.Contains(hist, "Tyre invoice") || !strings.Contains(hist, `"wheels_cost_cents": 60000`) || !strings.Contains(hist, `"total_cents": 100000`) {
		t.Fatalf("history JSON without tyre set file or costs: %s", hist)
	}

	// Uploading needs tyres.write; seeing the file needs tyres.view and attachments.view.
	readOnly := roleUser(t, e, adm, "TyreReader", without(auth.PermTyresWrite, auth.PermTyresDelete))
	if code := readOnly.errorCode(http.MethodDelete, file, nil, http.StatusForbidden); code != "auth.forbidden" {
		t.Fatalf("delete file without tyres.write %q", code)
	}
	if rec := readOnly.upload(setURL+"/attachments", "x.pdf", testPDF, ""); rec.Code != http.StatusForbidden {
		t.Fatalf("upload without tyres.write: %d", rec.Code)
	}
	readOnly.call(http.MethodGet, file, nil, http.StatusOK, nil)
	noTyres := roleUser(t, e, adm, "NoTyres", without(auth.PermTyresView, auth.PermTyresWrite, auth.PermTyresDelete))
	if rec := noTyres.do(http.MethodGet, file, nil); rec.Code != http.StatusForbidden {
		t.Fatalf("file without tyres.view: %d", rec.Code)
	}
	blind := roleUser(t, e, adm, "Blind", without(auth.PermAttachmentsView))
	var hidden tyreSetResp
	blind.call(http.MethodGet, setURL, nil, http.StatusOK, &hidden)
	if len(hidden.TyreSet.Attachments) != 0 {
		t.Fatalf("attachments shown without attachments.view %+v", hidden.TyreSet.Attachments)
	}
	if rec := blind.do(http.MethodGet, file, nil); rec.Code != http.StatusForbidden {
		t.Fatalf("file without attachments.view: %d", rec.Code)
	}
	if rec := blind.upload(setURL+"/attachments", "x.pdf", testPDF, ""); rec.Code != http.StatusForbidden {
		t.Fatalf("upload without attachments.view: %d", rec.Code)
	}
	// Another vehicle's set is not found for a user who can't see it.
	adm.call(http.MethodPost, "/tyre-sets/999999/attachments", nil, http.StatusNotFound, nil)

	// Swap linked to a service entry of the same vehicle.
	swapsURL := "/vehicles/" + itoa(a.vehicle) + "/tyre-swaps"
	var sw tyreSwapResp
	adm.call(http.MethodPost, swapsURL, map[string]any{
		"unmounted_set_id": a.tyreSet, "swapped_on": "2026-10-02", "service_log_id": a.log,
	}, http.StatusCreated, &sw)
	if sw.TyreSwap.ServiceLogID == nil || *sw.TyreSwap.ServiceLogID != a.log {
		t.Fatalf("swap link %+v", sw.TyreSwap)
	}
	var bad struct {
		Error struct {
			Fields map[string]string `json:"fields"`
		} `json:"error"`
	}
	adm.call(http.MethodPost, swapsURL, map[string]any{
		"unmounted_set_id": a.tyreSet, "swapped_on": "2026-10-02", "service_log_id": b.log,
	}, http.StatusUnprocessableEntity, &bad)
	if bad.Error.Fields["service_log_id"] != "validation.invalid_choice" {
		t.Fatalf("other vehicle's entry %v", bad.Error.Fields)
	}

	// Without servicelogs.view the link is hidden and a PUT keeps it.
	noLogs := roleUser(t, e, adm, "NoLogs", without(auth.PermServiceLogsView, auth.PermServiceLogsWrite, auth.PermServiceLogsDelete))
	swapURL := "/tyre-swaps/" + itoa(sw.TyreSwap.ID)
	noLogs.call(http.MethodPut, swapURL, map[string]any{"unmounted_set_id": a.tyreSet, "swapped_on": "2026-10-03"}, http.StatusOK, &sw)
	if sw.TyreSwap.ServiceLogID != nil {
		t.Fatalf("link shown without servicelogs.view %+v", sw.TyreSwap)
	}
	var swaps tyreSwapListResp
	adm.call(http.MethodGet, swapsURL, nil, http.StatusOK, &swaps)
	var linked *tyreSwapJSON
	for i := range swaps.Items {
		if swaps.Items[i].ID == sw.TyreSwap.ID {
			linked = &swaps.Items[i]
		}
	}
	if linked == nil || linked.ServiceLogID == nil || *linked.ServiceLogID != a.log || linked.SwappedOn != "2026-10-03" {
		t.Fatalf("PUT without servicelogs.view changed the link %+v", linked)
	}

	// Deleting the service entry clears the link.
	adm.call(http.MethodDelete, "/service-logs/"+itoa(a.log), nil, http.StatusOK, nil)
	adm.call(http.MethodGet, swapsURL, nil, http.StatusOK, &swaps)
	for _, s := range swaps.Items {
		if s.ID == sw.TyreSwap.ID && s.ServiceLogID != nil {
			t.Fatalf("link kept after the entry was deleted %+v", s)
		}
	}

	// Deleting the set removes its file.
	adm.call(http.MethodDelete, setURL, nil, http.StatusNoContent, nil)
	adm.call(http.MethodGet, file, nil, http.StatusNotFound, nil)
}
