package main

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/app-torq/torq/internal/db"
	"github.com/app-torq/torq/internal/search"
	"github.com/app-torq/torq/internal/store"
)

func TestSeedDemoSearchableData(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	for _, kv := range os.Environ() {
		if k, _, ok := strings.Cut(kv, "="); ok && strings.HasPrefix(k, "TORQ_") {
			t.Setenv(k, "")
		}
	}
	t.Setenv("TORQ_ENABLE_SEED", "true")
	t.Setenv("TORQ_DATA_DIR", dir)

	if err := seedDemo(nil); err != nil {
		t.Fatalf("seedDemo: %v", err)
	}

	d, err := db.Open(dir)
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	defer func() { _ = d.Close() }()

	svc := search.New(store.New(d.Reader))
	fullVis := search.Visibility{
		ServiceLogs: true,
		Repairs:     true,
		Accessories: true,
		Notes:       true,
		VehicleIDs:  true,
	}

	cases := []struct {
		query string
		kind  search.Kind
	}{
		{query: "HU718/5x", kind: search.KindService},
		{query: "1K0 698 151", kind: search.KindService},
		{query: "P0171", kind: search.KindProject},
		{query: "P0201", kind: search.KindProject},
		{query: "P0302", kind: search.KindProject},
	}

	ctx := context.Background()
	for _, tc := range cases {
		res, err := svc.Search(ctx, search.Request{
			Raw:        tc.query,
			Kinds:      []search.Kind{tc.kind},
			Visibility: fullVis,
		})
		if err != nil {
			t.Fatalf("Search(%q): %v", tc.query, err)
		}
		if len(res.Items) == 0 {
			t.Errorf("Search(%q, kind=%s) returned 0 hits", tc.query, tc.kind)
		}
	}
}
