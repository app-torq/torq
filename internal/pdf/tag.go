package pdf

import (
	"encoding/xml"
	"fmt"
	"strings"
)

// Elem is an element of a tagged document's structure tree (ISO 32000-1
// 14.7), such as a heading, paragraph, list or table cell. Its role is one
// of the standard structure types: Document, Sect, Div, H1, H2, H3, P, L,
// LI, Lbl, LBody, Table, TR, TH, TD, Figure, Span.
type Elem struct {
	doc    *Doc
	role   string
	parent *Elem
	kids   []kid
	page   *Page // the page of the first marked content, written as /Pg
	alt    string
	lang   string
	scope  string
	bbox   []float64 // figures: x1 y1 x2 y2 in PDF coordinates
	ref    int       // object number while writing
}

// kid is a child element or a marked-content sequence on a page.
type kid struct {
	elem *Elem
	page *Page
	mcid int
}

// Root returns the document's Document element. The first call makes the
// document tagged: Bytes then writes the structure tree, the mark info,
// the language and XMP metadata for PDF/UA.
func (d *Doc) Root() *Elem {
	if d.root == nil {
		d.root = &Elem{doc: d, role: "Document"}
	}
	return d.root
}

func (d *Doc) tagged() bool { return d.root != nil }

// Add appends a child element with the given role. On a nil Elem, as in
// an untagged document, it returns nil, and Page.Tag draws untagged.
func (e *Elem) Add(role string) *Elem {
	if e == nil {
		return nil
	}
	c := &Elem{doc: e.doc, role: role, parent: e}
	e.kids = append(e.kids, kid{elem: c})
	return c
}

// SetAlt sets the alternate description, which every Figure needs.
func (e *Elem) SetAlt(s string) {
	if e != nil {
		e.alt = s
	}
}

// SetLang sets the language of the element's content when it differs from
// the document's.
func (e *Elem) SetLang(s string) {
	if e != nil {
		e.lang = s
	}
}

// SetScope sets a TH cell's scope: "Row" or "Column".
func (e *Elem) SetScope(s string) {
	if e != nil {
		e.scope = s
	}
}

// Tag marks what draw puts on the page as content of e. Every call starts
// a new marked-content sequence; they cannot be nested. With a nil e,
// draw runs untagged.
func (p *Page) Tag(e *Elem, draw func()) {
	if e == nil {
		draw()
		return
	}
	p.begin()
	mcid := len(p.mcids)
	p.mcids = append(p.mcids, e)
	e.kids = append(e.kids, kid{page: p, mcid: mcid})
	if e.page == nil {
		e.page = p
	}
	fmt.Fprintf(&p.ops, "/%s << /MCID %d >> BDC\n", e.role, mcid)
	p.cur = e
	draw()
	p.cur = nil
	p.ops.WriteString("EMC\n")
	p.open = false
}

// Artifact marks what draw puts on the page as an artifact, which
// assistive technology skips: kind "Pagination" for page numbers and
// running footers, "Layout" for rules and decoration, "" for neither. In an
// untagged document draw runs unmarked.
func (p *Page) Artifact(kind string, draw func()) {
	if !p.doc.tagged() {
		draw()
		return
	}
	p.begin()
	if kind == "" {
		p.ops.WriteString("/Artifact BMC\n")
	} else {
		fmt.Fprintf(&p.ops, "/Artifact << /Type /%s >> BDC\n", kind)
	}
	draw()
	p.ops.WriteString("EMC\n")
	p.open = false
}

func (p *Page) begin() {
	if p.open {
		panic("pdf: nested marked content")
	}
	p.open = true
}

// figureBox widens the current Figure's bounding box by an image drawn at
// PDF coordinates (x1, y1)–(x2, y2).
func (p *Page) figureBox(x1, y1, x2, y2 float64) {
	e := p.cur
	if e == nil || e.role != "Figure" {
		return
	}
	if e.bbox == nil {
		e.bbox = []float64{x1, y1, x2, y2}
		return
	}
	e.bbox = []float64{min(e.bbox[0], x1), min(e.bbox[1], y1), max(e.bbox[2], x2), max(e.bbox[3], y2)}
}

// literal encodes an ASCII string such as a language tag as a PDF literal.
func literal(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `(`, `\(`, `)`, `\)`)
	return "(" + r.Replace(s) + ")"
}

// structure holds the object numbers of a tagged document's catalog
// entries.
type structure struct {
	root, parentTree, metadata int
}

// allocStructure reserves the structure objects of a tagged document.
func (d *Doc) allocStructure(w *writer) *structure {
	if !d.tagged() {
		return nil
	}
	s := &structure{root: w.alloc(), parentTree: w.alloc(), metadata: w.alloc()}
	var number func(e *Elem)
	number = func(e *Elem) {
		e.ref = w.alloc()
		for _, k := range e.kids {
			if k.elem != nil {
				number(k.elem)
			}
		}
	}
	number(d.root)
	return s
}

// writeStructure writes the structure tree, parent tree and XMP metadata;
// the pages must already have their object numbers.
func (d *Doc) writeStructure(w *writer, s *structure) {
	var write func(e *Elem, parent int)
	write = func(e *Elem, parent int) {
		var b strings.Builder
		fmt.Fprintf(&b, "<< /Type /StructElem /S /%s /P %d 0 R", e.role, parent)
		if e.page != nil {
			fmt.Fprintf(&b, " /Pg %d 0 R", e.page.ref)
		}
		b.WriteString(" /K [")
		for i, k := range e.kids {
			if i > 0 {
				b.WriteByte(' ')
			}
			switch {
			case k.elem != nil:
				fmt.Fprintf(&b, "%d 0 R", k.elem.ref)
			case k.page == e.page:
				fmt.Fprintf(&b, "%d", k.mcid)
			default:
				fmt.Fprintf(&b, "<< /Type /MCR /Pg %d 0 R /MCID %d >>", k.page.ref, k.mcid)
			}
		}
		b.WriteString("]")
		if e.alt != "" {
			b.WriteString(" /Alt " + textString(e.alt))
		}
		if e.lang != "" {
			b.WriteString(" /Lang " + literal(e.lang))
		}
		switch {
		case e.bbox != nil:
			fmt.Fprintf(&b, " /A << /O /Layout /BBox [%s %s %s %s] >>", fix(e.bbox[0]), fix(e.bbox[1]), fix(e.bbox[2]), fix(e.bbox[3]))
		case e.scope != "":
			fmt.Fprintf(&b, " /A << /O /Table /Scope /%s >>", e.scope)
		}
		b.WriteString(" >>")
		w.obj(e.ref, b.String())
		for _, k := range e.kids {
			if k.elem != nil {
				write(k.elem, e.ref)
			}
		}
	}
	write(d.root, s.root)
	w.obj(s.root, fmt.Sprintf("<< /Type /StructTreeRoot /K [%d 0 R] /ParentTree %d 0 R /ParentTreeNextKey %d >>",
		d.root.ref, s.parentTree, len(d.pages)))

	var nums strings.Builder
	for i, p := range d.pages {
		if i > 0 {
			nums.WriteByte(' ')
		}
		refs := make([]string, len(p.mcids))
		for k, e := range p.mcids {
			refs[k] = fmt.Sprintf("%d 0 R", e.ref)
		}
		fmt.Fprintf(&nums, "%d [%s]", i, strings.Join(refs, " "))
	}
	w.obj(s.parentTree, "<< /Nums ["+nums.String()+"] >>")
	w.stream(s.metadata, "/Type /Metadata /Subtype /XML", d.xmp())
}

// xmp is the document's XMP metadata; it repeats the Info dictionary, as
// PDF/UA requires, and claims PDF/UA-1.
func (d *Doc) xmp() []byte {
	var title strings.Builder
	_ = xml.EscapeText(&title, []byte(d.info.Title))
	return []byte(`<?xpacket begin="` + "\uFEFF" + `" id="W5M0MpCehiHzreSzNTczkc9d"?>
<x:xmpmeta xmlns:x="adobe:ns:meta/">
<rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#">
<rdf:Description rdf:about=""
 xmlns:dc="http://purl.org/dc/elements/1.1/"
 xmlns:xmp="http://ns.adobe.com/xap/1.0/"
 xmlns:pdf="http://ns.adobe.com/pdf/1.3/"
 xmlns:pdfuaid="http://www.aiim.org/pdfua/ns/id/">
<dc:format>application/pdf</dc:format>
<dc:title><rdf:Alt><rdf:li xml:lang="x-default">` + title.String() + `</rdf:li></rdf:Alt></dc:title>
<xmp:CreateDate>` + d.info.Created.UTC().Format("2006-01-02T15:04:05Z") + `</xmp:CreateDate>
<pdf:Producer>torq</pdf:Producer>
<pdfuaid:part>1</pdfuaid:part>
</rdf:Description>
</rdf:RDF>
</x:xmpmeta>
<?xpacket end="w"?>`)
}
