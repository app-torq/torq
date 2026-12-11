package pdf

import (
	"bytes"
	"cmp"
	"compress/zlib"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf16"
)

var (
	startxrefRe = regexp.MustCompile(`startxref\n(\d+)\n%%EOF\n$`)
	xrefHeadRe  = regexp.MustCompile(`^xref\n0 (\d+)\n`)
	countRe     = regexp.MustCompile(`/Type /Pages /Kids \[[^\]]*\] /Count (\d+)`)
	refRe       = regexp.MustCompile(`(\d+) 0 R`)
	streamRe    = regexp.MustCompile(`(?s)\nstream\n.*?\nendstream\n`)
)

// CheckStructure reports whether b is a well-formed PDF as this package
// writes it: header, a cross-reference table whose every offset points at
// its object, references only to existing objects, the trailer, and the
// expected number of pages. For a tagged PDF it also checks what PDF/UA
// asks of this package's output: mark info, language, metadata and title
// display in the catalog, structure parents and tab order on every page,
// balanced marked content with every drawing inside it, every marked-content
// ID owned by exactly one structure element, and alternate text on every
// figure. Tests use it in place of a PDF viewer.
func CheckStructure(b []byte, pages int) error {
	if !bytes.HasPrefix(b, []byte("%PDF-1.7\n")) {
		return fmt.Errorf("missing header")
	}
	m := startxrefRe.FindSubmatch(b)
	if m == nil {
		return fmt.Errorf("missing startxref or %%%%EOF")
	}
	xref, _ := strconv.Atoi(string(m[1]))
	if xref <= 0 || xref >= len(b) {
		return fmt.Errorf("startxref %d out of range", xref)
	}
	h := xrefHeadRe.FindSubmatch(b[xref:])
	if h == nil {
		return fmt.Errorf("no xref table at %d", xref)
	}
	n, _ := strconv.Atoi(string(h[1]))
	table := b[xref+len(h[0]):]
	for i := 1; i < n; i++ {
		entry := table[i*20 : i*20+20]
		off, err := strconv.Atoi(string(entry[:10]))
		if err != nil {
			return fmt.Errorf("xref entry %d: %q", i, entry)
		}
		if want := fmt.Sprintf("%d 0 obj\n", i); !bytes.HasPrefix(b[off:], []byte(want)) {
			return fmt.Errorf("object %d not at offset %d", i, off)
		}
	}
	// Stream data is binary; only the dictionaries can hold references.
	dicts := streamRe.ReplaceAll(b, nil)
	for _, r := range refRe.FindAllSubmatch(dicts, -1) {
		if k, _ := strconv.Atoi(string(r[1])); k < 1 || k >= n {
			return fmt.Errorf("reference to missing object %d", k)
		}
	}
	if !bytes.Contains(b[xref:], []byte("trailer\n<< /Size "+strconv.Itoa(n))) {
		return fmt.Errorf("trailer size")
	}
	c := countRe.FindSubmatch(b)
	if c == nil {
		return fmt.Errorf("no page tree")
	}
	if got, _ := strconv.Atoi(string(c[1])); got != pages {
		return fmt.Errorf("%d pages, want %d", got, pages)
	}
	return checkTagged(parse(b))
}

var (
	objRe      = regexp.MustCompile(`(?s)(\d+) 0 obj\n(.*?)\nendobj\n`)
	fontResRe  = regexp.MustCompile(`/F(\d) (\d+) 0 R`)
	toUniRe    = regexp.MustCompile(`/ToUnicode (\d+) 0 R`)
	bfcharRe   = regexp.MustCompile(`<([0-9A-F]{4})> <([0-9A-F]+)>`)
	textOpRe   = regexp.MustCompile(`/F(\d) [\d.]+ Tf [^<]*<([0-9A-F]*)> Tj`)
	contentsRe = regexp.MustCompile(`/Contents (\d+) 0 R`)
)

// file is a PDF as this package writes it, split into its objects.
type file struct {
	objs  map[string][]byte
	cmaps map[string]map[string]string // by font resource name
}

func parse(b []byte) *file {
	f := &file{objs: map[string][]byte{}, cmaps: map[string]map[string]string{}}
	for _, m := range objRe.FindAllSubmatch(b, -1) {
		f.objs[string(m[1])] = m[2]
	}
	return f
}

// stream returns the inflated data of stream object n.
func (f *file) stream(n string) ([]byte, error) {
	o := f.objs[n]
	i := bytes.Index(o, []byte(">>\nstream\n"))
	if i < 0 {
		return nil, fmt.Errorf("object %s is no stream", n)
	}
	data := o[i+len(">>\nstream\n"):]
	data = data[:bytes.LastIndex(data, []byte("\nendstream"))]
	zr, err := zlib.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	return io.ReadAll(zr)
}

// pages returns the page objects' numbers in page order.
func (f *file) pages() []string {
	var pages []string
	for n, o := range f.objs {
		if bytes.Contains(o, []byte("/Type /Page ")) {
			pages = append(pages, n)
		}
	}
	// Pages are written in order, so their object numbers ascend.
	slices.SortFunc(pages, func(a, b string) int {
		x, _ := strconv.Atoi(a)
		y, _ := strconv.Atoi(b)
		return cmp.Compare(x, y)
	})
	return pages
}

// loadFonts reads the ToUnicode maps of the fonts page pn uses.
func (f *file) loadFonts(pn string) error {
	for _, m := range fontResRe.FindAllSubmatch(f.objs[pn], -1) {
		name := string(m[1])
		if _, ok := f.cmaps[name]; ok {
			continue
		}
		u := toUniRe.FindSubmatch(f.objs[string(m[2])])
		if u == nil {
			return fmt.Errorf("font F%s without ToUnicode", name)
		}
		cm, err := f.stream(string(u[1]))
		if err != nil {
			return err
		}
		f.cmaps[name] = map[string]string{}
		for _, e := range bfcharRe.FindAllSubmatch(cm, -1) {
			f.cmaps[name][string(e[1])] = string(utf16.Decode(hexUnits(e[2])))
		}
	}
	return nil
}

func hexUnits(h []byte) []uint16 {
	var units []uint16
	for i := 0; i+4 <= len(h); i += 4 {
		v, _ := strconv.ParseUint(string(h[i:i+4]), 16, 16)
		units = append(units, uint16(v))
	}
	return units
}

// content returns the content stream of page pn, or nil if it has none.
func (f *file) content(pn string) ([]byte, error) {
	c := contentsRe.FindSubmatch(f.objs[pn])
	if c == nil {
		return nil, nil
	}
	return f.stream(string(c[1]))
}

// text decodes one text-showing operation.
func (f *file) text(op [][]byte) string {
	var out strings.Builder
	for i := 0; i+4 <= len(op[2]); i += 4 {
		out.WriteString(f.cmaps[string(op[1])][string(op[2][i:i+4])])
	}
	return out.String()
}

// ExtractText returns the text of every page, one line per text run, read
// back through the fonts' ToUnicode maps. Tests use it to check what a PDF
// says, since the content streams hold glyph numbers, not text.
func ExtractText(b []byte) (string, error) {
	f := parse(b)
	var out strings.Builder
	for _, pn := range f.pages() {
		if err := f.loadFonts(pn); err != nil {
			return "", err
		}
		content, err := f.content(pn)
		if err != nil {
			return "", err
		}
		for _, t := range textOpRe.FindAllSubmatch(content, -1) {
			out.WriteString(f.text(t))
			out.WriteByte('\n')
		}
	}
	return out.String(), nil
}

var (
	mcidRe          = regexp.MustCompile(`/MCID (\d+)`)
	catalogRe       = regexp.MustCompile(`/Type /Catalog `)
	structRootRe    = regexp.MustCompile(`/StructTreeRoot (\d+) 0 R`)
	metadataRe      = regexp.MustCompile(`/Metadata (\d+) 0 R`)
	parentTreeRe    = regexp.MustCompile(`/ParentTree (\d+) 0 R`)
	structParentsRe = regexp.MustCompile(`/StructParents (\d+)`)
	numsRe          = regexp.MustCompile(`(\d+) \[([^\]]*)\]`)
	roleRe          = regexp.MustCompile(`/S /(\w+)`)
	pgRe            = regexp.MustCompile(`/Pg (\d+) 0 R`)
	kidsRe          = regexp.MustCompile(`/K \[([^\]]*)\]`)
	kidRe           = regexp.MustCompile(`<< /Type /MCR /Pg (\d+) 0 R /MCID (\d+) >>|(\d+) 0 R|(\d+)`)
	altRe           = regexp.MustCompile(`/Alt <FEFF([0-9A-F]*)>`)
)

// marked is the marked content of one page: the text of each tagged
// sequence by MCID.
type marked map[int]string

// scanMarked reads page pn's content stream line by line, as this package
// writes it, and checks that marked content balances, is not nested, uses
// every MCID once, and encloses every drawing operation.
func (f *file) scanMarked(pn string) (marked, error) {
	if err := f.loadFonts(pn); err != nil {
		return nil, err
	}
	content, err := f.content(pn)
	if err != nil {
		return nil, err
	}
	out := marked{}
	depth, cur := 0, -1
	for line := range strings.SplitSeq(string(content), "\n") {
		switch {
		case strings.HasSuffix(line, " BDC") || strings.HasSuffix(line, " BMC"):
			if depth > 0 {
				return nil, fmt.Errorf("page object %s: nested marked content", pn)
			}
			depth++
			cur = -1
			if m := mcidRe.FindStringSubmatch(line); m != nil {
				cur, _ = strconv.Atoi(m[1])
				if _, ok := out[cur]; ok {
					return nil, fmt.Errorf("page object %s: MCID %d used twice", pn, cur)
				}
				out[cur] = ""
			}
		case line == "EMC":
			if depth == 0 {
				return nil, fmt.Errorf("page object %s: EMC without BDC", pn)
			}
			depth--
			cur = -1
		case strings.HasSuffix(line, " Tj ET") || strings.HasSuffix(line, " Do Q") ||
			strings.HasSuffix(line, " S") || strings.HasSuffix(line, " f"):
			if depth == 0 {
				return nil, fmt.Errorf("page object %s: drawing outside marked content: %q", pn, line)
			}
			if t := textOpRe.FindStringSubmatch(line); t != nil && cur >= 0 {
				out[cur] += f.text([][]byte{nil, []byte(t[1]), []byte(t[2])})
			}
		}
	}
	if depth != 0 {
		return nil, fmt.Errorf("page object %s: unbalanced marked content", pn)
	}
	return out, nil
}

// elem is a parsed structure element.
type elem struct {
	role, page, alt string
	kids            []string // child element object numbers
	mcids           []mcref  // own marked content, in order
}

type mcref struct {
	page string
	mcid int
}

func (f *file) elem(n string) (*elem, error) {
	o := f.objs[n]
	if !bytes.Contains(o, []byte("/Type /StructElem ")) {
		return nil, fmt.Errorf("object %s is no structure element", n)
	}
	e := &elem{}
	if m := roleRe.FindSubmatch(o); m != nil {
		e.role = string(m[1])
	}
	k := kidsRe.FindSubmatchIndex(o)
	if k == nil {
		return nil, fmt.Errorf("structure element %s without /K", n)
	}
	if m := pgRe.FindSubmatch(o[:k[0]]); m != nil {
		e.page = string(m[1])
	}
	if m := altRe.FindSubmatch(o); m != nil {
		e.alt = string(utf16.Decode(hexUnits(m[1])))
	}
	for _, m := range kidRe.FindAllSubmatch(o[k[2]:k[3]], -1) {
		switch {
		case m[1] != nil:
			id, _ := strconv.Atoi(string(m[2]))
			e.mcids = append(e.mcids, mcref{string(m[1]), id})
		case m[3] != nil:
			e.kids = append(e.kids, string(m[3]))
		default:
			if e.page == "" {
				return nil, fmt.Errorf("structure element %s has an MCID but no /Pg", n)
			}
			id, _ := strconv.Atoi(string(m[4]))
			e.mcids = append(e.mcids, mcref{e.page, id})
		}
	}
	return e, nil
}

// structRoot returns the StructTreeRoot's object, or nil for an untagged
// PDF.
func (f *file) structRoot() ([]byte, []byte) {
	for _, o := range f.objs {
		if catalogRe.Match(o) {
			if m := structRootRe.FindSubmatch(o); m != nil {
				return o, f.objs[string(m[1])]
			}
		}
	}
	return nil, nil
}

// walk calls visit for every structure element below the root, depth
// first in order, with its object number and depth.
func (f *file) walk(root []byte, visit func(n string, e *elem, depth int) error) error {
	var rec func(n string, depth int) error
	rec = func(n string, depth int) error {
		e, err := f.elem(n)
		if err != nil {
			return err
		}
		if err := visit(n, e, depth); err != nil {
			return err
		}
		for _, k := range e.kids {
			if err := rec(k, depth+1); err != nil {
				return err
			}
		}
		return nil
	}
	k := kidsRe.FindSubmatch(root)
	if k == nil {
		return fmt.Errorf("structure tree root without /K")
	}
	for _, r := range refRe.FindAllSubmatch(k[1], -1) {
		if err := rec(string(r[1]), 0); err != nil {
			return err
		}
	}
	return nil
}

func checkTagged(f *file) error {
	catalog, root := f.structRoot()
	if catalog == nil {
		return nil
	}
	for _, want := range []string{"/MarkInfo << /Marked true >>", "/Lang (", "/DisplayDocTitle true"} {
		if !bytes.Contains(catalog, []byte(want)) {
			return fmt.Errorf("tagged catalog without %s", want)
		}
	}
	m := metadataRe.FindSubmatch(catalog)
	if m == nil {
		return fmt.Errorf("tagged catalog without /Metadata")
	}
	if md := f.objs[string(m[1])]; !bytes.Contains(md, []byte("/Subtype /XML")) || !bytes.Contains(md, []byte("<pdfuaid:part>1</pdfuaid:part>")) {
		return fmt.Errorf("metadata does not claim PDF/UA-1")
	}
	pt := parentTreeRe.FindSubmatch(root)
	if pt == nil {
		return fmt.Errorf("structure tree root without /ParentTree")
	}
	tree := f.objs[string(pt[1])]
	nums := map[int][]string{}
	if i := bytes.Index(tree, []byte("/Nums [")); i >= 0 {
		for _, n := range numsRe.FindAllSubmatch(tree[i+len("/Nums ["):], -1) {
			key, _ := strconv.Atoi(string(n[1]))
			var refs []string
			for _, r := range refRe.FindAllSubmatch(n[2], -1) {
				refs = append(refs, string(r[1]))
			}
			nums[key] = refs
		}
	}

	// Who owns each MCID, according to the parent tree and to the elements.
	owner := map[mcref]string{}
	content := map[string]marked{}
	for _, pn := range f.pages() {
		page := f.objs[pn]
		sp := structParentsRe.FindSubmatch(page)
		if sp == nil || !bytes.Contains(page, []byte("/Tabs /S")) {
			return fmt.Errorf("page object %s without /StructParents or /Tabs /S", pn)
		}
		mc, err := f.scanMarked(pn)
		if err != nil {
			return err
		}
		content[pn] = mc
		key, _ := strconv.Atoi(string(sp[1]))
		refs, ok := nums[key]
		if !ok {
			return fmt.Errorf("page object %s: StructParents %d not in the parent tree", pn, key)
		}
		if len(refs) != len(mc) {
			return fmt.Errorf("page object %s: %d MCIDs, %d in the parent tree", pn, len(mc), len(refs))
		}
		for id := range mc {
			if id >= len(refs) {
				return fmt.Errorf("page object %s: MCID %d not in the parent tree", pn, id)
			}
			owner[mcref{pn, id}] = refs[id]
		}
	}
	claimed := map[mcref]string{}
	err := f.walk(root, func(n string, e *elem, _ int) error {
		if e.role == "Figure" && e.alt == "" {
			return fmt.Errorf("figure without /Alt")
		}
		for _, mc := range e.mcids {
			if _, ok := content[mc.page][mc.mcid]; !ok {
				return fmt.Errorf("element %s claims missing MCID %d on page object %s", n, mc.mcid, mc.page)
			}
			if prev, ok := claimed[mc]; ok {
				return fmt.Errorf("MCID %d on page object %s claimed by elements %s and %s", mc.mcid, mc.page, prev, n)
			}
			claimed[mc] = n
			if owner[mc] != n {
				return fmt.Errorf("MCID %d on page object %s: parent tree says element %s, /K says %s", mc.mcid, mc.page, owner[mc], n)
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	for mc := range owner {
		if _, ok := claimed[mc]; !ok {
			return fmt.Errorf("MCID %d on page object %s owned by no element", mc.mcid, mc.page)
		}
	}
	return nil
}

// StructOutline returns the structure tree of a tagged PDF, one element
// per line, indented by depth: its role, its own text in quotes and its
// alternate text, e.g.
//
//	Document
//	  H1 "BMW R 1250 GS"
//	  Figure alt="Vehicle photo"
//
// The text of an element's marked-content sequences is joined by spaces.
// Tests use it to check headings, lists, tables and reading order.
func StructOutline(b []byte) (string, error) {
	f := parse(b)
	_, root := f.structRoot()
	if root == nil {
		return "", fmt.Errorf("untagged PDF")
	}
	content := map[string]marked{}
	for _, pn := range f.pages() {
		mc, err := f.scanMarked(pn)
		if err != nil {
			return "", err
		}
		content[pn] = mc
	}
	var out strings.Builder
	err := f.walk(root, func(_ string, e *elem, depth int) error {
		out.WriteString(strings.Repeat("  ", depth) + e.role)
		var text []string
		for _, mc := range e.mcids {
			text = append(text, content[mc.page][mc.mcid])
		}
		if t := strings.Join(text, " "); t != "" {
			out.WriteString(" " + strconv.Quote(t))
		}
		if e.alt != "" {
			out.WriteString(" alt=" + strconv.Quote(e.alt))
		}
		out.WriteByte('\n')
		return nil
	})
	return out.String(), err
}
