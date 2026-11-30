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
// expected number of pages. Tests use it in place of a PDF viewer.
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
	return nil
}

var (
	objRe      = regexp.MustCompile(`(?s)(\d+) 0 obj\n(.*?)\nendobj\n`)
	fontResRe  = regexp.MustCompile(`/F(\d) (\d+) 0 R`)
	toUniRe    = regexp.MustCompile(`/ToUnicode (\d+) 0 R`)
	bfcharRe   = regexp.MustCompile(`<([0-9A-F]{4})> <([0-9A-F]+)>`)
	textOpRe   = regexp.MustCompile(`/F(\d) [\d.]+ Tf [^<]*<([0-9A-F]*)> Tj`)
	contentsRe = regexp.MustCompile(`/Contents (\d+) 0 R`)
)

// ExtractText returns the text of every page, one line per text run, read
// back through the fonts' ToUnicode maps. Tests use it to check what a PDF
// says, since the content streams hold glyph numbers, not text.
func ExtractText(b []byte) (string, error) {
	objs := map[string][]byte{}
	for _, m := range objRe.FindAllSubmatch(b, -1) {
		objs[string(m[1])] = m[2]
	}
	streamOf := func(n string) ([]byte, error) {
		o := objs[n]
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
	cmaps := map[string]map[string]string{}
	var pages []string
	for n, o := range objs {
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
	var out strings.Builder
	for _, pn := range pages {
		page := objs[pn]
		for _, f := range fontResRe.FindAllSubmatch(page, -1) {
			name := string(f[1])
			if _, ok := cmaps[name]; ok {
				continue
			}
			m := toUniRe.FindSubmatch(objs[string(f[2])])
			if m == nil {
				return "", fmt.Errorf("font F%s without ToUnicode", name)
			}
			cm, err := streamOf(string(m[1]))
			if err != nil {
				return "", err
			}
			cmaps[name] = map[string]string{}
			for _, e := range bfcharRe.FindAllSubmatch(cm, -1) {
				var units []uint16
				for i := 0; i+4 <= len(e[2]); i += 4 {
					v, _ := strconv.ParseUint(string(e[2][i:i+4]), 16, 16)
					units = append(units, uint16(v))
				}
				cmaps[name][string(e[1])] = string(utf16.Decode(units))
			}
		}
		c := contentsRe.FindSubmatch(page)
		if c == nil {
			continue
		}
		content, err := streamOf(string(c[1]))
		if err != nil {
			return "", err
		}
		for _, t := range textOpRe.FindAllSubmatch(content, -1) {
			for i := 0; i+4 <= len(t[2]); i += 4 {
				out.WriteString(cmaps[string(t[1])][string(t[2][i:i+4])])
			}
			out.WriteByte('\n')
		}
	}
	return out.String(), nil
}
