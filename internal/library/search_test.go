package library

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/app-torq/torq/internal/store"
)

// indexed stores a document for vehicleID (nil = general) and writes its
// page texts directly.
func indexed(t *testing.T, s *Service, title string, vehicleID *int64, pages ...string) int64 {
	t.Helper()
	ctx := context.Background()
	doc, err := s.Store(ctx, strings.NewReader("%PDF-1.7\n"), NewDocument{Title: title, FileName: "x.pdf", Source: SourceUpload, VehicleID: vehicleID})
	if err != nil {
		t.Fatal(err)
	}
	for i, text := range pages {
		if err := store.New(s.DB.Writer).UpsertLibraryPageText(ctx, store.UpsertLibraryPageTextParams{
			DocumentID: doc.ID, Page: int64(i + 1), Text: text, TextSource: TextPDF,
		}); err != nil {
			t.Fatal(err)
		}
	}
	return doc.ID
}

func TestMatchExpression(t *testing.T) {
	for _, tc := range []struct {
		terms []string
		want  string
	}{
		{[]string{"brake"}, `"brake"*`},
		{[]string{"brake", "caliper"}, `"brake"* AND "caliper"*`},
		{[]string{"brake pad"}, `"brake pad"*`},
		{[]string{`a"b`}, `"a""b"*`},
		{[]string{"--", "nm"}, `"nm"*`},
		{[]string{"°", "*"}, ``},
	} {
		if got := MatchExpression(tc.terms); got != tc.want {
			t.Errorf("MatchExpression(%q) = %q, want %q", tc.terms, got, tc.want)
		}
	}
}

func TestSearch(t *testing.T) {
	s, vehicle := newService(t, 1<<20)
	ctx := context.Background()
	other, err := store.New(s.DB.Writer).CreateVehicle(ctx, store.CreateVehicleParams{
		Make: "VW", Model: "Golf", OdometerUnit: "km", VehicleType: "car", CurrentOdometerKm: 1, CreatedAt: "x", UpdatedAt: "x",
	})
	if err != nil {
		t.Fatal(err)
	}
	manualID := indexed(t, s, "BMW manual", &vehicle, "Front brake caliper bolt 120 Nm", "Engine oil 5W-30 capacity 6.5 l", "Bremsflüssigkeit wechseln")
	golfID := indexed(t, s, "Golf manual", &other.ID, "Brake caliper bolt 90 Nm")
	generalID := indexed(t, s, "Torque table", nil, "Wheel bolts 120 Nm", "nothing here")
	if _, err := store.New(s.DB.Writer).SetLibraryPageCaption(ctx, store.SetLibraryPageCaptionParams{
		Caption: "Wheel alignment specs", DocumentID: generalID, Page: 2,
	}); err != nil {
		t.Fatal(err)
	}

	search := func(q Query) []Hit {
		t.Helper()
		hits, _, err := s.Search(ctx, q)
		if err != nil {
			t.Fatal(err)
		}
		return hits
	}
	docs := func(hits []Hit) []int64 {
		out := []int64{}
		for _, h := range hits {
			out = append(out, h.DocumentID)
		}
		slices.Sort(out)
		return out
	}

	// Prefix matching, every term must match, case and diacritics ignored.
	if got := docs(search(Query{Terms: []string{"calip"}})); !slices.Equal(got, []int64{manualID, golfID}) {
		t.Errorf("calip: %v", got)
	}
	if got := docs(search(Query{Terms: []string{"brake", "120"}})); !slices.Equal(got, []int64{manualID}) {
		t.Errorf("brake 120: %v", got)
	}
	if hits := search(Query{Terms: []string{"bremsflussigkeit"}}); len(hits) != 1 || hits[0].Page != 3 {
		t.Errorf("diacritics: %+v", hits)
	}
	// A phrase matches its words next to each other; "5w-30" tokenises the
	// same way in query and text.
	if hits := search(Query{Terms: []string{"caliper bolt"}}); len(hits) != 2 {
		t.Errorf("phrase: %+v", hits)
	}
	if hits := search(Query{Terms: []string{"5w-30"}}); len(hits) != 1 || hits[0].Page != 2 || hits[0].Match != MatchText {
		t.Errorf("5w-30: %+v", hits)
	}
	if hits := search(Query{Terms: []string{"bolt", "-"}}); len(hits) != 3 {
		t.Errorf("term without letters is ignored: %+v", hits)
	}
	if hits := search(Query{Terms: []string{"--"}}); len(hits) != 0 {
		t.Errorf("no terms: %+v", hits)
	}
	// FTS syntax in the input is just text.
	if hits := search(Query{Terms: []string{`nm" OR "x`, "AND", "NEAR(a"}}); len(hits) != 0 {
		t.Errorf("syntax: %+v", hits)
	}

	// Visibility: the hidden vehicle's documents are left out, general ones stay.
	if got := docs(search(Query{Terms: []string{"bolt"}, Visible: []int64{vehicle}})); !slices.Equal(got, []int64{manualID, generalID}) {
		t.Errorf("visible: %v", got)
	}
	if got := docs(search(Query{Terms: []string{"bolt"}, Visible: []int64{}})); !slices.Equal(got, []int64{generalID}) {
		t.Errorf("no vehicles: %v", got)
	}
	// The vehicle filter keeps general documents.
	if got := docs(search(Query{Terms: []string{"bolt"}, VehicleID: other.ID})); !slices.Equal(got, []int64{golfID, generalID}) {
		t.Errorf("vehicle filter: %v", got)
	}
	if got := docs(search(Query{Terms: []string{"bolt"}, VehicleID: other.ID, Visible: []int64{vehicle}})); !slices.Equal(got, []int64{generalID}) {
		t.Errorf("hidden vehicle filter: %v", got)
	}

	// The document filter narrows to the listed documents; an empty list is
	// no filter, an unknown ID matches nothing.
	if got := docs(search(Query{Terms: []string{"calip"}, DocumentIDs: []int64{golfID}})); !slices.Equal(got, []int64{golfID}) {
		t.Errorf("document filter: %v", got)
	}
	if got := docs(search(Query{Terms: []string{"calip"}, DocumentIDs: []int64{}})); !slices.Equal(got, []int64{manualID, golfID}) {
		t.Errorf("empty document filter: %v", got)
	}
	if got := docs(search(Query{Terms: []string{"calip"}, DocumentIDs: []int64{generalID + 100}})); len(got) != 0 {
		t.Errorf("unknown document: %v", got)
	}
	// A hidden document stays hidden when listed.
	if got := docs(search(Query{Terms: []string{"bolt"}, DocumentIDs: []int64{golfID, generalID}, Visible: []int64{vehicle}})); !slices.Equal(got, []int64{generalID}) {
		t.Errorf("hidden document filter: %v", got)
	}
	// General only drops vehicle documents, also with the other filters.
	if got := docs(search(Query{Terms: []string{"bolt"}, GeneralOnly: true})); !slices.Equal(got, []int64{generalID}) {
		t.Errorf("general only: %v", got)
	}
	if got := docs(search(Query{Terms: []string{"bolt"}, GeneralOnly: true, VehicleID: vehicle})); !slices.Equal(got, []int64{generalID}) {
		t.Errorf("general only with vehicle: %v", got)
	}
	if got := docs(search(Query{Terms: []string{"bolt"}, GeneralOnly: true, DocumentIDs: []int64{manualID}})); len(got) != 0 {
		t.Errorf("general only with a vehicle document: %v", got)
	}
	// Vehicle and document filters combine.
	if got := docs(search(Query{Terms: []string{"bolt"}, VehicleID: vehicle, DocumentIDs: []int64{manualID, golfID, generalID}})); !slices.Equal(got, []int64{manualID, generalID}) {
		t.Errorf("vehicle and document filter: %v", got)
	}

	// Caption hits say so and show the caption.
	hits := search(Query{Terms: []string{"alignment"}})
	if len(hits) != 1 || hits[0].Match != MatchCaption || hits[0].Excerpt != "Wheel alignment specs" || hits[0].Page != 2 ||
		hits[0].VehicleID != nil || hits[0].DocumentTitle != "Torque table" {
		t.Errorf("caption: %+v", hits)
	}
	hits = search(Query{Terms: []string{"engine"}})
	if len(hits) != 1 || hits[0].Excerpt != "Engine oil 5W-30 capacity 6.5 l" || hits[0].VehicleID == nil || *hits[0].VehicleID != vehicle {
		t.Errorf("text: %+v", hits)
	}

	// Limit and truncation.
	all, truncated, err := s.Search(ctx, Query{Terms: []string{"bolt"}, Limit: 2})
	if err != nil || len(all) != 2 || !truncated {
		t.Errorf("limit: %d %v %v", len(all), truncated, err)
	}
	if _, truncated, _ := s.Search(ctx, Query{Terms: []string{"bolt"}, Limit: 3}); truncated {
		t.Error("truncated at exactly the limit")
	}
}

func TestSearchExcerptAndRanking(t *testing.T) {
	s, vehicle := newService(t, 1<<20)
	long := strings.Repeat("filler words here ", 40) + "timing belt tensioner" + strings.Repeat(" more filler text", 40)
	// Page 2 is as long as page 1, so only the caption tells them apart.
	other := strings.Repeat("filler words here ", 40) + "timing belt pulley" + strings.Repeat(" more filler text", 40)
	id := indexed(t, s, "Long", &vehicle, long, other)
	if _, err := store.New(s.DB.Writer).SetLibraryPageCaption(context.Background(), store.SetLibraryPageCaptionParams{
		Caption: "Timing belt", DocumentID: id, Page: 1,
	}); err != nil {
		t.Fatal(err)
	}
	hits, _, err := s.Search(context.Background(), Query{Terms: []string{"tensioner"}})
	if err != nil || len(hits) != 1 {
		t.Fatalf("%+v %v", hits, err)
	}
	if ex := hits[0].Excerpt; !strings.Contains(ex, "tensioner") || !strings.HasPrefix(ex, "…") || len([]rune(ex)) > 200 {
		t.Errorf("excerpt %q", ex)
	}
	// The captioned page ranks first.
	hits, _, _ = s.Search(context.Background(), Query{Terms: []string{"timing"}})
	if len(hits) != 2 || hits[0].Page != 1 || hits[0].Match != MatchCaption {
		t.Errorf("ranking %+v", hits)
	}
}
