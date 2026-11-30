package pdf

import (
	"bytes"
	"compress/zlib"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

var created = time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)

var body = Style{Size: 10}

// Check verifies the structure a viewer relies on: header, every xref offset
// pointing at its object, trailer and page count. Other packages' tests use
// it through CheckStructure.
func check(t *testing.T, b []byte, pages int) {
	t.Helper()
	if err := CheckStructure(b, pages); err != nil {
		t.Fatal(err)
	}
}

func TestStructure(t *testing.T) {
	d := New(Info{Title: "BMW 320d – Öl", Created: created})
	p := d.AddPage()
	p.Text(50, 50, body, "Hello")
	p.Line(50, 60, 200, 60, 0.5, Gray)
	p.Rect(50, 70, 100, 10, Light)
	d.AddPage().Text(50, 50, Style{Size: 12, Bold: true}, "Bold")
	b, err := d.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	check(t, b, 2)
	if !bytes.Contains(b, []byte("/CreationDate (D:20261130120000Z)")) {
		t.Error("creation date missing")
	}
}

func TestDeterministic(t *testing.T) {
	render := func() []byte {
		d := New(Info{Title: "x", Created: created})
		d.AddPage().Text(10, 10, body, "same")
		b, err := d.Bytes()
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	if !bytes.Equal(render(), render()) {
		t.Error("output not deterministic")
	}
}

func TestEmptyDocumentHasOnePage(t *testing.T) {
	b, err := New(Info{Created: created}).Bytes()
	if err != nil {
		t.Fatal(err)
	}
	check(t, b, 1)
}

func TestGlyphs(t *testing.T) {
	f := face(false)
	for _, r := range "AzäßŁőΚινητήραςДвигатель€–“”" {
		if f.glyph(r) == 0 {
			t.Errorf("%q has no glyph", r)
		}
	}
	if f.glyph('机') != 0 {
		t.Error("CJK should map to .notdef")
	}
	if Width("Hello", body) <= 0 || Width("Hello", Style{Size: 10, Bold: true}) <= Width("Hello", body) {
		t.Error("widths")
	}
}

// inflate returns the decompressed streams of a PDF.
func inflate(t *testing.T, b []byte) []string {
	t.Helper()
	var out []string
	for _, m := range regexp.MustCompile(`(?s)/FlateDecode[^>]*>>\nstream\n`).FindAllIndex(b, -1) {
		start := m[1]
		end := bytes.Index(b[start:], []byte("\nendstream"))
		r, err := zlib.NewReader(bytes.NewReader(b[start : start+end]))
		if err != nil {
			continue
		}
		data, _ := io.ReadAll(r)
		out = append(out, string(data))
	}
	return out
}

func TestToUnicodeAndNotdef(t *testing.T) {
	d := New(Info{Created: created})
	d.AddPage().Text(10, 10, body, "Ωμέγα Жук 机")
	b, err := d.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	check(t, b, 1)
	var cmap string
	for _, s := range inflate(t, b) {
		if strings.Contains(s, "beginbfchar") {
			cmap = s
		}
	}
	f := face(false)
	for _, r := range "ΩμέγαЖук" {
		want := strings.ToUpper(strconv.FormatInt(int64(f.glyph(r)), 16))
		want = strings.Repeat("0", 4-len(want)) + want
		u := strings.ToUpper(strconv.FormatInt(int64(r), 16))
		u = strings.Repeat("0", 4-len(u)) + u
		if !strings.Contains(cmap, "<"+want+"> <"+u+">") {
			t.Errorf("ToUnicode lacks %q", r)
		}
	}
	if !strings.Contains(cmap, "<0000> <FFFD>") {
		t.Error(".notdef not mapped to U+FFFD")
	}
}

func pngBytes(t *testing.T, w, h int, alpha uint8) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.Set(x, y, color.NRGBA{200, 30, 30, alpha})
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestImages(t *testing.T) {
	transparent, err := NewImage(pngBytes(t, 40, 20, 128))
	if err != nil {
		t.Fatal(err)
	}
	if transparent.alpha == nil {
		t.Error("transparent PNG without soft mask")
	}
	opaque, _ := NewImage(pngBytes(t, 40, 20, 255))
	if opaque.alpha != nil {
		t.Error("opaque PNG with soft mask")
	}
	big, err := NewImage(pngBytes(t, 3000, 600, 255))
	if err != nil {
		t.Fatal(err)
	}
	if big.Width != 600 || big.Height != 120 {
		t.Errorf("scaled to %d×%d", big.Width, big.Height)
	}
	var j bytes.Buffer
	_ = jpeg.Encode(&j, image.NewRGBA(image.Rect(0, 0, 50, 30)), nil)
	small, err := NewImage(j.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(small.data, j.Bytes()) {
		t.Error("small JPEG re-encoded")
	}
	if _, err := NewImage([]byte(`<svg xmlns="http://www.w3.org/2000/svg"/>`)); err != ErrUnsupportedImage {
		t.Errorf("svg: %v", err)
	}
	d := New(Info{Created: created})
	p := d.AddPage()
	p.Image(transparent, 10, 10, 40, 20)
	p.Image(transparent, 10, 40, 40, 20)
	p.Image(small, 10, 70, 50, 30)
	b, err := d.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	check(t, b, 1)
	if n := bytes.Count(b, []byte("/Subtype /Image")); n != 3 { // two images + one mask
		t.Errorf("%d image objects", n)
	}
}

func TestWrap(t *testing.T) {
	lines := Lines([]Run{{"Engine oil and filter changed, drain plug torqued", body}}, 100)
	if len(lines) < 3 {
		t.Fatalf("%d lines", len(lines))
	}
	var all []string
	for _, l := range lines {
		var s string
		for _, r := range l {
			s += r.Text
		}
		if Width(s, body) > 100 {
			t.Errorf("line %q too wide", s)
		}
		all = append(all, s)
	}
	if strings.Join(all, " ") != "Engine oil and filter changed, drain plug torqued" {
		t.Errorf("text changed: %q", all)
	}
	vin := strings.Repeat("WBA3D31070F", 6)
	var joined string
	for _, l := range Lines([]Run{{vin, body}}, 120) {
		for _, r := range l {
			joined += r.Text
			if Width(r.Text, body) > 120 {
				t.Error("long word not broken")
			}
		}
	}
	if joined != vin {
		t.Error("long word lost characters")
	}
	if n := len(Lines([]Run{{"a\nb\n\nc", body}}, 500)); n != 4 {
		t.Errorf("newlines: %d lines", n)
	}
	if n := len(Lines([]Run{{"Bosch/Mann-Filter", body}}, Width("Bosch/Mann-", body)+1)); n != 2 {
		t.Errorf("break after slash or hyphen: %d lines", n)
	}
}

func TestFlowPagesAndFooter(t *testing.T) {
	d := New(Info{Created: created})
	f := NewFlow(d, MM(15), 20)
	long := strings.Repeat("Notes that go on and on. ", 600)
	f.Heading("Service logbook", Style{Size: 13, Bold: true}, 2*LineHeight(body))
	f.Paragraph([]Run{{long, body}}, 0)
	// A heading near the bottom moves to the next page with its first lines.
	for f.Y()+LineHeight(body)*2 < f.Bottom() {
		f.Paragraph([]Run{{"x", body}}, 0)
	}
	before := d.Pages()
	f.Heading("Repairs", Style{Size: 13, Bold: true}, 2*LineHeight(body))
	if d.Pages() != before+1 {
		t.Error("heading left at the bottom of a page")
	}
	var footers []string
	f.Finish(func(p *Page, page, total int) {
		footers = append(footers, strconv.Itoa(page)+"/"+strconv.Itoa(total))
		p.Text(MM(15), PageHeight-MM(10), body, "x")
	})
	if len(footers) != d.Pages() || footers[len(footers)-1] != strconv.Itoa(d.Pages())+"/"+strconv.Itoa(d.Pages()) {
		t.Errorf("footers %v", footers)
	}
	b, err := d.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	check(t, b, d.Pages())
}

func TestExtractText(t *testing.T) {
	d := New(Info{Created: created})
	d.AddPage().Text(10, 10, body, "Ölwechsel – Łódź")
	d.AddPage().Text(10, 10, Style{Size: 9, Bold: true}, "Κινητήρας Двигатель")
	b, err := d.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	text, err := ExtractText(b)
	if err != nil {
		t.Fatal(err)
	}
	if text != "Ölwechsel – Łódź\nΚινητήρας Двигатель\n" {
		t.Errorf("text %q", text)
	}
}
