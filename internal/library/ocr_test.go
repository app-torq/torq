package library

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/app-torq/torq/internal/store"
)

// Fake tools: FAKE_FAIL names a tool that fails, FAKE_SLEEP a tool that
// hangs; FAKE_TEXT is what tesseract prints. Both append their arguments to
// $FAKE_LOG.
const fakePdftoppm = `#!/bin/sh
echo "pdftoppm $*" >> "$FAKE_LOG"
[ "$FAKE_FAIL" = pdftoppm ] && { echo "pdftoppm: broken page" >&2; exit 1; }
[ "$FAKE_SLEEP" = pdftoppm ] && exec sleep 30
for a; do prefix=$a; done
: > "$prefix-$2.png"
`

const fakeTesseract = `#!/bin/sh
echo "tesseract $* OMP_THREAD_LIMIT=$OMP_THREAD_LIMIT" >> "$FAKE_LOG"
[ -f "$1" ] || { echo "no image $1" >&2; exit 1; }
[ "$FAKE_FAIL" = tesseract ] && { echo "tesseract: missing language" >&2; exit 1; }
[ "$FAKE_SLEEP" = tesseract ] && exec sleep 30
printf '%s' "$FAKE_TEXT"
`

// fakeTools puts fake pdftoppm and tesseract first on PATH and returns the
// file their calls are logged to.
func fakeTools(t *testing.T) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("fake tools are shell scripts")
	}
	bin := t.TempDir()
	for name, script := range map[string]string{"pdftoppm": fakePdftoppm, "tesseract": fakeTesseract} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte(script), 0o700); err != nil { //nolint:gosec // executable test script
			t.Fatal(err)
		}
	}
	logFile := filepath.Join(t.TempDir(), "calls.log")
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("FAKE_LOG", logFile)
	t.Setenv("FAKE_FAIL", "")
	t.Setenv("FAKE_SLEEP", "")
	t.Setenv("FAKE_TEXT", "recognised\n  text   42\n")
	return logFile
}

func emptyDir(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("%s not cleaned up: %v", dir, entries)
	}
}

func TestOCRAvailable(t *testing.T) {
	var buf bytes.Buffer
	log := slog.New(slog.NewTextHandler(&buf, nil))

	if OCRAvailable(false, log) || buf.Len() != 0 {
		t.Fatalf("disabled: logged %q", buf.String())
	}

	t.Setenv("PATH", t.TempDir())
	if OCRAvailable(true, log) {
		t.Fatal("available without tools")
	}
	if strings.Count(buf.String(), "level=WARN") != 1 || !strings.Contains(buf.String(), "-ocr image") {
		t.Fatalf("warning = %q", buf.String())
	}

	fakeTools(t)
	buf.Reset()
	if !OCRAvailable(true, log) || buf.Len() != 0 {
		t.Fatalf("with tools: logged %q", buf.String())
	}
}

func TestNewOCR(t *testing.T) {
	logFile := fakeTools(t)
	tmp := filepath.Join(t.TempDir(), "tmp")
	ocr := NewOCR(tmp, "eng+deu")
	ctx := context.Background()

	text, err := ocr(ctx, "/data/library/doc.pdf", 7)
	if err != nil {
		t.Fatal(err)
	}
	if text != "recognised text 42" {
		t.Fatalf("text = %q", text)
	}
	emptyDir(t, tmp)
	calls, _ := os.ReadFile(logFile)
	lines := strings.Split(strings.TrimSpace(string(calls)), "\n")
	if len(lines) != 2 ||
		!strings.HasPrefix(lines[0], "pdftoppm -f 7 -l 7 -r 300 -gray -png /data/library/doc.pdf "+tmp) ||
		!strings.HasPrefix(lines[1], "tesseract "+tmp) ||
		!strings.HasSuffix(lines[1], "/p-7.png stdout -l eng+deu --psm 1 OMP_THREAD_LIMIT=1") {
		t.Fatalf("calls = %q", lines)
	}

	for _, tool := range []string{"pdftoppm", "tesseract"} {
		t.Run(tool+" fails", func(t *testing.T) {
			t.Setenv("FAKE_FAIL", tool)
			_, err := ocr(ctx, "/data/library/doc.pdf", 1)
			if err == nil || !strings.Contains(err.Error(), tool+":") {
				t.Fatalf("err = %v", err)
			}
			emptyDir(t, tmp)
		})
		t.Run(tool+" times out", func(t *testing.T) {
			t.Setenv("FAKE_SLEEP", tool)
			timeout, delay := ocrTimeout, ocrWaitDelay
			ocrTimeout, ocrWaitDelay = 200*time.Millisecond, 100*time.Millisecond
			t.Cleanup(func() { ocrTimeout, ocrWaitDelay = timeout, delay })
			start := time.Now()
			_, err := ocr(ctx, "/data/library/doc.pdf", 1)
			if !errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("err = %v", err)
			}
			if d := time.Since(start); d > 10*time.Second {
				t.Fatalf("took %v", d)
			}
			emptyDir(t, tmp)
		})
	}
}

// TestIndexerWithNewOCR runs the indexer with the real OCR function against
// the fake tools: the page without text becomes searchable, and a reindex
// recognises it again.
func TestIndexerWithNewOCR(t *testing.T) {
	fakeTools(t)
	s, _ := newService(t, 1<<20)
	ctx := context.Background()
	ix := s.Indexer
	ix.Extract = fakeExtract(manual, nil)
	ix.OCR = NewOCR(s.TmpDir, "eng")
	doc := storeDoc(t, s)
	ix.drain(ctx)

	got, _ := s.Get(ctx, doc.ID)
	if got.Status != StatusReady || got.PagesWithoutText != 0 {
		t.Fatalf("doc = %+v", got)
	}
	if src := sources(pagesOf(t, s, doc.ID)); !slices.Equal(src, []string{TextPDF, TextOCR, TextPDF}) {
		t.Fatalf("sources = %v", src)
	}
	hits, _, err := s.Search(ctx, Query{Terms: []string{"recognised"}})
	if err != nil || len(hits) != 1 || hits[0].Page != 2 {
		t.Fatalf("hits = %+v, %v", hits, err)
	}
	emptyDir(t, s.TmpDir)

	// A reindex extracts again and recognises the page anew.
	t.Setenv("FAKE_TEXT", "torque wrench")
	if _, err := s.Reindex(ctx, doc.ID); err != nil {
		t.Fatal(err)
	}
	ix.drain(ctx)
	page, _ := store.New(s.DB.Reader).GetLibraryPage(ctx, store.GetLibraryPageParams{DocumentID: doc.ID, Page: 2})
	if page.Text != "torque wrench" || page.TextSource != TextOCR {
		t.Fatalf("page 2 after reindex = %+v", page)
	}
	got, _ = s.Get(ctx, doc.ID)
	if got.Status != StatusReady || got.PagesWithoutText != 0 {
		t.Fatalf("after reindex = %+v", got)
	}
}
