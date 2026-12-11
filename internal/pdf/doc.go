// Package pdf writes the few PDF documents torq creates itself (the vehicle
// history, #62): A4 pages with text in the embedded Noto Sans fonts, lines,
// filled rectangles and images. It is deliberately small (research D1):
// no forms, no encryption, no reading of existing PDFs.
//
// Coordinates are in points (1/72 inch) from the top-left corner of the
// page; the writer converts them to PDF's bottom-left origin.
package pdf

import (
	"bytes"
	"compress/zlib"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"
)

// A4 page size in points.
const (
	PageWidth  = 595.28
	PageHeight = 841.89
)

// MM converts millimetres to points.
func MM(mm float64) float64 { return mm * 72 / 25.4 }

// Color is an RGB colour with components from 0 to 1.
type Color struct{ R, G, B float64 }

// Common colours.
var (
	Black = Color{}
	Gray  = Color{0.38, 0.38, 0.40}
	Light = Color{0.78, 0.78, 0.80}
)

// Info is the document information shown by PDF viewers.
type Info struct {
	Title   string
	Created time.Time
	// Lang is the document language ("en", "de"), written for tagged
	// documents.
	Lang string
}

// Doc is a PDF document under construction.
type Doc struct {
	info   Info
	pages  []*Page
	used   [2]map[uint16]rune // glyphs used per font style, with a rune for ToUnicode
	images []*Image
	root   *Elem // structure tree; nil for an untagged document
}

// New starts an empty document.
func New(info Info) *Doc {
	return &Doc{info: info, used: [2]map[uint16]rune{{}, {}}}
}

// AddPage appends an A4 page.
func (d *Doc) AddPage() *Page {
	p := &Page{doc: d}
	d.pages = append(d.pages, p)
	return p
}

// Pages returns the number of pages.
func (d *Doc) Pages() int { return len(d.pages) }

// Page is one page's content stream.
type Page struct {
	doc   *Doc
	ops   bytes.Buffer
	mcids []*Elem // owner of each marked-content ID, by ID
	cur   *Elem   // element being tagged by Tag
	open  bool    // inside Tag or Artifact
	ref   int     // object number while writing
}

func num(f float64) string {
	return strconv.FormatFloat(f, 'f', -1, 64)
}

func fix(f float64) string {
	return strconv.FormatFloat(f, 'f', 2, 64)
}

func (p *Page) color(c Color, op string) {
	fmt.Fprintf(&p.ops, "%s %s %s %s\n", num(c.R), num(c.G), num(c.B), op)
}

// Text draws s with its baseline at (x, y).
func (p *Page) Text(x, y float64, st Style, s string) {
	if s == "" {
		return
	}
	f := face(st.Bold)
	used := p.doc.used[styleIndex(st.Bold)]
	var hexs strings.Builder
	for _, r := range s {
		g := f.glyph(r)
		if _, ok := used[g]; !ok {
			if g == 0 {
				r = '\uFFFD'
			}
			used[g] = r
		}
		fmt.Fprintf(&hexs, "%04X", g)
	}
	p.color(st.Color, "rg")
	fmt.Fprintf(&p.ops, "BT /F%d %s Tf 1 0 0 1 %s %s Tm <%s> Tj ET\n",
		styleIndex(st.Bold)+1, num(st.Size), fix(x), fix(PageHeight-y), hexs.String())
}

// Line draws a straight line.
func (p *Page) Line(x1, y1, x2, y2, width float64, c Color) {
	p.color(c, "RG")
	fmt.Fprintf(&p.ops, "%s w %s %s m %s %s l S\n", num(width), fix(x1), fix(PageHeight-y1), fix(x2), fix(PageHeight-y2))
}

// Rect fills a rectangle whose top-left corner is (x, y).
func (p *Page) Rect(x, y, w, h float64, c Color) {
	p.color(c, "rg")
	fmt.Fprintf(&p.ops, "%s %s %s %s re f\n", fix(x), fix(PageHeight-y-h), fix(w), fix(h))
}

// Image draws img into the box with top-left corner (x, y).
func (p *Page) Image(img *Image, x, y, w, h float64) {
	idx := -1
	for i, im := range p.doc.images {
		if im == img {
			idx = i
		}
	}
	if idx < 0 {
		p.doc.images = append(p.doc.images, img)
		idx = len(p.doc.images) - 1
	}
	fmt.Fprintf(&p.ops, "q %s 0 0 %s %s %s cm /Im%d Do Q\n", fix(w), fix(h), fix(x), fix(PageHeight-y-h), idx+1)
	p.figureBox(x, PageHeight-y-h, x+w, PageHeight-y)
}

// writer assembles numbered objects and the cross-reference table.
type writer struct {
	buf     bytes.Buffer
	offsets []int // by object number; 0 = not yet written
}

func (w *writer) alloc() int {
	w.offsets = append(w.offsets, 0)
	return len(w.offsets)
}

func (w *writer) obj(n int, body string) {
	w.offsets[n-1] = w.buf.Len()
	fmt.Fprintf(&w.buf, "%d 0 obj\n%s\nendobj\n", n, body)
}

// stream writes a stream object; dict holds the entries besides /Length.
func (w *writer) stream(n int, dict string, data []byte) {
	w.offsets[n-1] = w.buf.Len()
	fmt.Fprintf(&w.buf, "%d 0 obj\n<< %s /Length %d >>\nstream\n", n, dict, len(data))
	w.buf.Write(data)
	w.buf.WriteString("\nendstream\nendobj\n")
}

func deflate(b []byte) []byte {
	var out bytes.Buffer
	zw, _ := zlib.NewWriterLevel(&out, zlib.BestCompression)
	_, _ = zw.Write(b)
	_ = zw.Close()
	return out.Bytes()
}

// textString encodes s as a PDF text string (UTF-16BE with BOM, hex).
func textString(s string) string {
	var b strings.Builder
	b.WriteString("<FEFF")
	for _, u := range utf16.Encode([]rune(s)) {
		fmt.Fprintf(&b, "%04X", u)
	}
	b.WriteString(">")
	return b.String()
}

func pdfDate(t time.Time) string {
	return "(D:" + t.UTC().Format("20060102150405") + "Z)"
}

// Bytes renders the document.
func (d *Doc) Bytes() ([]byte, error) {
	if len(d.pages) == 0 {
		d.AddPage()
	}
	w := &writer{}
	w.buf.WriteString("%PDF-1.7\n%\xE2\xE3\xCF\xD3\n")
	catalog, pages, info := w.alloc(), w.alloc(), w.alloc()
	st := d.allocStructure(w)

	var resources strings.Builder
	resources.WriteString("<< /Font <<")
	for i := range d.used {
		if len(d.used[i]) == 0 {
			continue
		}
		ref, err := d.writeFont(w, i)
		if err != nil {
			return nil, err
		}
		fmt.Fprintf(&resources, " /F%d %d 0 R", i+1, ref)
	}
	resources.WriteString(" >>")
	if len(d.images) > 0 {
		resources.WriteString(" /XObject <<")
		for i, img := range d.images {
			fmt.Fprintf(&resources, " /Im%d %d 0 R", i+1, img.write(w))
		}
		resources.WriteString(" >>")
	}
	resources.WriteString(" >>")

	kids := make([]string, 0, len(d.pages))
	for i, p := range d.pages {
		content, page := w.alloc(), w.alloc()
		p.ref = page
		w.stream(content, "/Filter /FlateDecode", deflate(p.ops.Bytes()))
		tags := ""
		if st != nil {
			tags = fmt.Sprintf(" /StructParents %d /Tabs /S", i)
		}
		w.obj(page, fmt.Sprintf("<< /Type /Page /Parent %d 0 R /MediaBox [0 0 %s %s] /Resources %s /Contents %d 0 R%s >>",
			pages, num(PageWidth), num(PageHeight), resources.String(), content, tags))
		kids = append(kids, fmt.Sprintf("%d 0 R", page))
	}
	w.obj(pages, fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d >>", strings.Join(kids, " "), len(kids)))
	if st == nil {
		w.obj(catalog, fmt.Sprintf("<< /Type /Catalog /Pages %d 0 R >>", pages))
	} else {
		d.writeStructure(w, st)
		lang := ""
		if d.info.Lang != "" {
			lang = " /Lang " + literal(d.info.Lang)
		}
		w.obj(catalog, fmt.Sprintf("<< /Type /Catalog /Pages %d 0 R /MarkInfo << /Marked true >> /StructTreeRoot %d 0 R%s /ViewerPreferences << /DisplayDocTitle true >> /Metadata %d 0 R >>",
			pages, st.root, lang, st.metadata))
	}
	w.obj(info, fmt.Sprintf("<< /Title %s /Producer (torq) /CreationDate %s >>", textString(d.info.Title), pdfDate(d.info.Created)))

	xref := w.buf.Len()
	fmt.Fprintf(&w.buf, "xref\n0 %d\n0000000000 65535 f \n", len(w.offsets)+1)
	for _, off := range w.offsets {
		fmt.Fprintf(&w.buf, "%010d 00000 n \n", off)
	}
	sum := sha256.Sum256(w.buf.Bytes())
	id := hex.EncodeToString(sum[:16])
	fmt.Fprintf(&w.buf, "trailer\n<< /Size %d /Root %d 0 R /Info %d 0 R /ID [<%s> <%s>] >>\nstartxref\n%d\n%%%%EOF\n",
		len(w.offsets)+1, catalog, info, id, id, xref)
	return w.buf.Bytes(), nil
}
