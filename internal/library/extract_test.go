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

	"github.com/ledongthuc/pdf"

	"github.com/app-torq/torq/internal/testutil"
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

// glyphs splits words into pdf.Text glyphs of width w per letter, starting at
// x on baseline y; words are 4 points apart (a third of the font size).
func glyphs(x, y, size, w float64, words ...string) []pdf.Text {
	var out []pdf.Text
	for i, word := range words {
		if i > 0 {
			x += size / 3
		}
		for _, r := range word {
			out = append(out, pdf.Text{FontSize: size, X: x, Y: y, W: w, S: string(r)})
			x += w
		}
	}
	return out
}

func TestJoinGlyphs(t *testing.T) {
	line := func(parts ...[]pdf.Text) []pdf.Text { return slices.Concat(parts...) }
	newline := []pdf.Text{{FontSize: 12, X: 300, Y: 700, S: "\n"}}
	rotated := func(x, y float64, s string) []pdf.Text {
		var out []pdf.Text
		for _, r := range s {
			out = append(out, pdf.Text{X: x, Y: y, S: string(r)})
			y -= 6
		}
		return out
	}
	kerned := []pdf.Text{
		{FontSize: 12, X: 72, Y: 700, W: 7, S: "T"},
		{FontSize: 12, X: 78, Y: 700, W: 6, S: "o"}, // kerned under the T
		{FontSize: 12, X: 84.5, Y: 700, W: 6, S: "p"},
	}
	for name, tc := range map[string]struct {
		in   []pdf.Text
		want string
	}{
		"words without spaces": {glyphs(72, 700, 12, 6, "Front", "brake", "caliper"), "Front brake caliper"},
		"lines":                {line(glyphs(72, 700, 12, 6, "Front", "brake"), glyphs(72, 686, 12, 6, "caliper")), "Front brake\ncaliper"},
		"TJ pseudo-glyph":      {line(glyphs(72, 700, 12, 6, "brake"), newline, glyphs(102, 700, 12, 6, "caliper")), "brakecaliper"},
		"kerning":              {kerned, "Top"},
		"space glyphs":         {glyphs(72, 700, 12, 6, "a b"), "a b"},
		"back to the left":     {line(glyphs(300, 700, 12, 6, "right"), glyphs(72, 700, 12, 6, "left")), "right left"},
		"superscript":          {line(glyphs(72, 700, 12, 6, "Nm"), []pdf.Text{{FontSize: 8, X: 84, Y: 704, W: 4, S: "2"}}), "Nm2"},
		"no widths": {[]pdf.Text{
			{FontSize: 12, X: 72, Y: 700, S: "b"}, {FontSize: 12, X: 72, Y: 700, S: "o"}, {FontSize: 12, X: 72, Y: 700, S: "l"},
			{FontSize: 12, X: 72, Y: 700, S: "t"}, {FontSize: 12, X: 112, Y: 700, S: "M"}, {FontSize: 12, X: 112, Y: 700, S: "8"},
		}, "bolt M8"},
		"rotated": {line(rotated(20, 600, "Author"), rotated(20, 500, "Manuscript")), "Author Manuscript"},
		"empty":   {nil, ""},
	} {
		if got := joinGlyphs(tc.in); got != tc.want {
			t.Errorf("%s: joinGlyphs = %q, want %q", name, got, tc.want)
		}
	}
}

func TestRunExtractPositionedWords(t *testing.T) {
	// Each word is placed on its own, without space characters, as LaTeX
	// and journal layouts do; the second line starts with a vertical move.
	stream := "BT /F1 12 Tf 72 700 Td (Front) Tj 40 0 Td (brake) Tj 40 0 Td (caliper) Tj " +
		"-80 -14 Td [(bo) 20 (lt)] TJ 30 0 Td (M8) Tj ET"
	var out bytes.Buffer
	if err := RunExtract(writePDF(t, testutil.MakePDFContent([]string{stream})), &out); err != nil {
		t.Fatal(err)
	}
	pages, err := parseExtract(&out)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"Front brake caliper bolt M8"}; !slices.Equal(pages, want) {
		t.Fatalf("pages = %q, want %q", pages, want)
	}
}

func TestNormalizeLigatures(t *testing.T) {
	if got := Normalize("neuroﬁlament ﬂuid ﬀ ﬃ ﬄ\nline"); got != "neurofilament fluid ff ffi ffl line" {
		t.Fatalf("Normalize = %q", got)
	}
}

func TestNormalizeAccents(t *testing.T) {
	for in, want := range map[string]string{
		"O¨zgu¨r":            "Özgür",
		"Andeˇlova´":         "Andělová",
		"tre`s":              "très",
		"c¸a ca ˜ o":         "ça cã o",
		"Erdo˝s Ma¯ori":      "Erdős Māori",
		"run `make` or `go`": "run `make` or `go`",
		// Accents after a digit or punctuation stay unattached (NFKC
		// still turns them into a space and the combining mark).
		"5 ´ x, ¨": "5 \u0301 x, \u0308",
	} {
		if got := Normalize(in); got != want {
			t.Errorf("Normalize(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestJoinGlyphsAccent(t *testing.T) {
	// LaTeX draws ¨ as its own glyph over the letter before it.
	in := []pdf.Text{
		{FontSize: 12, X: 172.23, Y: 530.59, W: 10.46, S: "O"},
		{FontSize: 12, X: 175.46, Y: 533.59, W: 3.98, S: "¨"},
		{FontSize: 12, X: 182.67, Y: 530.59, W: 6.22, S: "z"},
	}
	if got := Normalize(joinGlyphs(in)); got != "Öz" {
		t.Fatalf("got %q", got)
	}
}
