package specfill

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"
)

// fakes serves Tavily under /search and Gemini under /models/… and records
// what torq sent.
type fakes struct {
	mu           sync.Mutex
	queries      []string
	tavilyAuth   string
	gemini       map[string]any
	tavilyStatus int
	results      map[string][]Source // by query substring
	answer       string
	rawQueries   []string // searches that asked for whole pages
	overloaded   int      // Gemini answers 503 this many times first
	geminiCalls  int      // extraction requests
	names        []string // the engine-name lookup's answer
}

func newFakes(t *testing.T, f *fakes) *Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		f.mu.Lock()
		defer f.mu.Unlock()
		switch {
		case r.URL.Path == "/search":
			f.tavilyAuth = r.Header.Get("Authorization")
			var in struct {
				Query string `json:"query"`
				Raw   string `json:"include_raw_content"`
			}
			_ = json.Unmarshal(b, &in)
			f.queries = append(f.queries, in.Query)
			if in.Raw == "markdown" {
				f.rawQueries = append(f.rawQueries, in.Query)
			}
			if f.tavilyStatus != 0 {
				w.WriteHeader(f.tavilyStatus)
				_, _ = w.Write([]byte(`{"detail":{"error":"This request exceeds your plan's set usage limit."}}`))
				return
			}
			var results []Source
			for sub, rs := range f.results {
				if strings.Contains(in.Query, sub) {
					results = append(results, rs...)
				}
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"query": in.Query, "results": results})
		case r.URL.Path == "/models/"+DefaultModel+":generateContent" && r.Header.Get("x-goog-api-key") == "gemini-key" &&
			strings.Contains(string(b), "You help search the web"):
			_ = json.NewEncoder(w).Encode(map[string]any{"candidates": []map[string]any{{
				"content": map[string]any{"parts": []map[string]string{{"text": `{"names": ` + mustJSON(f.names) + `}`}}},
			}}})
		case r.URL.Path == "/models/"+DefaultModel+":generateContent" && r.Header.Get("x-goog-api-key") == "gemini-key":
			f.geminiCalls++
			if f.geminiCalls <= f.overloaded {
				w.WriteHeader(http.StatusServiceUnavailable)
				_, _ = w.Write([]byte(`{"error":{"code":503,"message":"This model is currently experiencing high demand."}}`))
				return
			}
			_ = json.Unmarshal(b, &f.gemini)
			_ = json.NewEncoder(w).Encode(map[string]any{"candidates": []map[string]any{{
				"content": map[string]any{"parts": []map[string]string{{"text": f.answer}}},
			}}})
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":{"code":404,"message":"not found"}}`))
		}
	}))
	t.Cleanup(srv.Close)
	c := New("gemini-key", "tavily-key", "")
	c.BaseURL, c.TavilyURL = srv.URL, srv.URL+"/search"
	c.RetryDelays = []time.Duration{time.Millisecond, time.Millisecond}
	return c
}

var w203 = Vehicle{Make: "Mercedes-Benz", Model: "C-Class", ChassisCode: "S203", ModelYear: 2006, EngineCode: "OM646", HSN: "0710", TSN: "472"}

func TestLookupExtractsOnlyStatedValuesFromSearchResults(t *testing.T) {
	f := &fakes{
		results: map[string][]Source{
			"Motoröl": {
				{Title: "W203 Ölwechsel", URL: "https://www.carwiki.de/mercedes/w203/oel", Content: "OM646: 6,5 Liter Motoröl SAE 5W30 nach MB-Freigabe 229.51. Bremsflüssigkeit DOT 4 plus."},
				{Title: "Kühlmittel", URL: "https://example.org/kuehlmittel", Content: "Kühlmittel nach MB 325.0, Füllmenge 8,5 l."},
				// Only web addresses become sources.
				{Title: "Trap", URL: "javascript:alert(1)//oel", Content: "Motoröl 0W-20"},
				{Title: "No host", URL: "https:///nohost-oel", Content: "Motoröl 0W-20"},
			},
			"Reifendruck": {
				{Title: "Reifendruck C-Klasse", URL: "https://www.adac.de/reifendruck/c-klasse/", Content: "Vorne 2,3 bar, hinten 2,5 bar. Radschrauben mit 110 Nm anziehen."},
				// Duplicates across both searches are sent to Gemini once.
				{Title: "W203 Ölwechsel", URL: "https://www.carwiki.de/mercedes/w203/oel", Content: "OM646: 6,5 Liter Motoröl SAE 5W30 nach MB-Freigabe 229.51. Bremsflüssigkeit DOT 4 plus."},
			},
		},
		answer: `{
		  "engine_oil_viscosity": {"value": "5W-30", "source_url": "https://www.carwiki.de/mercedes/w203/oel", "source_name": "carwiki.de"},
		  "engine_oil_spec": {"value": "MB 229.51", "source_url": "https://www.carwiki.de/mercedes/w203/oel", "source_name": "carwiki.de"},
		  "engine_oil_capacity_l": {"value": 6.5, "source_url": "https://www.carwiki.de/mercedes/w203/oel", "source_name": "carwiki.de"},
		  "transmission_fluid_spec": {"value": "MB 236.14", "source_url": "https://www.carwiki.de/mercedes/w203/oel", "source_name": "carwiki.de"},
		  "transmission_fluid_capacity_l": {"value": 7.5, "source_url": "https://www.carwiki.de/mercedes/w203/getriebe", "source_name": "carwiki.de"},
		  "differential_fluid_spec": {"value": null, "source_url": null, "source_name": null},
		  "brake_fluid_spec": {"value": "DOT 4 plus", "source_url": "https://www.carwiki.de/mercedes/w203/oel", "source_name": "carwiki.de"},
		  "coolant_spec": {"value": "MB 325.0", "source_url": "https://example.org/kuehlmittel", "source_name": "example.org"},
		  "coolant_capacity_l": {"value": 85, "source_url": "https://example.org/kuehlmittel", "source_name": "example.org"},
		  "wheel_lug_torque_nm": {"value": 110, "source_url": "https://www.adac.de/reifendruck/c-klasse", "source_name": "adac.de"},
		  "tire_pressure_front_bar": {"value": "2,3 bar", "source_url": "https://www.adac.de/reifendruck/c-klasse/", "source_name": "adac.de"},
		  "tire_pressure_rear_bar": {"value": 2.8, "source_url": "https://www.adac.de/reifendruck/c-klasse/", "source_name": "adac.de"}
		}`,
	}
	c := newFakes(t, f)

	got, err := c.Lookup(context.Background(), w203)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != len(Keys("car")) {
		t.Fatalf("want every key, got %d", len(got))
	}
	check := func(key string, value any, url, name string) {
		t.Helper()
		g := got[key]
		if g.Value != value || g.SourceURL == nil || *g.SourceURL != url || *g.SourceName != name {
			t.Errorf("%s = %#v %v %v", key, g.Value, deref(g.SourceURL), deref(g.SourceName))
		}
	}
	const oil, adac = "https://www.carwiki.de/mercedes/w203/oel", "https://www.adac.de/reifendruck/c-klasse/"
	check("engine_oil_viscosity", "5W-30", oil, "carwiki.de") // "5W30" in the text
	check("engine_oil_spec", "MB 229.51", oil, "carwiki.de")  // "MB-Freigabe 229.51"
	check("engine_oil_capacity_l", 6.5, oil, "carwiki.de")    // "6,5 Liter"
	check("brake_fluid_spec", "DOT 4 plus", oil, "carwiki.de")
	check("coolant_spec", "MB 325.0", "https://example.org/kuehlmittel", "example.org")
	check("wheel_lug_torque_nm", 110.0, adac, "adac.de")   // cited without the trailing slash
	check("tire_pressure_front_bar", 2.3, adac, "adac.de") // unit stripped
	for key, why := range map[string]string{
		"transmission_fluid_spec":       "is not written in the cited result",
		"transmission_fluid_capacity_l": "cites a URL that was no search result",
		"differential_fluid_spec":       "was not found",
		"coolant_capacity_l":            "is out of range",
		"tire_pressure_rear_bar":        "differs from the cited result (2,5 bar)",
		"brake_fluid_capacity_l":        "is missing from the answer",
	} {
		if g := got[key]; g.Value != nil || g.SourceURL != nil {
			t.Errorf("%s %s but was kept: %#v", key, why, g)
		}
	}

	// One Tavily search per topic, with the vehicle and the bearer key.
	all := strings.Join(f.queries, " | ")
	if len(f.queries) != 4 || f.tavilyAuth != "Bearer tavily-key" || strings.Count(all, "Mercedes-Benz C-Class S203 2006 OM646") != 4 {
		t.Fatalf("searches %q auth %q", f.queries, f.tavilyAuth)
	}
	for _, topic := range []string{"Motoröl", "Getriebeöl", "Kühlmittel", "Reifendruck"} {
		if !strings.Contains(all, topic) {
			t.Errorf("no search for %s: %q", topic, f.queries)
		}
	}
	// Gemini gets the results in the prompt, no search tool, and a JSON schema.
	if _, ok := f.gemini["tools"]; ok {
		t.Error("Gemini request must not use tools")
	}
	cfg, _ := json.Marshal(f.gemini["generationConfig"])
	contents, _ := json.Marshal(f.gemini["contents"])
	if !strings.Contains(string(cfg), `"responseMimeType":"application/json"`) || !strings.Contains(string(cfg), `"tire_pressure_rear_bar"`) {
		t.Errorf("generation config %s", cfg)
	}
	prompt := string(contents)
	if !strings.Contains(prompt, "URL: https://www.carwiki.de/mercedes/w203/oel") || !strings.Contains(prompt, "Radschrauben mit 110 Nm") ||
		strings.Count(prompt, "URL: https://www.carwiki.de/mercedes/w203/oel") != 1 || !strings.Contains(prompt, "0710/472") ||
		strings.Contains(prompt, "javascript:") || strings.Contains(prompt, "nohost") {
		t.Errorf("prompt %s", prompt)
	}
}

func TestLookupErrors(t *testing.T) {
	ctx := context.Background()

	c := newFakes(t, &fakes{results: map[string][]Source{}})
	if _, err := c.Lookup(ctx, w203); !errors.Is(err, ErrNoSources) {
		t.Fatalf("no results: %v", err)
	}

	c = newFakes(t, &fakes{tavilyStatus: 432})
	var search *SearchError
	if _, err := c.Lookup(ctx, w203); !errors.As(err, &search) || search.Status != 432 || !strings.Contains(search.Message, "usage limit") {
		t.Fatalf("tavily limit: %v", err)
	}

	src := map[string][]Source{"Motoröl": {{Title: "x", URL: "https://carwiki.de/x", Content: "5W-30"}}}
	c = newFakes(t, &fakes{results: src, answer: "Sorry, nothing found."})
	if _, err := c.Lookup(ctx, w203); err == nil || !strings.Contains(err.Error(), "no JSON") {
		t.Fatalf("prose answer: %v", err)
	}

	c = newFakes(t, &fakes{results: src, answer: "{}"})
	c.Model = "gemini-2.5-flash"
	var api *APIError
	if _, err := c.Lookup(ctx, w203); !errors.As(err, &api) || api.Status != http.StatusNotFound {
		t.Fatalf("retired model: %v", err)
	}
	if New("g", "t", "").Model != DefaultModel || New("g", "t", "gemini-9").Model != "gemini-9" {
		t.Fatal("model default or override")
	}
}

func TestLookupTimeout(t *testing.T) {
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(time.Second):
		}
	}))
	defer slow.Close()
	c := New("g", "t", "")
	c.TavilyURL, c.Timeout = slow.URL, 50*time.Millisecond
	if _, err := c.Lookup(context.Background(), w203); !errors.Is(err, ErrTimeout) {
		t.Fatalf("slow upstream: %v", err)
	}
	if New("g", "t", "").Timeout != DefaultTimeout {
		t.Fatal("default timeout")
	}
}

func TestTyrePressureRanges(t *testing.T) {
	f := &fakes{
		results: map[string][]Source{"Reifendruck": {
			{Title: "C 220 CDI (phase II) 110 kW Sedan 2004-", URL: "https://www.tpressure.com/w203", Content: "195/65R 15 91V | 2.2-2.4 bar 32-35 psi | 2.2-2.9 bar 32-42 psi"},
			{Title: "Reifendruck", URL: "https://carwiki.de/c", Content: "Vorne 2,3 bar."},
		}},
		answer: `{
		  "tire_pressure_front_bar": {"value": 2.2, "value_max": 2.4, "source_url": "https://www.tpressure.com/w203", "source_name": "tpressure.com"},
		  "tire_pressure_rear_bar": {"value": 2.2, "value_max": 3.1, "source_url": "https://www.tpressure.com/w203", "source_name": "tpressure.com"}
		}`,
	}
	got, err := newFakes(t, f).Lookup(context.Background(), w203)
	if err != nil {
		t.Fatal(err)
	}
	if front := got["tire_pressure_front_bar"]; front.Value != 2.2 || front.ValueMax == nil || *front.ValueMax != 2.4 {
		t.Errorf("stated range %+v", front)
	}
	// 3.1 is not the range the source writes: only the stated 2.2 bar is kept.
	if rear := got["tire_pressure_rear_bar"]; rear.Value != 2.2 || rear.ValueMax != nil {
		t.Errorf("invented maximum %+v", rear)
	}
	schema, _ := json.Marshal(f.gemini["generationConfig"])
	if !strings.Contains(string(schema), `"value_max"`) {
		t.Errorf("schema without value_max: %s", schema)
	}

	for _, c := range []struct {
		text   string
		lo, hi float64
		want   bool
	}{
		{"2.2-2.4 bar 32-35 psi", 2.2, 2.4, true},
		{"vorne 2,2 – 2,4 bar", 2.2, 2.4, true},
		{"2,2 bis 2,4 bar", 2.2, 2.4, true},
		{"2.2-2.9 bar", 2.2, 2.4, false},
		{"32-35 psi", 32, 35, false},
		{"2.2 bar vorne, 2.4 bar hinten", 2.2, 2.4, false},
	} {
		if got := statesRange(c.text, c.lo, c.hi, bars); got != c.want {
			t.Errorf("statesRange(%q, %v, %v) = %v", c.text, c.lo, c.hi, got)
		}
	}
}

func TestGeminiOverloadRetries(t *testing.T) {
	src := map[string][]Source{"Motoröl": {{Title: "x", URL: "https://carwiki.de/x", Content: "SAE 5W-30"}}}
	answer := `{"engine_oil_viscosity": {"value": "5W-30", "source_url": "https://carwiki.de/x", "source_name": "carwiki.de"}}`

	f := &fakes{results: src, answer: answer, overloaded: 2}
	got, err := newFakes(t, f).Lookup(context.Background(), w203)
	if err != nil || got["engine_oil_viscosity"].Value != "5W-30" || f.geminiCalls != 3 {
		t.Fatalf("two 503s then success: %v, %d calls", err, f.geminiCalls)
	}

	f = &fakes{results: src, answer: answer, overloaded: 99}
	var api *APIError
	if _, err := newFakes(t, f).Lookup(context.Background(), w203); !errors.As(err, &api) || api.Status != http.StatusServiceUnavailable || f.geminiCalls != 3 {
		t.Fatalf("still overloaded: %v, %d calls", err, f.geminiCalls)
	}
}

func TestTyreSearchUsesWholePages(t *testing.T) {
	block := "Mercedes-Benz C 220 CDI (phase II) 110 kW Sedan 2004- | 195/65R 15 91V | 2.2-2.4 bar | 2.2-2.9 bar"
	f := &fakes{
		names: []string{"C 220 CDI", "220 CDI"},
		results: map[string][]Source{"Reifendruck": {
			{Title: "W203 tyre pressure", URL: "https://www.tpressure.com/w203", Content: "C 200 Kompressor (phase II) 2.1-2.9 bar", RawContent: "# W203\n" + strings.Repeat("other variants | ", 2000) + block + strings.Repeat(" | more variants", 2000)},
		}},
		answer: `{"tire_pressure_front_bar": {"value": 2.2, "value_max": 2.4, "source_url": "https://www.tpressure.com/w203", "source_name": "tpressure.com"}}`,
	}
	got, err := newFakes(t, f).Lookup(context.Background(), w203)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.rawQueries) != 1 || !strings.Contains(f.rawQueries[0], "Reifendruck") {
		t.Fatalf("whole pages requested for %q", f.rawQueries)
	}
	// The engine name aims every search; only the passage naming it reaches the prompt.
	for _, q := range f.queries {
		if !strings.Contains(q, "C 220 CDI") {
			t.Errorf("search without engine name: %q", q)
		}
	}
	contents, _ := json.Marshal(f.gemini["contents"])
	if !strings.Contains(string(contents), "C 220 CDI (phase II)") || strings.Count(string(contents), "other variants") > 100 {
		t.Errorf("prompt has %d chars, block present: %v", len(contents), strings.Contains(string(contents), "C 220 CDI (phase II)"))
	}
	// The range is verified against the whole page, not the excerpt.
	if p := got["tire_pressure_front_bar"]; p.Value != 2.2 || p.ValueMax == nil || *p.ValueMax != 2.4 {
		t.Errorf("range %+v", p)
	}
}

func TestStates(t *testing.T) {
	for _, c := range []struct {
		text  string
		value any
		unit  *regexp.Regexp
		want  bool
	}{
		{"Füllmenge 6,5 l", 6.5, litres, true},
		{"Füllmenge 6.5 Liter", 6.5, litres, true},
		{"Inhalt [Liter]: 8; SAE 5W-30", 8.0, litres, true},
		{"Füllmenge 6,8 l", 6.5, litres, false},
		{"Ölwechsel nach 6.5 Jahren", 6.5, litres, false},
		{"| 2.1-2.3 bar 30-33 psi |", 2.1, bars, true},
		{"vorne 2,5 und hinten 3,1", 2.5, bars, false},
		{"Bauteil 2.3 im Schema", 2.3, bars, false},
		{"mit 110 Nm anziehen", 110.0, newton, true},
		{"Radschrauben 110nm", 110.0, newton, true},
		{"110 PS Diesel", 110.0, newton, false},
		{"SAE 5W30", "5W-30", nil, true},
		{"MB-Freigabe 229.51", "MB 229.51", nil, true},
		{"MB 229.31", "MB 229.51", nil, false},
		{"DOT4", "DOT 4", nil, true},
		{"G13", "G 12", nil, false},
	} {
		if got := states(c.text, c.value, c.unit); got != c.want {
			t.Errorf("states(%q, %v) = %v", c.text, c.value, got)
		}
	}
}

func mustJSON(v any) string {
	if v == nil {
		return "[]"
	}
	b, _ := json.Marshal(v)
	return string(b)
}

func deref(p *string) string {
	if p == nil {
		return "<nil>"
	}
	return *p
}

func TestKeysPerVehicleType(t *testing.T) {
	car, moto := strings.Join(Keys("car"), ","), strings.Join(Keys("motorcycle"), ",")
	for _, k := range []string{"tire_size_front", "tire_size_rear", "spark_plug_type", "spark_plug_gap_min_mm", "spark_plug_count", "oil_filter_part_number"} {
		if !strings.Contains(car, k) || !strings.Contains(moto, k) {
			t.Errorf("%s missing", k)
		}
	}
	for _, k := range []string{"final_drive", "sprocket_front_teeth", "chain_links", "chain_size", "fork_oil_spec", "fork_oil_capacity_ml", "valve_clearance_intake_min_mm"} {
		if strings.Contains(car, k) || !strings.Contains(moto, k) {
			t.Errorf("%s: car %v, motorcycle %v", k, strings.Contains(car, k), strings.Contains(moto, k))
		}
	}
	// The schema and prompt ask for exactly the type's keys.
	fs := fieldsFor("car")
	schema, _ := json.Marshal(responseSchema(fs))
	p := prompt(w203, fs, nil)
	if strings.Contains(string(schema), "chain_links") || strings.Contains(p, "chain_links") || !strings.Contains(p, "tire_size_front") {
		t.Errorf("car schema or prompt has motorcycle fields")
	}
}

func TestLookupMotorcycle(t *testing.T) {
	const manual = "https://www.mt07.de/handbuch"
	f := &fakes{
		results: map[string][]Source{
			"Kette": {{Title: "MT-07 Wartung", URL: manual, Content: "Antrieb: Kette 525, 108 Glieder, Ritzel 16 Zähne, Kettenrad 43. " +
				"Ventilspiel Einlass 0,10-0,15 mm, Auslass 0,22–0,27 mm. Zündkerze NGK LMAR8A-9, Elektrodenabstand 0,8-0,9 mm. " +
				"Reifen vorne 120/70 ZR17M/C (58W), hinten 180/55ZR17 M/C (73W). Ölfilter 5GH-13440-61. Gabelöl 495 ml pro Holm."}},
		},
		answer: `{
		  "final_drive": {"value": "Chain", "source_url": "` + manual + `", "source_name": "mt07.de"},
		  "chain_size": {"value": "525", "source_url": "` + manual + `", "source_name": "mt07.de"},
		  "chain_links": {"value": 400, "source_url": "` + manual + `", "source_name": "mt07.de"},
		  "sprocket_front_teeth": {"value": 16, "source_url": "` + manual + `", "source_name": "mt07.de"},
		  "sprocket_rear_teeth": {"value": 43, "source_url": "` + manual + `", "source_name": "mt07.de"},
		  "fork_oil_capacity_ml": {"value": 495, "source_url": "` + manual + `", "source_name": "mt07.de"},
		  "valve_clearance_intake_min_mm": {"value": 0.10, "value_max": 0.15, "source_url": "` + manual + `", "source_name": "mt07.de"},
		  "valve_clearance_exhaust_min_mm": {"value": 0.25, "value_max": null, "source_url": "` + manual + `", "source_name": "mt07.de"},
		  "spark_plug_type": {"value": "NGK LMAR8A-9", "source_url": "` + manual + `", "source_name": "mt07.de"},
		  "spark_plug_gap_min_mm": {"value": 0.8, "value_max": 0.9, "source_url": "` + manual + `", "source_name": "mt07.de"},
		  "tire_size_front": {"value": "120/70 ZR17 58W", "source_url": "` + manual + `", "source_name": "mt07.de"},
		  "tire_size_rear": {"value": "180/55 ZR17 M/C (73W) for the rear wheel of this motorcycle", "source_url": "` + manual + `", "source_name": "mt07.de"},
		  "oil_filter_part_number": {"value": "5GH-13440-61", "source_url": "` + manual + `", "source_name": "mt07.de"}
		}`,
	}
	c := newFakes(t, f)
	v := Vehicle{Make: "Yamaha", Model: "MT-07", ModelYear: 2018, VehicleType: "motorcycle"}
	got, err := c.Lookup(context.Background(), v)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != len(Keys("motorcycle")) {
		t.Fatalf("keys %d", len(got))
	}
	for key, want := range map[string]any{
		"final_drive": "chain", "chain_size": "525", "sprocket_front_teeth": 16.0, "sprocket_rear_teeth": 43.0,
		"fork_oil_capacity_ml": 495.0, "valve_clearance_intake_min_mm": 0.1, "spark_plug_type": "NGK LMAR8A-9",
		"spark_plug_gap_min_mm": 0.8, "oil_filter_part_number": "5GH-13440-61",
		// The source writes "120/70 ZR17M/C (58W)": its words are there.
		"tire_size_front": "120/70 ZR17 58W",
	} {
		if got[key].Value != want {
			t.Errorf("%s = %#v, want %#v", key, got[key].Value, want)
		}
	}
	if m := got["valve_clearance_intake_min_mm"].ValueMax; m == nil || *m != 0.15 {
		t.Errorf("intake max %v", m)
	}
	if m := got["spark_plug_gap_min_mm"].ValueMax; m == nil || *m != 0.9 {
		t.Errorf("gap max %v", m)
	}
	for key, why := range map[string]string{
		"chain_links":                    "is out of range",
		"valve_clearance_exhaust_min_mm": "is not in the source",
		"tire_size_rear":                 "is longer than the field allows",
	} {
		if got[key].Value != nil {
			t.Errorf("%s %s but was kept: %#v", key, why, got[key].Value)
		}
	}
	all := strings.Join(f.queries, " | ")
	if len(f.queries) != 4 || !strings.Contains(all, "Kette") || !strings.Contains(all, "Ventilspiel") || strings.Contains(all, "Radschrauben") {
		t.Fatalf("motorcycle searches %q", f.queries)
	}
}

// excerptUncapped is excerpt before passages were capped: every mention
// becomes a span, so it shows what excerpt must still return.
func excerptUncapped(page string, names []string) string {
	if page == "" || len(names) == 0 {
		return ""
	}
	lower := strings.ToLower(page)
	type span struct{ from, to int }
	var spans []span
	for _, n := range names {
		needle := strings.ToLower(n)
		for i := 0; ; {
			j := strings.Index(lower[i:], needle)
			if j < 0 {
				break
			}
			at := i + j
			spans = append(spans, span{max(0, at-200), min(len(page), at+3500)})
			i = at + len(needle)
		}
	}
	if len(spans) == 0 {
		return ""
	}
	sort.SliceStable(spans, func(i, j int) bool { return spans[i].from < spans[j].from })
	var b strings.Builder
	cur := spans[0]
	flush := func(s span) {
		for s.from > 0 && !utf8.RuneStart(page[s.from]) {
			s.from--
		}
		for s.to < len(page) && !utf8.RuneStart(page[s.to]) {
			s.to++
		}
		if b.Len() > 0 {
			b.WriteString("\n[…]\n")
		}
		b.WriteString(page[s.from:s.to])
	}
	for _, s := range spans[1:] {
		if s.from <= cur.to {
			cur.to = max(cur.to, s.to)
			continue
		}
		flush(cur)
		cur = s
	}
	flush(cur)
	return truncate(b.String(), maxRawContent)
}

func TestExcerptMatchesUncapped(t *testing.T) {
	names := []string{"M271", "M 271 E18", "OM646"}
	filler := func(n int) string { return strings.Repeat("Ölwechsel nach Herstellervorgabe — ", n) }
	pages := map[string]string{
		"none":   filler(100),
		"one":    filler(20) + "M271 | 5.5 l | 229.5" + filler(200),
		"sparse": filler(200) + "OM646 6.5 l" + filler(300) + "m271 5.5 l" + filler(10) + "M 271 E18 Kompressor" + filler(400),
		// A table naming the engine in every row: dense, overlapping mentions.
		"table": filler(5) + strings.Repeat("| M271 | 5.5 l | 229.5 |\n", 3000) + filler(50),
		// Mentions further apart than a passage, more than the cap per name.
		"spread": strings.Repeat(filler(150)+"M271 OM646 ", 200),
		"mixed":  strings.Repeat("M 271 E18 "+filler(3)+"OM646 "+filler(120), 300),
	}
	for name, page := range pages {
		got, want := excerpt(page, names), excerptUncapped(page, names)
		if got != want {
			t.Errorf("%s: excerpt differs (%d vs %d runes)", name, utf8.RuneCountInString(got), utf8.RuneCountInString(want))
		}
	}
}

func TestExcerptLargePage(t *testing.T) {
	// About 4 MiB, naming three engines over and over.
	row := "| M271 | 5.5 l | OM646 | 6.5 l | M 271 E18 | 229.5 |\n"
	page := "# Specs\n" + strings.Repeat(row+strings.Repeat("x", 40), 4<<20/(len(row)+40))
	got := excerpt(page, []string{"M271", "OM646", "M 271 E18"})
	if !strings.HasPrefix(got, "# Specs\n"+row) || utf8.RuneCountInString(got) > maxRawContent {
		t.Fatalf("excerpt starts %q, %d runes", got[:min(len(got), 80)], utf8.RuneCountInString(got))
	}

	// Many separate passages of one name: the first is still there.
	sep := strings.Repeat("y", 4000)
	page = "intro OM646 first passage" + strings.Repeat(sep+"OM646 later", 1000)
	got = excerpt(page, []string{"OM646"})
	if !strings.HasPrefix(got, "intro OM646 first passage") || utf8.RuneCountInString(got) > maxRawContent {
		t.Fatalf("capped excerpt starts %q, %d runes", got[:min(len(got), 80)], utf8.RuneCountInString(got))
	}
}
