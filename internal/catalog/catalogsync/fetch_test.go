package catalogsync

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/app-torq/torq/internal/catalog"
	"github.com/app-torq/torq/internal/store"
	"github.com/app-torq/torq/internal/testutil"
)

// upstream fakes the KBA page and GitHub with the synthetic fixtures.
func upstream(t *testing.T, fail, rdwFail *bool) *Fetcher {
	t.Helper()
	workbook := xlsx(t, fz6Rows)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /kba/page.html", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`<a href="/dl/fz6_2023.xlsx?__blob=publicationFile&amp;v=3">2023</a>
			<a href="/dl/fz6_2024.xlsx?__blob=publicationFile&amp;v=2">2024</a>`))
	})
	mux.HandleFunc("GET /dl/fz6_2024.xlsx", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("v") != "2" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(workbook)
	})
	mux.HandleFunc("GET /api/repos/gor3a/vehicle-makes-models/commits/HEAD", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("User-Agent") != "torq/test" {
			http.Error(w, "user agent required", http.StatusForbidden)
			return
		}
		_, _ = w.Write([]byte(`{"sha": "abcdef0123456789"}`))
	})
	mux.HandleFunc("GET /raw/gor3a/vehicle-makes-models/abcdef0123456789/data/json/all.json", func(w http.ResponseWriter, _ *http.Request) {
		if *fail {
			http.Error(w, "unavailable", http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write([]byte(gor3aFixture))
	})
	mux.HandleFunc("GET /rdw/api/views/m9d7-ebf2.json", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"rowsUpdatedAt": 1795158553}`))
	})
	mux.HandleFunc("GET /rdw/resource/m9d7-ebf2.csv", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("$group") == RDWVanGroup {
			if q.Get("$select") != RDWVanSelect || q.Get("$order") != RDWVanGroup || !strings.Contains(q.Get("$where"), "'VOLKSWAGEN','MERCEDES-BENZ',") {
				http.Error(w, "bad van query", http.StatusBadRequest)
				return
			}
			_, _ = w.Write([]byte(rdwVansCSV))
			return
		}
		if q.Get("$where") != RDWAggregateWhere || q.Get("$group") != RDWAggregateGroup {
			http.Error(w, "bad query", http.StatusBadRequest)
			return
		}
		if q.Get("$offset") != "0" { // one page only
			_, _ = w.Write([]byte(strings.SplitN(rdwAggregateCSV, "\n", 2)[0] + "\n"))
			return
		}
		_, _ = w.Write([]byte(rdwAggregateCSV))
	})
	mux.HandleFunc("GET /rdw/resource/8ys7-d773.csv", func(w http.ResponseWriter, r *http.Request) {
		if *rdwFail {
			http.Error(w, "throttled", http.StatusTooManyRequests)
			return
		}
		if !strings.HasPrefix(r.URL.Query().Get("$where"), "kenteken in('") {
			http.Error(w, "bad query", http.StatusBadRequest)
			return
		}
		// The samples of vans and motorcycles are looked up together.
		if q := r.URL.Query().Get("$where"); !strings.Contains(q, "'07MNGR'") || !strings.Contains(q, "'V1AAAA'") {
			http.Error(w, "samples missing", http.StatusBadRequest)
			return
		}
		_, _ = w.Write([]byte(rdwFuelCSV + rdwVanFuelRows))
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	f := NewFetcher("torq/test")
	f.KBAPage, f.GitHubAPI, f.GitHubRaw, f.RDW = srv.URL+"/kba/page.html", srv.URL+"/api", srv.URL+"/raw", srv.URL+"/rdw"
	return f
}

func TestFetcherUpdate(t *testing.T) {
	ctx := context.Background()
	d := testutil.NewDB(t)
	fail, rdwFail := true, true
	f := upstream(t, &fail, &rdwFail)
	now := time.Date(2026, 11, 2, 9, 30, 0, 0, time.UTC)

	// RDW fails first (before gor3a is downloaded), then gor3a.
	if _, err := f.Update(ctx, d, now); err == nil || !strings.Contains(err.Error(), "HTTP 429") {
		t.Fatalf("failed RDW download: %v", err)
	}
	rdwFail = false
	if _, err := f.Update(ctx, d, now); err == nil || !strings.Contains(err.Error(), "HTTP 503") {
		t.Fatalf("failed download: %v", err)
	}
	if m, _ := store.New(d.Reader).GetCatalogMeta(ctx); m.SeedSha256 != "" {
		t.Fatalf("failed update changed the catalog: %+v", m)
	}

	fail = false
	res, err := f.Update(ctx, d, now)
	if err != nil || !res.Imported || res.KBA == 0 || res.Vehicles == 0 {
		t.Fatalf("update %+v %v", res, err)
	}
	makes, err := catalog.Makes(ctx, store.New(d.Reader), catalog.TypeMotorcycle, "duc")
	if err != nil || len(makes) != 1 || makes[0] != "Ducati" {
		t.Fatalf("motorcycle makes after update: %v %v", makes, err)
	}
	if models, err := catalog.Models(ctx, store.New(d.Reader), catalog.TypeVan, "fiat", "", "en"); err != nil || len(models) != 1 || models[0].Name != "Ducato" {
		t.Fatalf("van models after update: %+v %v", models, err)
	}
	meta, err := catalog.LoadMeta(ctx, store.New(d.Reader))
	if err != nil {
		t.Fatal(err)
	}
	if meta.Source != catalog.SourceOnline || meta.Header.GeneratedAt != "2026-11-02T09:30:00Z" ||
		meta.Header.Datasets[0].Stand != "2024-01-01" || meta.Header.Datasets[0].Retrieved != "2026-11-02" ||
		meta.Header.Datasets[1].Commit != "abcdef0123456789" {
		t.Fatalf("meta %+v", meta)
	}

	// Unchanged sources: nothing to import.
	if res, err := f.Update(ctx, d, now.Add(time.Hour)); err != nil || res.Imported {
		t.Fatalf("second update %+v %v", res, err)
	}
}

// TestGor3aCommitMustBeAHash: the commit goes into a download URL, so
// anything but a hex commit hash is refused.
func TestGor3aCommitMustBeAHash(t *testing.T) {
	for _, sha := range []string{"../../../evil/x", "abc", "abcdef0?x=1", "abcdef0123456789abcdef0123456789abcdef0123"} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_ = json.NewEncoder(w).Encode(map[string]string{"sha": sha})
		}))
		f := NewFetcher("torq/test")
		f.GitHubAPI = srv.URL
		if got, err := f.gor3aCommit(context.Background()); err == nil {
			t.Errorf("sha %q accepted as %q", sha, got)
		}
		srv.Close()
	}
}
