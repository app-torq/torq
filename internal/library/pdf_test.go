package library

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/app-torq/torq/internal/testutil"
)

// makePDF builds a minimal test PDF (testutil.MakePDF).
var makePDF = testutil.MakePDF

// manual is the three-page test document: text, no text, text.
var manual = []string{"caliper bolt 120 Nm", "", "brake fluid DOT 4"}

func writePDF(t *testing.T, content []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "doc.pdf")
	if err := os.WriteFile(path, content, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}
