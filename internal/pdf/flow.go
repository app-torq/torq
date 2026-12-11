package pdf

import (
	"strings"
	"unicode/utf8"
)

// Run is a piece of text in one style.
type Run struct {
	Text  string
	Style Style
}

// Leading is the line height as a multiple of the font size.
const Leading = 1.35

// Flow lays out text top to bottom over as many pages as needed. Once the
// document is tagged (Doc.Root), the flow also builds the structure tree:
// each method adds its elements under Parent and tags what it draws.
type Flow struct {
	doc                      *Doc
	page                     *Page
	pages                    []*Page
	left, right, top, bottom float64
	y                        float64
	parent                   *Elem
}

// NewFlow starts a flow on a new page with the given margin on every side
// and footer space reserved above the bottom margin.
func NewFlow(doc *Doc, margin, footer float64) *Flow {
	f := &Flow{doc: doc, left: margin, right: PageWidth - margin, top: margin, bottom: PageHeight - margin - footer}
	f.newPage()
	return f
}

func (f *Flow) newPage() {
	f.page = f.doc.AddPage()
	f.pages = append(f.pages, f.page)
	f.y = f.top
}

// Parent is the element new content goes under: the one set with
// SetParent, else the document's root. It is nil in an untagged document.
func (f *Flow) Parent() *Elem {
	if !f.doc.tagged() {
		return nil
	}
	if f.parent == nil {
		return f.doc.Root()
	}
	return f.parent
}

// SetParent makes new content go under e; nil means the document's root.
func (f *Flow) SetParent(e *Elem) { f.parent = e }

// Page is the current page.
func (f *Flow) Page() *Page { return f.page }

// Left and Right are the content edges; Width the space between them.
func (f *Flow) Left() float64  { return f.left }
func (f *Flow) Right() float64 { return f.right }
func (f *Flow) Width() float64 { return f.right - f.left }

// Y is the top of the next line.
func (f *Flow) Y() float64 { return f.y }

// SetY moves the cursor, e.g. below a header drawn by hand.
func (f *Flow) SetY(y float64) { f.y = y }

// Space adds vertical space, except at the top of a page.
func (f *Flow) Space(h float64) {
	if f.y > f.top {
		f.y += h
	}
}

// Need starts a new page unless h more points fit on this one.
func (f *Flow) Need(h float64) {
	if f.y+h > f.bottom && f.y > f.top {
		f.newPage()
	}
}

// LineHeight is the height of one line of text in st.
func LineHeight(st Style) float64 { return st.Size * Leading }

func baseline(y float64, st Style) float64 {
	return y + (LineHeight(st)-st.Size)/2 + st.Size*0.8
}

// Lines wraps runs to width: at spaces, after hyphens and slashes, and inside
// words that are wider than a whole line. A newline always breaks.
func Lines(runs []Run, width float64) [][]Run {
	var lines [][]Run
	var line []Run
	var w float64
	flush := func() {
		// Spaces at the end of a line take no room on paper.
		if n := len(line); n > 0 {
			line[n-1].Text = strings.TrimRight(line[n-1].Text, " ")
		}
		lines = append(lines, merge(line))
		line, w = nil, 0
	}
	for _, r := range runs {
		for i, para := range strings.Split(r.Text, "\n") {
			if i > 0 {
				flush()
			}
			for _, tok := range tokens(para) {
				tw := Width(strings.TrimRight(tok, " "), r.Style)
				if w > 0 && w+tw > width {
					flush()
					tok = strings.TrimLeft(tok, " ")
					tw = Width(strings.TrimRight(tok, " "), r.Style)
				}
				for tw > width && utf8.RuneCountInString(tok) > 1 {
					// A word wider than the line: break it where it overflows.
					cut := fitRunes(tok, r.Style, width-w)
					if cut == 0 {
						if w > 0 {
							flush()
							continue
						}
						cut = 1
					}
					line = append(line, Run{tok[:cut], r.Style})
					flush()
					tok = tok[cut:]
					tw = Width(strings.TrimRight(tok, " "), r.Style)
				}
				line = append(line, Run{tok, r.Style})
				w += Width(tok, r.Style)
			}
		}
	}
	if len(line) > 0 || len(lines) == 0 {
		flush()
	}
	return lines
}

// tokens splits text after spaces, hyphens and slashes, keeping them; a run
// of spaces stays with the word before it.
func tokens(s string) []string {
	var out []string
	start := 0
	for i := 0; i < len(s); {
		r, n := utf8.DecodeRuneInString(s[i:])
		i += n
		if r == ' ' || r == '-' || r == '/' {
			for i < len(s) && s[i] == ' ' {
				i++
			}
			out = append(out, s[start:i])
			start = i
		}
	}
	if start < len(s) {
		out = append(out, s[start:])
	}
	return out
}

// fitRunes returns the byte length of the longest prefix of s that fits in
// width.
func fitRunes(s string, st Style, width float64) int {
	var w float64
	for i, r := range s {
		w += Width(string(r), st)
		if w > width {
			return i
		}
	}
	return len(s)
}

func merge(line []Run) []Run {
	var out []Run
	for _, r := range line {
		if r.Text == "" {
			continue
		}
		if n := len(out); n > 0 && out[n-1].Style == r.Style {
			out[n-1].Text += r.Text
			continue
		}
		out = append(out, r)
	}
	return out
}

func lineStyle(line []Run, fallback Style) Style {
	st := fallback
	for _, r := range line {
		if r.Style.Size > st.Size {
			st = r.Style
		}
	}
	return st
}

// drawLine draws one wrapped line at x on the current line.
func (f *Flow) drawLine(line []Run, x float64, st Style) {
	b := baseline(f.y, st)
	for _, r := range line {
		f.page.Text(x, b, r.Style, r.Text)
		x += Width(r.Text, r.Style)
	}
}

// Paragraph writes runs wrapped between left+indent and the right edge, as
// a P element.
func (f *Flow) Paragraph(runs []Run, indent float64) {
	if len(runs) == 0 {
		return
	}
	f.paragraph(f.Parent().Add("P"), runs, indent)
}

// paragraph writes runs as content of e, one marked-content sequence per
// line.
func (f *Flow) paragraph(e *Elem, runs []Run, indent float64) {
	for _, line := range Lines(runs, f.Width()-indent) {
		st := lineStyle(line, runs[0].Style)
		f.Need(LineHeight(st))
		f.page.Tag(e, func() { f.drawLine(line, f.left+indent, st) })
		f.y += LineHeight(st)
	}
}

// List writes the bullets items writes as one L element.
func (f *Flow) List(items func()) {
	parent := f.parent
	f.parent = f.Parent().Add("L")
	items()
	f.parent = parent
}

// Bullet writes a paragraph with a bullet in front, indented by indent, as
// an LI element with the bullet as Lbl and the paragraph in LBody. Outside
// List it is a list of its own.
func (f *Flow) Bullet(runs []Run, indent float64) {
	if len(runs) == 0 {
		return
	}
	list := f.Parent()
	if list != nil && list.role != "L" {
		list = list.Add("L")
	}
	li := list.Add("LI")
	st := runs[0].Style
	f.Need(LineHeight(st))
	f.page.Tag(li.Add("Lbl"), func() { f.page.Text(f.left+indent-st.Size*0.8, baseline(f.y, st), st, "•") })
	f.paragraph(li.Add("LBody").Add("P"), runs, indent)
}

// Row writes runs on the left and right on the same first line; the left
// text wraps before the right text. Both are one element with the given
// role, the right text read after the left.
func (f *Flow) Row(left []Run, right Run, role string) {
	rw := 0.0
	if right.Text != "" {
		rw = Width(right.Text, right.Style) + right.Style.Size
	}
	e := f.Parent().Add(role)
	var first *Page
	var firstBaseline float64
	for i, line := range Lines(left, f.Width()-rw) {
		st := lineStyle(line, left[0].Style)
		f.Need(LineHeight(st))
		if i == 0 {
			first, firstBaseline = f.page, baseline(f.y, st)
		}
		f.page.Tag(e, func() { f.drawLine(line, f.left, st) })
		f.y += LineHeight(st)
	}
	if right.Text != "" {
		first.Tag(e, func() {
			first.Text(f.right-Width(right.Text, right.Style), firstBaseline, right.Style, right.Text)
		})
	}
}

// Heading writes a title as an element with the given role (H1, H2, …) and
// keeps it with keep points of what follows.
func (f *Flow) Heading(text string, st Style, keep float64, role string) {
	f.Need(LineHeight(st) + keep)
	f.paragraph(f.Parent().Add(role), []Run{{text, st}}, 0)
}

// Rule draws a thin line across the content width and moves down by gap.
// It is a layout artifact.
func (f *Flow) Rule(c Color, gap float64) {
	f.Need(gap)
	f.page.Artifact("Layout", func() { f.page.Line(f.left, f.y+gap/2, f.right, f.y+gap/2, 0.5, c) })
	f.y += gap
}

// Grid writes label/value pairs in cols columns, each label small above its
// value, row by row. It is a Table whose rows hold a TH (scope Row) for
// each label followed by a TD for its value.
func (f *Flow) Grid(rows [][2]string, cols int, label, value Style) {
	if len(rows) == 0 {
		return
	}
	colW := f.Width() / float64(cols)
	table := f.Parent().Add("Table")
	for start := 0; start < len(rows); start += cols {
		end := min(start+cols, len(rows))
		// Wrap every cell first to know the row height.
		cells := make([][2][][]Run, end-start)
		height := 0.0
		for i, r := range rows[start:end] {
			cells[i][0] = Lines([]Run{{r[0], label}}, colW-6)
			cells[i][1] = Lines([]Run{{r[1], value}}, colW-6)
			h := float64(len(cells[i][0]))*LineHeight(label) + float64(len(cells[i][1]))*LineHeight(value)
			height = max(height, h)
		}
		f.Need(height)
		top := f.y
		tr := table.Add("TR")
		for i, c := range cells {
			th, td := tr.Add("TH"), tr.Add("TD")
			th.SetScope("Row")
			f.y = top
			x := f.left + float64(i)*colW
			for _, line := range c[0] {
				f.page.Tag(th, func() { f.drawLine(line, x, label) })
				f.y += LineHeight(label)
			}
			for _, line := range c[1] {
				f.page.Tag(td, func() { f.drawLine(line, x, value) })
				f.y += LineHeight(value)
			}
		}
		// Every row of a table has the same number of cells.
		for range cols - len(cells) {
			tr.Add("TD")
			tr.Add("TD")
		}
		f.y = top + height + 3
	}
}

// Finish calls footer for every page once the page count is known. In a
// tagged document footer draws inside Page.Artifact("Pagination", …).
func (f *Flow) Finish(footer func(p *Page, page, total int)) {
	for i, p := range f.pages {
		footer(p, i+1, len(f.pages))
	}
}

// Bottom is the lowest y content may use; the footer goes below it.
func (f *Flow) Bottom() float64 { return f.bottom }
