package library

import (
	"bytes"
	"context"
	"errors"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/app-torq/torq/internal/store"
	"github.com/app-torq/torq/internal/testutil"
)

// fakeExtract returns fixed page texts, or err.
func fakeExtract(pages []string, err error) func(context.Context, string) ([]string, error) {
	return func(context.Context, string) ([]string, error) { return pages, err }
}

func storeDoc(t *testing.T, s *Service) store.LibraryDocument {
	t.Helper()
	doc, err := s.Store(context.Background(), bytes.NewReader(makePDF(manual, false)), NewDocument{FileName: "m.pdf", Source: SourceUpload})
	if err != nil {
		t.Fatal(err)
	}
	return doc
}

func pagesOf(t *testing.T, s *Service, id int64) []store.ListLibraryPagesRow {
	t.Helper()
	rows, err := store.New(s.DB.Reader).ListLibraryPages(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return rows
}

func sources(rows []store.ListLibraryPagesRow) []string {
	out := make([]string, len(rows))
	for i, r := range rows {
		out[i] = r.TextSource
	}
	return out
}

func TestIndexerWithoutOCR(t *testing.T) {
	s, _ := newService(t, 1<<20)
	ctx := context.Background()
	ix := s.Indexer
	ix.Extract = fakeExtract(manual, nil)
	doc := storeDoc(t, s)

	ix.drain(ctx)
	got, _ := s.Get(ctx, doc.ID)
	if got.Status != StatusReady || got.PageCount != 3 || got.PagesWithoutText != 1 || !got.IndexedAt.Valid || got.Failure != "" {
		t.Fatalf("doc = %+v", got)
	}
	if src := sources(pagesOf(t, s, doc.ID)); !slices.Equal(src, []string{TextPDF, TextNone, TextPDF}) {
		t.Fatalf("sources = %v", src)
	}

	// Captions survive a reindex; pages beyond the new count go.
	if _, err := store.New(s.DB.Writer).SetLibraryPageCaption(ctx, store.SetLibraryPageCaptionParams{Caption: "bolts", DocumentID: doc.ID, Page: 1}); err != nil {
		t.Fatal(err)
	}
	ix.Extract = fakeExtract([]string{"caliper bolt 125 Nm", "now with text"}, nil)
	if _, err := s.Reindex(ctx, doc.ID); err != nil {
		t.Fatal(err)
	}
	ix.drain(ctx)
	rows := pagesOf(t, s, doc.ID)
	if len(rows) != 2 || rows[0].Caption != "bolts" || rows[1].TextSource != TextPDF {
		t.Fatalf("pages after reindex = %+v", rows)
	}
	page, _ := store.New(s.DB.Reader).GetLibraryPage(ctx, store.GetLibraryPageParams{DocumentID: doc.ID, Page: 1})
	if page.Text != "caliper bolt 125 Nm" {
		t.Fatalf("text = %q", page.Text)
	}
	got, _ = s.Get(ctx, doc.ID)
	if got.PageCount != 2 || got.PagesWithoutText != 0 {
		t.Fatalf("after reindex = %+v", got)
	}
}

func TestIndexerOCR(t *testing.T) {
	s, _ := newService(t, 1<<20)
	ctx := context.Background()
	ix := s.Indexer
	ix.Extract = fakeExtract([]string{"text", "", "", "more text"}, nil)
	var asked []int
	ix.OCR = func(_ context.Context, _ string, page int) (string, error) {
		asked = append(asked, page)
		switch page {
		case 2:
			return " brake\n disc  ", nil
		default:
			return "", errors.New("tesseract failed")
		}
	}
	doc := storeDoc(t, s)
	ix.drain(ctx)

	if !slices.Equal(asked, []int{2, 3}) {
		t.Fatalf("OCR asked for %v", asked)
	}
	got, _ := s.Get(ctx, doc.ID)
	if got.Status != StatusReady || got.PageCount != 4 || got.PagesWithoutText != 1 {
		t.Fatalf("doc = %+v", got)
	}
	if src := sources(pagesOf(t, s, doc.ID)); !slices.Equal(src, []string{TextPDF, TextOCR, TextNone, TextPDF}) {
		t.Fatalf("sources = %v", src)
	}
	page, _ := store.New(s.DB.Reader).GetLibraryPage(ctx, store.GetLibraryPageParams{DocumentID: doc.ID, Page: 2})
	if page.Text != "brake disc" {
		t.Fatalf("OCR text = %q", page.Text)
	}
}

func TestIndexerFailures(t *testing.T) {
	cases := []struct {
		name    string
		extract error
		remove  bool
		want    string
	}{
		{"encrypted", &FailureError{Code: FailureEncrypted}, false, FailureEncrypted},
		{"timeout", &FailureError{Code: FailureTimeout}, false, FailureTimeout},
		{"other", errors.New("exit status 2"), false, FailureUnreadable},
		{"missing file", nil, true, FailureFileMissing},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s, _ := newService(t, 1<<20)
			ctx := context.Background()
			s.Indexer.Extract = fakeExtract(manual, c.extract)
			doc := storeDoc(t, s)
			if c.remove {
				if err := os.Remove(s.Path(doc)); err != nil {
					t.Fatal(err)
				}
			}
			s.Indexer.drain(ctx)
			got, _ := s.Get(ctx, doc.ID)
			if got.Status != StatusFailed || got.Failure != c.want {
				t.Fatalf("doc = %+v", got)
			}
			// A failed document can be queued again and then succeeds.
			s.Indexer.Extract = fakeExtract(manual, nil)
			if !c.remove {
				if _, err := s.Reindex(ctx, doc.ID); err != nil {
					t.Fatal(err)
				}
				s.Indexer.drain(ctx)
				if got, _ := s.Get(ctx, doc.ID); got.Status != StatusReady || got.Failure != "" {
					t.Fatalf("after reindex = %+v", got)
				}
			}
		})
	}
}

func TestIndexerDeletedWhileIndexing(t *testing.T) {
	s, _ := newService(t, 1<<20)
	ctx := context.Background()
	doc := storeDoc(t, s)
	s.Indexer.Extract = func(context.Context, string) ([]string, error) {
		if err := s.Delete(ctx, doc.ID); err != nil {
			t.Error(err)
		}
		return manual, nil
	}
	s.Indexer.drain(ctx)
	if rows := pagesOf(t, s, doc.ID); len(rows) != 0 {
		t.Fatalf("pages of a deleted document: %v", rows)
	}
}

func TestIndexerRunRequeuesAndWakes(t *testing.T) {
	s, _ := newService(t, 1<<20)
	ix := s.Indexer
	ix.Extract = fakeExtract(manual, nil)
	doc := storeDoc(t, s)
	// An earlier run stopped in the middle of this document.
	if err := ix.setStatus(context.Background(), store.New(s.DB.Writer), doc, StatusIndexing, 0, 0); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { ix.Run(ctx); close(done) }()
	t.Cleanup(func() { cancel(); <-done })

	waitReady := func(id int64) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			if got, _ := s.Get(context.Background(), id); got.Status == StatusReady {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("document %d not ready", id)
	}
	waitReady(doc.ID)
	// Store wakes the running indexer.
	waitReady(storeDoc(t, s).ID)
}

func TestIndexerSearchPositionedWords(t *testing.T) {
	s, vehicle := newService(t, 1<<20)
	ctx := context.Background()
	s.Indexer.Extract = func(_ context.Context, path string) ([]string, error) {
		var out bytes.Buffer
		if err := RunExtract(path, &out); err != nil {
			return nil, err
		}
		return parseExtract(&out)
	}
	// \250 is the diaeresis in WinAnsiEncoding, drawn over the letter
	// before it as LaTeX does.
	content := testutil.MakePDFContent([]string{"BT /F1 12 Tf 72 700 Td (Front) Tj 40 0 Td (brake) Tj 40 0 Td (caliper) Tj -80 -14 Td (bolt) Tj " +
		"40 0 Td (O) Tj 2 2 Td (\\250) Tj 4 -2 Td (zgu) Tj 16 2 Td (\\250) Tj 2 -2 Td (r) Tj ET"})
	doc, err := s.Store(ctx, bytes.NewReader(content), NewDocument{FileName: "m.pdf", Source: SourceUpload, VehicleID: &vehicle})
	if err != nil {
		t.Fatal(err)
	}
	s.Indexer.drain(ctx)
	for _, term := range []string{"brake", "caliper", "bolt", "ozgur", "özgür"} {
		hits, _, err := s.Search(ctx, Query{Terms: []string{term}})
		if err != nil {
			t.Fatal(err)
		}
		if len(hits) != 1 || hits[0].DocumentID != doc.ID || hits[0].Page != 1 {
			t.Errorf("%s: hits = %+v", term, hits)
		}
	}
}
