package search

import (
	"context"
	"slices"
	"testing"

	"github.com/app-torq/torq/internal/vehicles"
)

// TestSearchLibraryKind: library hits come from Service.Library, only when
// the kind is requested and visible, after the other kinds and in the
// library's order.
func TestSearchLibraryKind(t *testing.T) {
	e := newSearchTestEnv(t)
	ctx := context.Background()
	car, err := e.veh.Create(ctx, vehicles.Profile{Make: "Volkswagen", Model: "Golf manual"}, 1000, 0)
	if err != nil {
		t.Fatal(err)
	}

	var asked []LibraryQuery
	e.svc.Library = func(_ context.Context, q LibraryQuery) ([]LibraryHit, bool, error) {
		asked = append(asked, q)
		hits := []LibraryHit{
			{DocumentID: 7, DocumentTitle: "Torque table", Page: 4, Excerpt: "manual torque", Match: "text"},
			{DocumentID: 3, DocumentTitle: "Workshop manual", VehicleID: &car.ID, Page: 12, Excerpt: "manual", Match: "caption"},
		}
		return hits[:min(q.Limit, len(hits))], q.Limit < len(hits), nil
	}
	vis := fullVisibility
	vis.Library = true

	res, err := e.svc.Search(ctx, Request{Raw: "manual", Visibility: vis})
	if err != nil {
		t.Fatal(err)
	}
	if len(asked) != 0 || len(res.Items) != 1 || res.Items[0].Kind != KindVehicle {
		t.Fatalf("default kinds: asked %v, items %+v", asked, res.Items)
	}

	res, err = e.svc.Search(ctx, Request{Raw: "manual", Kinds: []Kind{KindLibrary, KindVehicle}, Visibility: vis})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Items) != 3 || res.Items[0].Kind != KindVehicle || res.Truncated {
		t.Fatalf("items %+v", res.Items)
	}
	general, vehicle := res.Items[1], res.Items[2]
	if general.Kind != KindLibrary || general.ID != 7 || general.Vehicle != nil || general.Page == nil || *general.Page != 4 ||
		general.Title != "Torque table" || general.MatchedField != "text" || general.Date != nil {
		t.Errorf("general hit %+v", general)
	}
	if vehicle.ID != 3 || vehicle.Vehicle == nil || vehicle.Vehicle.ID != car.ID || vehicle.Vehicle.Name != "Volkswagen Golf manual" ||
		vehicle.MatchedField != "caption" || *vehicle.Page != 12 {
		t.Errorf("vehicle hit %+v", vehicle)
	}
	if q := asked[0]; !slices.Equal(q.Terms, []string{"manual"}) || q.VehicleID != 0 || q.Visible != nil || q.Limit != defaultLimit {
		t.Errorf("query %+v", q)
	}

	res, err = e.svc.Search(ctx, Request{Raw: "manual", Kinds: []Kind{KindLibrary}, Limit: 1, VehicleID: &car.ID, VehicleIDs: []int64{car.ID}, Visibility: vis})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Items) != 1 || !res.Truncated {
		t.Errorf("limit %+v", res)
	}
	if q := asked[1]; q.VehicleID != car.ID || !slices.Equal(q.Visible, []int64{car.ID}) || q.Limit != 1 {
		t.Errorf("filtered query %+v", q)
	}

	// No visible vehicles: only the library is asked, for general documents.
	res, err = e.svc.Search(ctx, Request{Raw: "manual", Kinds: []Kind{KindLibrary, KindVehicle}, VehicleIDs: []int64{}, Visibility: vis})
	if err != nil {
		t.Fatal(err)
	}
	if q := asked[2]; q.Visible == nil || len(q.Visible) != 0 {
		t.Errorf("no vehicles query %+v", q)
	}
	for _, h := range res.Items {
		if h.Kind != KindLibrary {
			t.Errorf("no vehicles hit %+v", h)
		}
	}

	n := len(asked)
	res, err = e.svc.Search(ctx, Request{Raw: "manual", Kinds: []Kind{KindLibrary}, Visibility: fullVisibility})
	if err != nil {
		t.Fatal(err)
	}
	if len(asked) != n || len(res.Items) != 0 {
		t.Errorf("without library visibility: %+v", res.Items)
	}
}

func TestParseKindsLibrary(t *testing.T) {
	kinds, err := ParseKinds("spec, library")
	if err != nil || !slices.Equal(kinds, []Kind{KindSpec, KindLibrary}) {
		t.Fatalf("%v %v", kinds, err)
	}
	if slices.Contains(defaultKinds, KindLibrary) {
		t.Error("library is a default kind")
	}
}
