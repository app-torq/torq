package library

import (
	"bytes"
	"context"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"
)

// TestMain lets the test binary act as the extraction child process, the way
// the torq binary does with `torq library-extract <file>`.
func TestMain(m *testing.M) {
	if os.Getenv("TORQ_TEST_EXTRACT_CHILD") == "1" && len(os.Args) == 3 && os.Args[1] == ExtractCommand {
		if RunExtract(os.Args[2], os.Stdout) != nil {
			os.Exit(1)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func TestNormalize(t *testing.T) {
	if got := Normalize("  caliper\x00 bolt\r\n\t120 Nm \x07"); got != "caliper bolt 120 Nm" {
		t.Fatalf("Normalize = %q", got)
	}
	long := strings.Repeat("ä", maxPageText) // two bytes each
	got := Normalize(long)
	if len(got) > maxPageText || !utf8.ValidString(got) {
		t.Fatalf("capped text: %d bytes, valid %v", len(got), utf8.ValidString(got))
	}
}

func TestHasText(t *testing.T) {
	for s, want := range map[string]bool{"": false, "a b": false, "- 1 2 -": false, "Nm1": true, "1 2 3": true, "äöü": true} {
		if HasText(s) != want {
			t.Errorf("HasText(%q) = %v", s, !want)
		}
	}
}

func TestRunExtract(t *testing.T) {
	var out bytes.Buffer
	if err := RunExtract(writePDF(t, makePDF(manual, false)), &out); err != nil {
		t.Fatal(err)
	}
	pages, err := parseExtract(&out)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(pages, manual) {
		t.Fatalf("pages = %q", pages)
	}
}

func TestRunExtractFailures(t *testing.T) {
	for name, content := range map[string][]byte{
		FailureEncrypted:  makePDF(manual, true),
		FailureUnreadable: []byte("%PDF-1.4\nnot really a pdf\n"),
	} {
		var out bytes.Buffer
		err := RunExtract(writePDF(t, content), &out)
		var fe *FailureError
		if !errors.As(err, &fe) || fe.Code != name {
			t.Errorf("%s: err = %v", name, err)
		}
		if _, err := parseExtract(&out); !errors.As(err, &fe) || fe.Code != name {
			t.Errorf("%s: parse err = %v, output %q", name, err, out.String())
		}
	}
}

func TestParseExtract(t *testing.T) {
	for name, in := range map[string]string{
		"incomplete":   `{"page":1,"text":"a"}` + "\n",
		"wrong count":  `{"page":1,"text":"a"}` + "\n" + `{"pages":2}` + "\n",
		"out of order": `{"page":2,"text":"a"}` + "\n",
		"not json":     "panic: boom\n",
	} {
		if _, err := parseExtract(strings.NewReader(in)); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	pages, err := parseExtract(strings.NewReader(`{"pages":0}` + "\n"))
	if err != nil || len(pages) != 0 {
		t.Fatalf("empty document: %v, %v", pages, err)
	}
}

func TestExtractPagesChildProcess(t *testing.T) {
	t.Setenv("TORQ_TEST_EXTRACT_CHILD", "1")
	pages, err := ExtractPages(context.Background(), writePDF(t, makePDF(manual, false)))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(pages, manual) {
		t.Fatalf("pages = %q", pages)
	}
	_, err = ExtractPages(context.Background(), writePDF(t, makePDF(manual, true)))
	var fe *FailureError
	if !errors.As(err, &fe) || fe.Code != FailureEncrypted {
		t.Fatalf("encrypted: err = %v", err)
	}
}

func TestRunExtractOtherHeaders(t *testing.T) {
	for _, header := range []string{"%PDF-2.0\n", "%PDF-1.4 "} {
		content := makePDF(manual, false)
		copy(content, header)
		var out bytes.Buffer
		if err := RunExtract(writePDF(t, content), &out); err != nil {
			t.Fatalf("%q: %v", header, err)
		}
		pages, err := parseExtract(&out)
		if err != nil || !slices.Equal(pages, manual) {
			t.Fatalf("%q: pages = %q, %v", header, pages, err)
		}
	}
}

func TestHeaderFix(t *testing.T) {
	h := newHeaderFix(strings.NewReader("%PDF-2.0 rest"))
	p := make([]byte, 6)
	if n, _ := h.ReadAt(p, 5); string(p[:n]) != "1.7\nre" {
		t.Fatalf("overlay = %q", p[:n])
	}
	other := newHeaderFix(strings.NewReader("%XYZ-2.0 rest"))
	if n, _ := other.ReadAt(p, 0); string(p[:n]) != "%XYZ-2" {
		t.Fatalf("non-PDF changed: %q", p[:n])
	}
}
