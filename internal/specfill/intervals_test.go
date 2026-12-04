package specfill

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestLookupIntervals(t *testing.T) {
	const manual, us = "https://www.mt07.de/wartungsplan", "https://example.com/mt07-schedule"
	f := &fakes{
		results: map[string][]Source{
			"Wartungsplan": {{Title: "MT-07 Wartungsplan", URL: manual, Content: "Motoröl: alle 10.000 km oder 12 Monate. " +
				"Ventilspiel prüfen alle 40 000 km. Kette: bei jedem zweiten Ölwechsel. Bremsflüssigkeit alle 2 Jahre."}},
			"service schedule": {{Title: "MT-07 schedule", URL: us, Content: "Spark plugs: replace every 12,500 miles. Coolant every 3 years."}},
		},
		answer: `{
		  "c1": {"every_km": 10000, "every_miles": null, "every_months": 12, "every_years": null, "every_hours": null, "source_url": "` + manual + `"},
		  "c2": {"every_km": 40000, "every_miles": null, "every_months": null, "every_years": null, "every_hours": null, "source_url": "` + manual + `"},
		  "c3": {"every_km": null, "every_miles": 12500, "every_months": null, "every_years": null, "every_hours": null, "source_url": "` + us + `"},
		  "c4": {"every_km": null, "every_miles": null, "every_months": null, "every_years": 2, "every_hours": null, "source_url": "` + manual + `"},
		  "c5": {"every_km": 6000, "every_miles": null, "every_months": null, "every_years": null, "every_hours": null, "source_url": "` + manual + `"},
		  "c6": {"every_km": null, "every_miles": null, "every_months": null, "every_years": 3, "every_hours": null, "source_url": "https://elsewhere.test/"},
		  "c99": {"every_km": 5000, "every_miles": null, "every_months": null, "every_years": null, "every_hours": null, "source_url": "` + manual + `"}
		}`,
	}
	c := newFakes(t, f)
	cats := []Category{
		{ID: 1, Key: "engine_oil", Name: "Engine oil and filter"}, {ID: 2, Key: "valve_clearance", Name: "Valve clearance check"},
		{ID: 3, Key: "spark_glow_plugs", Name: "Spark plugs"}, {ID: 4, Key: "brake_fluid", Name: "Brake fluid"},
		{ID: 5, Key: "chain_maintenance", Name: "Chain"}, {ID: 6, Key: "coolant", Name: "Coolant"},
	}
	got, err := c.LookupIntervals(context.Background(), Vehicle{Make: "Yamaha", Model: "MT-07", ModelYear: 2018, VehicleType: "motorcycle"}, cats)
	if err != nil {
		t.Fatal(err)
	}
	val := func(p *int64) int64 {
		if p == nil {
			return -1
		}
		return *p
	}
	for id, want := range map[int64][3]int64{
		1: {10000, 12, -1}, // "10.000 km oder 12 Monate"
		2: {40000, -1, -1}, // "40 000 km"
		3: {20100, -1, -1}, // 12,500 miles, rounded to 100 km
		4: {-1, 24, -1},    // 2 years
	} {
		g, ok := got[id]
		if !ok || val(g.Km) != want[0] || val(g.Months) != want[1] || val(g.Hours) != want[2] || g.SourceURL == nil {
			t.Errorf("category %d = %+v, want %v", id, g, want)
		}
	}
	if *got[1].SourceName != "mt07.de" || *got[3].SourceURL != us {
		t.Errorf("sources %v %v", *got[1].SourceName, *got[3].SourceURL)
	}
	// 5: a relative interval with a number the source doesn't state; 6: a
	// source that was no search result; 99: no such category.
	for _, id := range []int64{5, 6, 99} {
		if g, ok := got[id]; ok {
			t.Errorf("category %d kept: %+v", id, g)
		}
	}
	if len(f.queries) != 2 {
		t.Fatalf("searches %q", f.queries)
	}
	contents, _ := json.Marshal(f.gemini["contents"])
	if !strings.Contains(string(contents), "c3: Spark plugs") || !strings.Contains(string(contents), "Type: motorcycle") {
		t.Errorf("prompt %s", contents)
	}
}

func TestStatesWhole(t *testing.T) {
	for _, tc := range []struct {
		text string
		n    int64
		ok   bool
	}{
		{"every 10,000 km", 10000, true},
		{"alle 10.000 km", 10000, true},
		{"alle 10 000 Kilometer", 10000, true},
		{"10000km", 10000, true},
		{"every 10,000 miles", 10000, false}, // km wanted
		{"model 10000, every 5,000 km", 10000, false},
	} {
		if got := statesWhole(tc.text, tc.n, kmUnit); got != tc.ok {
			t.Errorf("%q: %v, want %v", tc.text, got, tc.ok)
		}
	}
}
